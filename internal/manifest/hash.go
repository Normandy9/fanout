package manifest

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/zeebo/blake3"
)

const (
	MaxChunkSize int64 = 256 << 20
	MaxChunks    int64 = 1 << 20
	hashBytes          = 32
)

func HashChunk(data []byte) string {
	sum := blake3.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func RootHash(hashes []string) (string, error) {
	h := blake3.New()
	for i, s := range hashes {
		b, err := hex.DecodeString(s)
		if err != nil || len(b) != hashBytes {
			return "", fmt.Errorf("manifest: invalid hash at chunk %d", i)
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (m *Manifest) ID() string {
	h := blake3.New()
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(m.Size))
	h.Write(buf[:])
	binary.BigEndian.PutUint64(buf[:], uint64(m.ChunkSize))
	h.Write(buf[:])
	h.Write([]byte(m.Name))
	h.Write([]byte{0})
	h.Write([]byte(m.RootHash))
	return hex.EncodeToString(h.Sum(nil))
}

func (m *Manifest) Count() int64 {
	n, _ := ChunkCount(m.Size, m.ChunkSize)
	return n
}

func (m *Manifest) Validate() error {
	if m.Name == "" || m.Name == "." || m.Name == ".." || strings.ContainsAny(m.Name, "/\\:\x00") {
		return fmt.Errorf("manifest: invalid name %q", m.Name)
	}
	if m.ChunkSize <= 0 || m.ChunkSize > MaxChunkSize {
		return fmt.Errorf("manifest: chunk size %d outside (0,%d]", m.ChunkSize, MaxChunkSize)
	}
	n, err := ChunkCount(m.Size, m.ChunkSize)
	if err != nil {
		return err
	}
	if n > MaxChunks {
		return fmt.Errorf("manifest: %d chunks exceeds limit %d", n, MaxChunks)
	}
	if int64(len(m.Hashes)) != n {
		return fmt.Errorf("manifest: have %d hashes, want %d", len(m.Hashes), n)
	}
	root, err := RootHash(m.Hashes)
	if err != nil {
		return err
	}
	if root != m.RootHash {
		return fmt.Errorf("manifest: root hash mismatch")
	}
	return nil
}
