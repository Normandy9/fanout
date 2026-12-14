package session

import (
	"bytes"
	"context"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Normandy9/fanout/internal/chunker"
	"github.com/Normandy9/fanout/internal/manifest"
	"github.com/Normandy9/fanout/internal/store"
	"github.com/Normandy9/fanout/internal/transport"
)

const (
	testChunk = 64 << 10
	testSize  = testChunk*12 + 321
)

type flakyTransport struct {
	transport.Transport
	cutAfter int
	corrupt  *atomic.Bool
}

func (f flakyTransport) Dial(addr string) (transport.Conn, error) {
	c, err := f.Transport.Dial(addr)
	if err != nil {
		return nil, err
	}
	return &flakyConn{Conn: c, cutAfter: f.cutAfter, corrupt: f.corrupt}, nil
}

type flakyConn struct {
	transport.Conn
	cutAfter int
	seen     int
	corrupt  *atomic.Bool
}

func (c *flakyConn) Recv() (transport.Message, error) {
	msg, err := c.Conn.Recv()
	if err != nil || msg.Type != transport.MsgChunk {
		return msg, err
	}
	if c.cutAfter > 0 && c.seen >= c.cutAfter {
		c.Conn.Close()
		return transport.Message{}, errors.New("link cut")
	}
	c.seen++
	if c.corrupt != nil && c.corrupt.CompareAndSwap(true, false) {
		msg.Payload[len(msg.Payload)-1] ^= 0xff
	}
	return msg, nil
}

type env struct {
	data   []byte
	m      *manifest.Manifest
	addr   string
	source string
	client *transport.TCP
}

func setup(t *testing.T) *env {
	t.Helper()
	data := make([]byte, testSize)
	rand.New(rand.NewSource(99)).Read(data)
	path := filepath.Join(t.TempDir(), "payload.bin")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := chunker.Build(path, testChunk, 2)
	if err != nil {
		t.Fatal(err)
	}
	server, fingerprint, err := transport.NewServerTCP()
	if err != nil {
		t.Fatal(err)
	}
	client, err := transport.NewClientTCP(fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	l, err := server.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Serve(ctx, l, path, m, nil)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return &env{data: data, m: m, addr: l.Addr(), source: path, client: client}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestFetchEndToEnd(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()
	path, err := Fetch(e.client, e.addr, dir, FetchOptions{Reverify: 0})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, path), e.data) {
		t.Fatal("received file differs")
	}
}

func TestFetchWithSmallWindow(t *testing.T) {
	e := setup(t)
	path, err := Fetch(e.client, e.addr, t.TempDir(), FetchOptions{Window: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, path), e.data) {
		t.Fatal("received file differs")
	}
}

func TestResumeAfterInterruption(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()

	_, err := Fetch(flakyTransport{Transport: e.client, cutAfter: 5}, e.addr, dir, FetchOptions{})
	if err == nil {
		t.Fatal("expected interruption error")
	}
	list, err := store.ListStates(dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("state missing after interruption: %v %v", list, err)
	}
	if list[0].Done != 5 {
		t.Fatalf("progress after cut: %d, want 5", list[0].Done)
	}

	var fetched int
	path, err := Fetch(e.client, e.addr, dir, FetchOptions{
		Progress: func(done, total, chunkSize int64) { fetched = int(done) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if fetched != int(e.m.Count()) {
		t.Fatalf("progress ended at %d of %d", fetched, e.m.Count())
	}
	if !bytes.Equal(readFile(t, path), e.data) {
		t.Fatal("resumed file differs")
	}
}

func TestRepeatedInterruptions(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		Fetch(flakyTransport{Transport: e.client, cutAfter: 3}, e.addr, dir, FetchOptions{})
	}
	list, _ := store.ListStates(dir)
	if len(list) != 1 || list[0].Done != 9 {
		t.Fatalf("after 3 cuts of 3 chunks: %+v", list)
	}
	path, err := Fetch(e.client, e.addr, dir, FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, path), e.data) {
		t.Fatal("file differs after repeated interruptions")
	}
}

func TestCorruptChunkInFlightIsRerequested(t *testing.T) {
	e := setup(t)
	corrupt := &atomic.Bool{}
	corrupt.Store(true)
	var logged int
	path, err := Fetch(flakyTransport{Transport: e.client, corrupt: corrupt}, e.addr, t.TempDir(), FetchOptions{
		Logf: func(string, ...any) { logged++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	if logged == 0 {
		t.Fatal("corruption was not detected")
	}
	if !bytes.Equal(readFile(t, path), e.data) {
		t.Fatal("file differs after corrupt chunk")
	}
}

func TestReverifyRepairsDiskCorruptionOnResume(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()
	Fetch(flakyTransport{Transport: e.client, cutAfter: 6}, e.addr, dir, FetchOptions{})

	part := filepath.Join(dir, e.m.Name+store.PartSuffix)
	f, err := os.OpenFile(part, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte{0xDE, 0xAD}, int64(2*testChunk+10)); err != nil {
		t.Fatal(err)
	}
	f.Close()

	var logged int
	path, err := Fetch(e.client, e.addr, dir, FetchOptions{
		Reverify: 0,
		Logf:     func(string, ...any) { logged++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	if logged == 0 {
		t.Fatal("damage was not reported")
	}
	if !bytes.Equal(readFile(t, path), e.data) {
		t.Fatal("file differs after repair")
	}
}

func TestUnreachableSender(t *testing.T) {
	client, err := transport.NewClientTCP("0000000000000000000000000000000000000000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Fetch(client, "127.0.0.1:1", t.TempDir(), FetchOptions{}); err == nil {
		t.Fatal("expected dial error")
	}
}

func TestServerRejectsChangedSource(t *testing.T) {
	e := setup(t)
	changed := bytes.Repeat([]byte{0x42}, len(e.data))
	if err := os.WriteFile(e.source, changed, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Fetch(e.client, e.addr, t.TempDir(), FetchOptions{})
	var remote *transport.RemoteError
	if !errors.As(err, &remote) || !strings.Contains(remote.Text, "changed after hashing") {
		t.Fatalf("want source-change error, got %v", err)
	}
}

func TestFetchRejectsExcessiveWindow(t *testing.T) {
	e := setup(t)
	if _, err := Fetch(e.client, e.addr, t.TempDir(), FetchOptions{Window: MaxWindow + 1}); err == nil {
		t.Fatal("excessive request window accepted")
	}
}

func TestServerRejectsBadHave(t *testing.T) {
	e := setup(t)
	c, err := e.client.Dial(e.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Send(transport.EncodeHello())
	c.Recv()
	c.Recv()
	c.Send(transport.EncodeHave([]byte{1}))
	msg, err := c.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != transport.MsgError {
		t.Fatalf("want ERROR, got %s", msg.Type)
	}
}

func TestServerRejectsOutOfRangeRequest(t *testing.T) {
	e := setup(t)
	c, err := e.client.Dial(e.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Send(transport.EncodeHello())
	c.Recv()
	c.Recv()
	c.Send(transport.EncodeHave(make([]byte, (e.m.Count()+7)/8)))
	c.Send(transport.EncodeRequest(e.m.Count() + 5))
	msg, err := c.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != transport.MsgError {
		t.Fatalf("want ERROR, got %s", msg.Type)
	}
}
