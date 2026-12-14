package chunker

import (
	"bytes"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/Normandy9/fanout/internal/manifest"
)

func writeRandom(t *testing.T, size int) (string, []byte) {
	t.Helper()
	data := make([]byte, size)
	rand.New(rand.NewSource(int64(size) + 1)).Read(data)
	path := filepath.Join(t.TempDir(), "data.bin")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func TestBuildMatchesDirectHashing(t *testing.T) {
	const chunk = 1000
	for _, size := range []int{0, 1, 999, 1000, 1001, 2500, 10000, 12345} {
		path, data := writeRandom(t, size)
		m, err := Build(path, chunk, 3)
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if m.Size != int64(size) {
			t.Fatalf("size %d: manifest size %d", size, m.Size)
		}
		n := (size + chunk - 1) / chunk
		if len(m.Hashes) != n {
			t.Fatalf("size %d: %d hashes, want %d", size, len(m.Hashes), n)
		}
		for i := 0; i < n; i++ {
			end := (i + 1) * chunk
			if end > size {
				end = size
			}
			if want := manifest.HashChunk(data[i*chunk : end]); m.Hashes[i] != want {
				t.Fatalf("size %d chunk %d: hash mismatch", size, i)
			}
		}
		if err := m.Validate(); err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
	}
}

func TestBuildDeterministicAcrossWorkerCounts(t *testing.T) {
	path, _ := writeRandom(t, 50000)
	a, err := Build(path, 777, 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(path, 777, 8)
	if err != nil {
		t.Fatal(err)
	}
	if a.RootHash != b.RootHash || a.ID() != b.ID() {
		t.Fatal("manifest depends on worker count")
	}
}

func TestVerifyDetectsCorruption(t *testing.T) {
	path, data := writeRandom(t, 5000)
	m, err := Build(path, 1000, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(path, m, 2); err != nil {
		t.Fatal(err)
	}
	bad := bytes.Clone(data)
	bad[2500] ^= 0xff
	bad[4999] ^= 0x01
	if err := os.WriteFile(path, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	err = Verify(path, m, 2)
	var me *MismatchError
	if !errors.As(err, &me) {
		t.Fatalf("want MismatchError, got %v", err)
	}
	if len(me.Bad) != 2 || me.Bad[0] != 2 || me.Bad[1] != 4 {
		t.Fatalf("bad chunks %v, want [2 4]", me.Bad)
	}
}

func TestVerifyDetectsSizeChange(t *testing.T) {
	path, data := writeRandom(t, 3000)
	m, err := Build(path, 1000, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data[:2999], 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Verify(path, m, 2); err == nil {
		t.Fatal("expected size error")
	}
}

func TestBuildRejectsBadInput(t *testing.T) {
	path, _ := writeRandom(t, 10)
	if _, err := Build(path, 0, 1); err == nil {
		t.Fatal("zero chunk size accepted")
	}
	if _, err := Build(filepath.Dir(path), 10, 1); err == nil {
		t.Fatal("directory accepted")
	}
	if _, err := Build(filepath.Join(filepath.Dir(path), "missing"), 10, 1); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, _, err := Hashes(path, 1, maxWorkers+1); err == nil {
		t.Fatal("excessive worker count accepted")
	}
	large := filepath.Join(t.TempDir(), "too-many-chunks.bin")
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, manifest.MaxChunks+1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Hashes(large, 1, 1); err == nil {
		t.Fatal("excessive chunk count accepted")
	}
}
