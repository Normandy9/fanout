package transport

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Normandy9/fanout/internal/manifest"
)

type Type byte

const (
	MsgHello Type = iota + 1
	MsgManifest
	MsgHave
	MsgRequest
	MsgChunk
	MsgDone
	MsgError
)

const (
	ProtocolVersion    byte  = 1
	ChunkHeaderSize          = 8
	MaxPayload         int64 = manifest.MaxChunkSize + ChunkHeaderSize
	MaxManifestPayload       = 72 << 20
)

var ErrTooLarge = errors.New("transport: payload exceeds limit")

func (t Type) String() string {
	switch t {
	case MsgHello:
		return "HELLO"
	case MsgManifest:
		return "MANIFEST"
	case MsgHave:
		return "HAVE"
	case MsgRequest:
		return "REQUEST"
	case MsgChunk:
		return "CHUNK"
	case MsgDone:
		return "DONE"
	case MsgError:
		return "ERROR"
	}
	return fmt.Sprintf("TYPE(%d)", byte(t))
}

type Message struct {
	Type    Type
	Payload []byte
}

type Conn interface {
	Send(Message) error
	Recv() (Message, error)
	Close() error
	RemoteAddr() string
}

type Listener interface {
	Accept() (Conn, error)
	Close() error
	Addr() string
}

type Transport interface {
	Listen(addr string) (Listener, error)
	Dial(addr string) (Conn, error)
}

func EncodeHello() Message {
	return Message{Type: MsgHello, Payload: []byte{ProtocolVersion}}
}

func DecodeHello(m Message) (byte, error) {
	if m.Type != MsgHello || len(m.Payload) != 1 {
		return 0, fmt.Errorf("transport: malformed HELLO")
	}
	return m.Payload[0], nil
}

func EncodeManifest(m *manifest.Manifest) (Message, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return Message{}, err
	}
	if int64(len(raw)) > MaxManifestPayload {
		return Message{}, ErrTooLarge
	}
	return Message{Type: MsgManifest, Payload: raw}, nil
}

func DecodeManifest(msg Message) (*manifest.Manifest, error) {
	if msg.Type != MsgManifest {
		return nil, fmt.Errorf("transport: expected MANIFEST, got %s", msg.Type)
	}
	if int64(len(msg.Payload)) > MaxManifestPayload {
		return nil, ErrTooLarge
	}
	var m manifest.Manifest
	if err := json.Unmarshal(msg.Payload, &m); err != nil {
		return nil, fmt.Errorf("transport: malformed MANIFEST: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

func EncodeHave(bitmap []byte) Message {
	return Message{Type: MsgHave, Payload: bitmap}
}

func EncodeRequest(index int64) Message {
	p := make([]byte, 8)
	binary.BigEndian.PutUint64(p, uint64(index))
	return Message{Type: MsgRequest, Payload: p}
}

func DecodeRequest(m Message) (int64, error) {
	if m.Type != MsgRequest || len(m.Payload) != 8 {
		return 0, fmt.Errorf("transport: malformed REQUEST")
	}
	return int64(binary.BigEndian.Uint64(m.Payload)), nil
}

func PutChunkIndex(payload []byte, index int64) {
	binary.BigEndian.PutUint64(payload[:ChunkHeaderSize], uint64(index))
}

func EncodeChunk(index int64, data []byte) Message {
	p := make([]byte, ChunkHeaderSize+len(data))
	PutChunkIndex(p, index)
	copy(p[ChunkHeaderSize:], data)
	return Message{Type: MsgChunk, Payload: p}
}

func DecodeChunk(m Message) (int64, []byte, error) {
	if m.Type != MsgChunk || len(m.Payload) < ChunkHeaderSize {
		return 0, nil, fmt.Errorf("transport: malformed CHUNK")
	}
	return int64(binary.BigEndian.Uint64(m.Payload[:ChunkHeaderSize])), m.Payload[ChunkHeaderSize:], nil
}

func EncodeDone() Message {
	return Message{Type: MsgDone}
}

func EncodeError(text string) Message {
	if len(text) > 1024 {
		text = text[:1024]
	}
	return Message{Type: MsgError, Payload: []byte(text)}
}

type RemoteError struct {
	Text string
}

func (e *RemoteError) Error() string { return "remote error: " + e.Text }
