package manifest

import (
	"strings"
	"testing"
)

func sample(t *testing.T) *Manifest {
	t.Helper()
	hashes := []string{HashChunk([]byte("a")), HashChunk([]byte("b"))}
	root, err := RootHash(hashes)
	if err != nil {
		t.Fatal(err)
	}
	return &Manifest{Name: "f.bin", Size: 150, ChunkSize: 100, Hashes: hashes, RootHash: root}
}

func TestValidateOK(t *testing.T) {
	if err := sample(t).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]func(m *Manifest){
		"empty name":    func(m *Manifest) { m.Name = "" },
		"path in name":  func(m *Manifest) { m.Name = "../x" },
		"backslash":     func(m *Manifest) { m.Name = `a\b` },
		"drive":         func(m *Manifest) { m.Name = "c:x" },
		"zero chunk":    func(m *Manifest) { m.ChunkSize = 0 },
		"huge chunk":    func(m *Manifest) { m.ChunkSize = MaxChunkSize + 1 },
		"hash count":    func(m *Manifest) { m.Hashes = m.Hashes[:1] },
		"bad hash":      func(m *Manifest) { m.Hashes[0] = "zz" },
		"short hash":    func(m *Manifest) { m.Hashes[0] = strings.Repeat("a", 10) },
		"root mismatch": func(m *Manifest) { m.RootHash = strings.Repeat("0", 64) },
		"negative size": func(m *Manifest) { m.Size = -1 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			m := sample(t)
			mutate(m)
			if err := m.Validate(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestIDChangesWithContent(t *testing.T) {
	a := sample(t)
	b := sample(t)
	if a.ID() != b.ID() {
		t.Fatal("same manifest must have same id")
	}
	b.Name = "g.bin"
	if a.ID() == b.ID() {
		t.Fatal("different name must change id")
	}
}

func TestZeroSizeFile(t *testing.T) {
	root, err := RootHash(nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manifest{Name: "empty", Size: 0, ChunkSize: 10, RootHash: root}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
}
