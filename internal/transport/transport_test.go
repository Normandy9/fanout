package transport

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"net"
	"testing"

	"github.com/Normandy9/fanout/internal/manifest"
)

func pair(t *testing.T) (Conn, Conn) {
	t.Helper()
	server, fingerprint, err := NewServerTCP()
	if err != nil {
		t.Fatal(err)
	}
	clientTransport, err := NewClientTCP(fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	l, err := server.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	type result struct {
		c   Conn
		err error
	}
	ch := make(chan result, 1)
	go func() {
		c, err := l.Accept()
		ch <- result{c, err}
	}()
	type dialResult struct {
		c   Conn
		err error
	}
	dialed := make(chan dialResult, 1)
	go func() {
		c, err := clientTransport.Dial(l.Addr())
		dialed <- dialResult{c, err}
	}()
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	if tc, ok := r.c.(*tcpConn).c.(*tls.Conn); ok {
		if err := tc.Handshake(); err != nil {
			t.Fatal(err)
		}
	}
	clientResult := <-dialed
	if clientResult.err != nil {
		t.Fatal(clientResult.err)
	}
	client := clientResult.c
	t.Cleanup(func() { client.Close(); r.c.Close() })
	return client, r.c
}

func TestClientPinsServerFingerprint(t *testing.T) {
	server, _, err := NewServerTCP()
	if err != nil {
		t.Fatal(err)
	}
	l, err := server.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err == nil {
			defer c.Close()
			_, _ = c.Recv()
		}
	}()
	client, err := NewClientTCP("0000000000000000000000000000000000000000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Dial(l.Addr()); err == nil {
		t.Fatal("mismatched certificate fingerprint was accepted")
	}
}

func TestClientRejectsMalformedFingerprint(t *testing.T) {
	if _, err := NewClientTCP("not-a-fingerprint"); err == nil {
		t.Fatal("malformed fingerprint accepted")
	}
}

func TestRoundTripAllMessages(t *testing.T) {
	a, b := pair(t)

	root, _ := manifest.RootHash([]string{manifest.HashChunk([]byte("x"))})
	m := &manifest.Manifest{
		Name: "f", Size: 5, ChunkSize: 10,
		Hashes: []string{manifest.HashChunk([]byte("x"))}, RootHash: root,
	}
	mm, err := EncodeManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte{0x5a}, 100000)

	sends := []Message{
		EncodeHello(), mm, EncodeHave([]byte{0xff, 0x01}),
		EncodeRequest(42), EncodeChunk(7, data), EncodeDone(), EncodeError("boom"),
	}
	go func() {
		for _, s := range sends {
			if err := a.Send(s); err != nil {
				return
			}
		}
	}()
	for _, want := range sends {
		got, err := b.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if got.Type != want.Type || !bytes.Equal(got.Payload, want.Payload) {
			t.Fatalf("type %s: message corrupted in transit", want.Type)
		}
	}

	if v, err := DecodeHello(EncodeHello()); err != nil || v != ProtocolVersion {
		t.Fatalf("hello: %v %v", v, err)
	}
	if i, err := DecodeRequest(EncodeRequest(42)); err != nil || i != 42 {
		t.Fatalf("request: %v %v", i, err)
	}
	idx, payload, err := DecodeChunk(EncodeChunk(7, data))
	if err != nil || idx != 7 || !bytes.Equal(payload, data) {
		t.Fatalf("chunk decode failed: %v", err)
	}
	dm, err := DecodeManifest(mm)
	if err != nil || dm.Name != "f" {
		t.Fatalf("manifest decode: %v", err)
	}
}

func TestMalformedPayloadsRejected(t *testing.T) {
	if _, err := DecodeRequest(Message{Type: MsgRequest, Payload: []byte{1}}); err == nil {
		t.Fatal("short request accepted")
	}
	if _, _, err := DecodeChunk(Message{Type: MsgChunk, Payload: []byte{1}}); err == nil {
		t.Fatal("short chunk accepted")
	}
	if _, err := DecodeHello(Message{Type: MsgHello}); err == nil {
		t.Fatal("empty hello accepted")
	}
	if _, err := DecodeManifest(Message{Type: MsgManifest, Payload: []byte("not json")}); err == nil {
		t.Fatal("garbage manifest accepted")
	}
	if _, err := DecodeManifest(Message{Type: MsgDone}); err == nil {
		t.Fatal("wrong type accepted")
	}
}

func TestOversizedFrameRejectedOnRecv(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			return
		}
		defer c.Close()
		var h [5]byte
		h[0] = byte(MsgChunk)
		binary.BigEndian.PutUint32(h[1:], uint32(MaxPayload+1))
		c.Write(h[:])
		buf := make([]byte, 1)
		c.Read(buf)
	}()
	raw, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	conn := newTCPConn(raw)
	defer conn.Close()
	if _, err := conn.Recv(); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
}

func TestSendRejectsOversized(t *testing.T) {
	a, _ := pair(t)
	big := Message{Type: MsgChunk, Payload: make([]byte, MaxPayload+1)}
	if err := a.Send(big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
}

func TestRecvAfterPeerCloseFails(t *testing.T) {
	a, b := pair(t)
	a.Close()
	if _, err := b.Recv(); err == nil {
		t.Fatal("expected error after peer close")
	}
}
