package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/Normandy9/fanout/internal/manifest"
	"github.com/Normandy9/fanout/internal/store"
	"github.com/Normandy9/fanout/internal/transport"
)

const (
	DefaultWindow  = 4
	MaxWindow      = 64
	MaxRetries     = 3
	DefaultVerifyN = 2
)

var ErrProtocol = errors.New("session: protocol violation")

type Logger func(format string, args ...any)

type FetchOptions struct {
	Reverify int
	Window   int
	Workers  int
	Progress func(done, total, chunkSize int64)
	Logf     Logger
}

func Serve(ctx context.Context, l transport.Listener, path string, m *manifest.Manifest, logf Logger) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			l.Close()
		case <-stop:
		}
	}()

	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer c.Close()
			go func() {
				select {
				case <-ctx.Done():
					c.Close()
				case <-stop:
				}
			}()
			if logf != nil {
				logf("peer %s connected", c.RemoteAddr())
			}
			err := serveConn(c, f, m)
			if logf != nil {
				if err != nil {
					logf("peer %s: %v", c.RemoteAddr(), err)
				} else {
					logf("peer %s: transfer complete", c.RemoteAddr())
				}
			}
		}()
	}
}

func fail(c transport.Conn, err error) error {
	c.Send(transport.EncodeError(err.Error()))
	return err
}

func serveConn(c transport.Conn, f *os.File, m *manifest.Manifest) error {
	msg, err := c.Recv()
	if err != nil {
		return err
	}
	version, err := transport.DecodeHello(msg)
	if err != nil {
		return fail(c, err)
	}
	if version != transport.ProtocolVersion {
		return fail(c, fmt.Errorf("unsupported protocol version %d", version))
	}
	if err := c.Send(transport.EncodeHello()); err != nil {
		return err
	}
	mm, err := transport.EncodeManifest(m)
	if err != nil {
		return err
	}
	if err := c.Send(mm); err != nil {
		return err
	}

	msg, err = c.Recv()
	if err != nil {
		return err
	}
	if msg.Type != transport.MsgHave {
		return fail(c, fmt.Errorf("%w: expected HAVE, got %s", ErrProtocol, msg.Type))
	}
	if want := (m.Count() + 7) / 8; int64(len(msg.Payload)) != want {
		return fail(c, fmt.Errorf("%w: HAVE bitmap is %d bytes, want %d", ErrProtocol, len(msg.Payload), want))
	}

	bufLen := m.ChunkSize
	if m.Size < bufLen {
		bufLen = m.Size
	}
	payload := make([]byte, transport.ChunkHeaderSize+bufLen)
	for {
		msg, err := c.Recv()
		if err != nil {
			return err
		}
		switch msg.Type {
		case transport.MsgRequest:
			index, err := transport.DecodeRequest(msg)
			if err != nil {
				return fail(c, err)
			}
			off, length, err := manifest.ChunkRange(m.Size, m.ChunkSize, index)
			if err != nil {
				return fail(c, err)
			}
			body := payload[transport.ChunkHeaderSize : transport.ChunkHeaderSize+length]
			n, err := f.ReadAt(body, off)
			if int64(n) != length {
				return fail(c, fmt.Errorf("read chunk %d: %v", index, err))
			}
			if manifest.HashChunk(body) != m.Hashes[index] {
				return fail(c, fmt.Errorf("source chunk %d changed after hashing", index))
			}
			transport.PutChunkIndex(payload, index)
			if err := c.Send(transport.Message{Type: transport.MsgChunk, Payload: payload[:transport.ChunkHeaderSize+length]}); err != nil {
				return err
			}
		case transport.MsgDone:
			return nil
		case transport.MsgError:
			return &transport.RemoteError{Text: string(msg.Payload)}
		default:
			return fail(c, fmt.Errorf("%w: unexpected %s", ErrProtocol, msg.Type))
		}
	}
}

func Fetch(t transport.Transport, addr, dir string, opt FetchOptions) (string, error) {
	if opt.Window == 0 {
		opt.Window = DefaultWindow
	}
	if opt.Window < 0 || opt.Window > MaxWindow {
		return "", fmt.Errorf("session: request window must be between 1 and %d", MaxWindow)
	}
	if opt.Reverify < 0 {
		return "", fmt.Errorf("session: reverify count cannot be negative")
	}
	c, err := t.Dial(addr)
	if err != nil {
		return "", err
	}
	defer c.Close()

	if err := c.Send(transport.EncodeHello()); err != nil {
		return "", err
	}
	msg, err := c.Recv()
	if err != nil {
		return "", err
	}
	if msg.Type == transport.MsgError {
		return "", &transport.RemoteError{Text: string(msg.Payload)}
	}
	version, err := transport.DecodeHello(msg)
	if err != nil {
		return "", err
	}
	if version != transport.ProtocolVersion {
		return "", fmt.Errorf("session: sender speaks protocol %d, we speak %d", version, transport.ProtocolVersion)
	}
	msg, err = c.Recv()
	if err != nil {
		return "", err
	}
	if msg.Type == transport.MsgError {
		return "", &transport.RemoteError{Text: string(msg.Payload)}
	}
	m, err := transport.DecodeManifest(msg)
	if err != nil {
		return "", err
	}

	st, err := store.Open(dir, m)
	if err != nil {
		return "", err
	}
	defer st.Close()

	cleared, err := st.Reverify(opt.Reverify)
	if err != nil {
		return "", err
	}
	if len(cleared) > 0 && opt.Logf != nil {
		opt.Logf("re-verification found %d damaged chunk(s); they will be fetched again", len(cleared))
	}
	if err := c.Send(transport.EncodeHave(st.Bitmap())); err != nil {
		return "", err
	}

	total := m.Count()
	missing := st.Missing()
	done := total - int64(len(missing))
	if opt.Progress != nil {
		opt.Progress(done, total, m.ChunkSize)
	}

	inflight := make(map[int64]bool)
	attempts := make(map[int64]int)
	next := 0
	for completed := 0; completed < len(missing); {
		for len(inflight) < opt.Window && next < len(missing) {
			idx := missing[next]
			if err := c.Send(transport.EncodeRequest(idx)); err != nil {
				return "", err
			}
			inflight[idx] = true
			next++
		}
		msg, err := c.Recv()
		if err != nil {
			return "", err
		}
		switch msg.Type {
		case transport.MsgChunk:
		case transport.MsgError:
			return "", &transport.RemoteError{Text: string(msg.Payload)}
		default:
			return "", fmt.Errorf("%w: unexpected %s", ErrProtocol, msg.Type)
		}
		idx, data, err := transport.DecodeChunk(msg)
		if err != nil {
			return "", err
		}
		if !inflight[idx] {
			return "", fmt.Errorf("%w: unrequested chunk %d", ErrProtocol, idx)
		}
		if err := st.WriteChunk(idx, data); err != nil {
			if !errors.Is(err, store.ErrCorrupt) {
				return "", err
			}
			attempts[idx]++
			if attempts[idx] > MaxRetries {
				return "", fmt.Errorf("session: chunk %d failed verification %d times", idx, attempts[idx])
			}
			if opt.Logf != nil {
				opt.Logf("chunk %d failed verification, requesting again (attempt %d)", idx, attempts[idx]+1)
			}
			if err := c.Send(transport.EncodeRequest(idx)); err != nil {
				return "", err
			}
			continue
		}
		delete(inflight, idx)
		completed++
		done++
		if opt.Progress != nil {
			opt.Progress(done, total, m.ChunkSize)
		}
	}

	path, err := st.Finalize(opt.Workers)
	if err != nil {
		c.Send(transport.EncodeError(err.Error()))
		return "", fmt.Errorf("session: final verification failed, run again to repair: %w", err)
	}
	c.Send(transport.EncodeDone())
	return path, nil
}
