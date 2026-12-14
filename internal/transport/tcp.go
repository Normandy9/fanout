package transport

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	frameHeaderSize = 5
	ioBufferSize    = 1 << 20
	dialTimeout     = 10 * time.Second
)

type TCP struct{}

func (TCP) Listen(addr string) (Listener, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return &tcpListener{l: l}, nil
}

func (TCP) Dial(addr string) (Conn, error) {
	c, err := net.DialTimeout("tcp", addr, dialTimeout)
	if err != nil {
		return nil, err
	}
	return newTCPConn(c), nil
}

type tcpListener struct {
	l net.Listener
}

func (t *tcpListener) Accept() (Conn, error) {
	c, err := t.l.Accept()
	if err != nil {
		return nil, err
	}
	return newTCPConn(c), nil
}

func (t *tcpListener) Close() error { return t.l.Close() }
func (t *tcpListener) Addr() string { return t.l.Addr().String() }

type tcpConn struct {
	c   net.Conn
	r   *bufio.Reader
	w   *bufio.Writer
	wmu sync.Mutex
}

func newTCPConn(c net.Conn) *tcpConn {
	return &tcpConn{
		c: c,
		r: bufio.NewReaderSize(c, ioBufferSize),
		w: bufio.NewWriterSize(c, ioBufferSize),
	}
}

func (t *tcpConn) Send(m Message) error {
	if int64(len(m.Payload)) > MaxPayload {
		return ErrTooLarge
	}
	var header [frameHeaderSize]byte
	header[0] = byte(m.Type)
	binary.BigEndian.PutUint32(header[1:], uint32(len(m.Payload)))

	t.wmu.Lock()
	defer t.wmu.Unlock()
	if _, err := t.w.Write(header[:]); err != nil {
		return err
	}
	if _, err := t.w.Write(m.Payload); err != nil {
		return err
	}
	return t.w.Flush()
}

func (t *tcpConn) Recv() (Message, error) {
	var header [frameHeaderSize]byte
	if _, err := io.ReadFull(t.r, header[:]); err != nil {
		return Message{}, err
	}
	size := int64(binary.BigEndian.Uint32(header[1:]))
	if size > MaxPayload {
		return Message{}, fmt.Errorf("%w: %d bytes", ErrTooLarge, size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(t.r, payload); err != nil {
		return Message{}, err
	}
	return Message{Type: Type(header[0]), Payload: payload}, nil
}

func (t *tcpConn) Close() error       { return t.c.Close() }
func (t *tcpConn) RemoteAddr() string { return t.c.RemoteAddr().String() }
