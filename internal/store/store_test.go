package store

import (
	"bytes"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/Normandy9/fanout/internal/chunker"
	"github.com/Normandy9/fanout/internal/manifest"
)

const testChunk = 1000

func fixture(t *testing.T, size int) ([]byte, *manifest.Manifest) {
	t.Helper()
	data := make([]byte, size)
	rand.New(rand.NewSource(7)).Read(data)
	src := filepath.Join(t.TempDir(), "payload.bin")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := chunker.Build(src, testChunk, 2)
	if err != nil {
		t.Fatal(err)
	}
	return data, m
}

func chunkOf(data []byte, i int) []byte {
	start := i * testChunk
	end := start + testChunk
	if end > len(data) {
		end = len(data)
	}
	return data[start:end]
}

func TestFullTransferAndFinalize(t *testing.T) {
	data, m := fixture(t, 4500)
	dir := t.TempDir()
	s, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, i := range []int{4, 0, 2, 1, 3} {
		if err := s.WriteChunk(int64(i), chunkOf(data, i)); err != nil {
			t.Fatal(err)
		}
	}
	if !s.Complete() {
		t.Fatal("expected complete")
	}
	path, err := s.Finalize(2)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("final file differs")
	}
	for _, suffix := range []string{PartSuffix, StateSuffix} {
		if _, err := os.Stat(filepath.Join(dir, m.Name+suffix)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s should be gone", suffix)
		}
	}
}

func TestRejectsCorruptChunk(t *testing.T) {
	data, m := fixture(t, 3000)
	s, err := Open(t.TempDir(), m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	bad := bytes.Clone(chunkOf(data, 1))
	bad[0] ^= 1
	if err := s.WriteChunk(1, bad); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("want ErrCorrupt, got %v", err)
	}
	if s.Has(1) {
		t.Fatal("corrupt chunk marked present")
	}
	if err := s.WriteChunk(1, chunkOf(data, 1)[:10]); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("short chunk: want ErrCorrupt, got %v", err)
	}
	if err := s.WriteChunk(99, bad); err == nil {
		t.Fatal("out of range index accepted")
	}
}

func TestResumeKeepsProgress(t *testing.T) {
	data, m := fixture(t, 5000)
	dir := t.TempDir()
	s, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 1, 3} {
		if err := s.WriteChunk(int64(i), chunkOf(data, i)); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	s2, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	missing := s2.Missing()
	if len(missing) != 2 || missing[0] != 2 || missing[1] != 4 {
		t.Fatalf("missing %v, want [2 4]", missing)
	}
	done, total := s2.Counts()
	if done != 3 || total != 5 {
		t.Fatalf("counts %d/%d", done, total)
	}
}

func TestDifferentManifestResetsProgress(t *testing.T) {
	data, m := fixture(t, 3000)
	dir := t.TempDir()
	s, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteChunk(0, chunkOf(data, 0)); err != nil {
		t.Fatal(err)
	}
	s.Close()

	other := *m
	other.Hashes = append([]string(nil), m.Hashes...)
	other.Hashes[0], other.Hashes[1] = other.Hashes[1], other.Hashes[0]
	root, err := manifest.RootHash(other.Hashes)
	if err != nil {
		t.Fatal(err)
	}
	other.RootHash = root
	s2, err := Open(dir, &other)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if done, _ := s2.Counts(); done != 0 {
		t.Fatalf("progress leaked across manifests: %d", done)
	}
}

func TestReverifyClearsCorruptedChunks(t *testing.T) {
	data, m := fixture(t, 5000)
	dir := t.TempDir()
	s, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := s.WriteChunk(int64(i), chunkOf(data, i)); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	part := filepath.Join(dir, m.Name+PartSuffix)
	raw, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	raw[testChunk+5] ^= 0xff
	raw[3*testChunk+5] ^= 0xff
	if err := os.WriteFile(part, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	s2, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	cleared, err := s2.Reverify(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared) != 1 || cleared[0] != 3 {
		t.Fatalf("last-N reverify cleared %v, want [3]", cleared)
	}
	cleared, err = s2.Reverify(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared) != 1 || cleared[0] != 1 {
		t.Fatalf("full reverify cleared %v, want [1]", cleared)
	}
	missing := s2.Missing()
	if len(missing) != 3 || missing[0] != 1 || missing[1] != 3 || missing[2] != 4 {
		t.Fatalf("missing %v, want [1 3 4]", missing)
	}
}

func TestFinalizeRequiresComplete(t *testing.T) {
	_, m := fixture(t, 2000)
	s, err := Open(t.TempDir(), m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Finalize(1); err == nil {
		t.Fatal("finalize on incomplete transfer succeeded")
	}
}

func TestFinalizeDetectsDiskCorruption(t *testing.T) {
	data, m := fixture(t, 3000)
	dir := t.TempDir()
	s, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i := 0; i < 3; i++ {
		if err := s.WriteChunk(int64(i), chunkOf(data, i)); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.OpenFile(s.PartPath(), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte{0xAB}, 1500); err != nil {
		t.Fatal(err)
	}
	f.Close()

	_, err = s.Finalize(1)
	var me *chunker.MismatchError
	if !errors.As(err, &me) {
		t.Fatalf("want MismatchError, got %v", err)
	}
	if s.Has(1) {
		t.Fatal("corrupted chunk still marked present")
	}
}

func TestListStates(t *testing.T) {
	data, m := fixture(t, 3000)
	dir := t.TempDir()
	s, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.WriteChunk(0, chunkOf(data, 0)); err != nil {
		t.Fatal(err)
	}
	list, err := ListStates(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != m.Name || list[0].Done != 1 || list[0].ChunkCount != 3 {
		t.Fatalf("unexpected status %+v", list)
	}
}

func TestEmptyFile(t *testing.T) {
	_, m := fixture(t, 0)
	s, err := Open(t.TempDir(), m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.Complete() {
		t.Fatal("empty file should be complete")
	}
	if _, err := s.Finalize(1); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRefusesExistingDestination(t *testing.T) {
	_, m := fixture(t, 3000)
	dir := t.TempDir()
	target := filepath.Join(dir, m.Name)
	want := []byte("existing output")
	if err := os.WriteFile(target, want, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, m); err == nil {
		t.Fatal("existing destination was accepted")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("existing destination changed: %q", got)
	}
}

func TestPersistSurvivesConcurrentReader(t *testing.T) {
	data, m := fixture(t, 3000)
	dir := t.TempDir()
	s, err := Open(dir, m)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if f, err := os.Open(filepath.Join(dir, m.Name+StateSuffix)); err == nil {
				f.Close()
			}
		}
	}()

	for i := 0; i < 3; i++ {
		if err := s.WriteChunk(int64(i), chunkOf(data, i)); err != nil {
			close(stop)
			<-finished
			t.Fatal(err)
		}
	}
	close(stop)
	<-finished
}
