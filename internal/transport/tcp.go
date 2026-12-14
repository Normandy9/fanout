package transport

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/Normandy9/fanout/internal/manifest"
)

const (
	frameHeaderSize = 5
	ioBufferSize    = 1 << 20
	dialTimeout     = 10 * time.Second
)

type TCP struct {
	serverTLS *tls.Config
	clientTLS *tls.Config
}

// NewServerTCP creates an ephemeral TLS identity and returns its SHA-256
// certificate fingerprint. Share the fingerprint with receivers out of band.
func NewServerTCP() (*TCP, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"fanout"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, "", err
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	fingerprint := sha256.Sum256(der)
	return &TCP{serverTLS: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}}, hex.EncodeToString(fingerprint[:]), nil
}

// NewClientTCP pins the sender certificate to the supplied SHA-256 hex
// fingerprint, with or without colon separators.
func NewClientTCP(fingerprint string) (*TCP, error) {
	want, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(fingerprint), ":", ""))
	if err != nil || len(want) != sha256.Size {
		return nil, fmt.Errorf("transport: fingerprint must be 32-byte SHA-256 hex")
	}
	return &TCP{clientTLS: &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // Certificate trust is provided by the explicit fingerprint pin below.
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return fmt.Errorf("transport: sender did not provide a certificate")
			}
			got := sha256.Sum256(cs.PeerCertificates[0].Raw)
			if subtle.ConstantTimeCompare(got[:], want) != 1 {
				return fmt.Errorf("transport: sender certificate fingerprint mismatch")
			}
			return nil
		},
	}}, nil
}

func (t *TCP) Listen(addr string) (Listener, error) {
	if t == nil || t.serverTLS == nil {
		return nil, fmt.Errorf("transport: server TLS is not configured")
	}
	l, err := tls.Listen("tcp", addr, t.serverTLS)
	if err != nil {
		return nil, err
	}
	return &tcpListener{l: l}, nil
}

func (t *TCP) Dial(addr string) (Conn, error) {
	if t == nil || t.clientTLS == nil {
		return nil, fmt.Errorf("transport: client TLS is not configured")
	}
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: dialTimeout}, "tcp", addr, t.clientTLS.Clone())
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
	limit, ok := payloadLimit(m.Type)
	if !ok || int64(len(m.Payload)) > limit {
		return fmt.Errorf("%w: %s payload is %d bytes", ErrTooLarge, m.Type, len(m.Payload))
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

func payloadLimit(t Type) (int64, bool) {
	switch t {
	case MsgHello:
		return 1, true
	case MsgManifest:
		return MaxManifestPayload, true
	case MsgHave:
		return (manifest.MaxChunks + 7) / 8, true
	case MsgRequest:
		return 8, true
	case MsgChunk:
		return MaxPayload, true
	case MsgDone:
		return 0, true
	case MsgError:
		return 1024, true
	default:
		return 0, false
	}
}

func (t *tcpConn) Recv() (Message, error) {
	var header [frameHeaderSize]byte
	if _, err := io.ReadFull(t.r, header[:]); err != nil {
		return Message{}, err
	}
	typ := Type(header[0])
	size := int64(binary.BigEndian.Uint32(header[1:]))
	limit, ok := payloadLimit(typ)
	if !ok || size > limit {
		return Message{}, fmt.Errorf("%w: %s payload is %d bytes", ErrTooLarge, typ, size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(t.r, payload); err != nil {
		return Message{}, err
	}
	return Message{Type: typ, Payload: payload}, nil
}

func (t *tcpConn) Close() error       { return t.c.Close() }
func (t *tcpConn) RemoteAddr() string { return t.c.RemoteAddr().String() }
