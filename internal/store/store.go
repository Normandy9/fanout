package store

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Normandy9/fanout/internal/chunker"
	"github.com/Normandy9/fanout/internal/manifest"
)

const (
	PartSuffix  = ".fanout-part"
	StateSuffix = ".fanout-state"

	renameAttempts = 50
	renameBackoff  = 20 * time.Millisecond
)

var (
	ErrCorrupt = errors.New("store: chunk hash mismatch")
	ErrClosed  = errors.New("store: closed")
)

type state struct {
	ManifestID string `json:"manifest_id"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	ChunkSize  int64  `json:"chunk_size"`
	ChunkCount int64  `json:"chunk_count"`
	Bitmap     string `json:"bitmap"`
}

type Status struct {
	Name       string
	Size       int64
	ChunkCount int64
	Done       int64
}

// Store is the receiver storage boundary used by a transfer session.
type Store interface {
	PartPath() string
	FinalPath() string
	Has(int64) bool
	Counts() (done, total int64)
	Complete() bool
	Bitmap() []byte
	Missing() []int64
	WriteChunk(int64, []byte) error
	Reverify(int) ([]int64, error)
	Finalize(int) (string, error)
	Close() error
}

type fileStore struct {
	mu        sync.Mutex
	m         *manifest.Manifest
	file      *os.File
	partPath  string
	statePath string
	finalPath string
	have      []byte
}

func bitSet(b []byte, i int64) bool { return b[i>>3]&(1<<(uint(i)&7)) != 0 }
func setBit(b []byte, i int64)      { b[i>>3] |= 1 << (uint(i) & 7) }
func clearBit(b []byte, i int64)    { b[i>>3] &^= 1 << (uint(i) & 7) }

func popcount(b []byte) int64 {
	var n int64
	for _, v := range b {
		n += int64(bits.OnesCount8(v))
	}
	return n
}

func bitmapLen(count int64) int { return int((count + 7) / 8) }

func Open(dir string, m *manifest.Manifest) (Store, error) {
	if m == nil {
		return nil, errors.New("store: nil manifest")
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	base := filepath.Join(dir, m.Name)
	if _, err := os.Lstat(base); err == nil {
		return nil, fmt.Errorf("store: destination %q already exists", base)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	s := &fileStore{
		m:         m,
		partPath:  base + PartSuffix,
		statePath: base + StateSuffix,
		finalPath: base,
		have:      make([]byte, bitmapLen(m.Count())),
	}

	f, err := os.OpenFile(s.partPath, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}

	resume := false
	if prior, err := readState(s.statePath); err == nil && prior.ManifestID == m.ID() && info.Size() == m.Size {
		if raw, err := base64.StdEncoding.DecodeString(prior.Bitmap); err == nil && len(raw) == len(s.have) {
			copy(s.have, raw)
			resume = true
		}
	}
	if !resume {
		if err := f.Truncate(0); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Truncate(m.Size); err != nil {
			f.Close()
			return nil, err
		}
		clear(s.have)
	}
	s.file = f
	if err := s.persist(); err != nil {
		f.Close()
		return nil, err
	}
	return s, nil
}

func readState(path string) (*state, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st state
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (s *fileStore) persist() error {
	st := state{
		ManifestID: s.m.ID(),
		Name:       s.m.Name,
		Size:       s.m.Size,
		ChunkSize:  s.m.ChunkSize,
		ChunkCount: s.m.Count(),
		Bitmap:     base64.StdEncoding.EncodeToString(s.have),
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := s.statePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	var renameErr error
	for attempt := 0; attempt < renameAttempts; attempt++ {
		if renameErr = os.Rename(tmp, s.statePath); renameErr == nil {
			return nil
		}
		time.Sleep(renameBackoff)
	}
	return renameErr
}

func (s *fileStore) PartPath() string  { return s.partPath }
func (s *fileStore) FinalPath() string { return s.finalPath }

func (s *fileStore) Has(i int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i < 0 || i >= s.m.Count() {
		return false
	}
	return bitSet(s.have, i)
}

func (s *fileStore) Counts() (done, total int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return popcount(s.have), s.m.Count()
}

func (s *fileStore) Complete() bool {
	done, total := s.Counts()
	return done == total
}

func (s *fileStore) Bitmap() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]byte, len(s.have))
	copy(out, s.have)
	return out
}

func (s *fileStore) Missing() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []int64
	for i := int64(0); i < s.m.Count(); i++ {
		if !bitSet(s.have, i) {
			out = append(out, i)
		}
	}
	return out
}

func (s *fileStore) WriteChunk(i int64, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return ErrClosed
	}
	off, length, err := manifest.ChunkRange(s.m.Size, s.m.ChunkSize, i)
	if err != nil {
		return err
	}
	if int64(len(data)) != length {
		return fmt.Errorf("%w: chunk %d has %d bytes, want %d", ErrCorrupt, i, len(data), length)
	}
	if manifest.HashChunk(data) != s.m.Hashes[i] {
		return fmt.Errorf("%w: chunk %d", ErrCorrupt, i)
	}
	if bitSet(s.have, i) {
		return nil
	}
	if _, err := s.file.WriteAt(data, off); err != nil {
		return err
	}
	if err := s.file.Sync(); err != nil {
		return err
	}
	setBit(s.have, i)
	return s.persist()
}

func (s *fileStore) Reverify(n int) ([]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil, ErrClosed
	}
	var set []int64
	for i := int64(0); i < s.m.Count(); i++ {
		if bitSet(s.have, i) {
			set = append(set, i)
		}
	}
	if n > 0 && len(set) > n {
		set = set[len(set)-n:]
	}
	var cleared []int64
	buf := make([]byte, s.m.ChunkSize)
	for _, i := range set {
		off, length, err := manifest.ChunkRange(s.m.Size, s.m.ChunkSize, i)
		if err != nil {
			return nil, err
		}
		rn, _ := s.file.ReadAt(buf[:length], off)
		if int64(rn) != length || manifest.HashChunk(buf[:length]) != s.m.Hashes[i] {
			clearBit(s.have, i)
			cleared = append(cleared, i)
		}
	}
	if len(cleared) > 0 {
		if err := s.persist(); err != nil {
			return nil, err
		}
	}
	return cleared, nil
}

func (s *fileStore) Finalize(workers int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return "", ErrClosed
	}
	if popcount(s.have) != s.m.Count() {
		return "", errors.New("store: transfer incomplete")
	}
	if err := s.file.Sync(); err != nil {
		return "", err
	}
	if err := chunker.Verify(s.partPath, s.m, workers); err != nil {
		var me *chunker.MismatchError
		if errors.As(err, &me) {
			for _, i := range me.Bad {
				clearBit(s.have, i)
			}
			if perr := s.persist(); perr != nil {
				return "", perr
			}
		}
		return "", err
	}
	if err := s.file.Close(); err != nil {
		return "", err
	}
	s.file = nil
	if err := os.Rename(s.partPath, s.finalPath); err != nil {
		return "", err
	}
	if err := os.Remove(s.statePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return s.finalPath, nil
}

func (s *fileStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

func ListStates(dir string) ([]Status, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*"+StateSuffix))
	if err != nil {
		return nil, err
	}
	var out []Status
	for _, p := range paths {
		st, err := readState(p)
		if err != nil {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(st.Bitmap)
		if err != nil {
			continue
		}
		out = append(out, Status{Name: st.Name, Size: st.Size, ChunkCount: st.ChunkCount, Done: popcount(raw)})
	}
	return out, nil
}
