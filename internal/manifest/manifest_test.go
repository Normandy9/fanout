package manifest

import (
	"math"
	"testing"
)

func TestChunkCount(t *testing.T) {
	cases := []struct {
		size, chunk, want int64
	}{
		{0, 10, 0},
		{1, 10, 1},
		{10, 10, 1},
		{11, 10, 2},
		{30 << 30, DefaultChunkSize, 960},
	}
	for _, c := range cases {
		got, err := ChunkCount(c.size, c.chunk)
		if err != nil {
			t.Fatalf("ChunkCount(%d,%d): %v", c.size, c.chunk, err)
		}
		if got != c.want {
			t.Errorf("ChunkCount(%d,%d) = %d, want %d", c.size, c.chunk, got, c.want)
		}
	}
}

func TestChunkCountInvalid(t *testing.T) {
	if _, err := ChunkCount(-1, 10); err == nil {
		t.Error("expected error for negative size")
	}
	if _, err := ChunkCount(10, 0); err == nil {
		t.Error("expected error for zero chunk size")
	}
}

func TestChunkCountDoesNotOverflow(t *testing.T) {
	got, err := ChunkCount(math.MaxInt64, 1)
	if err != nil || got != math.MaxInt64 {
		t.Fatalf("ChunkCount(MaxInt64, 1) = %d, %v", got, err)
	}
}

func TestChunkRange(t *testing.T) {
	off, n, err := ChunkRange(25, 10, 2)
	if err != nil || off != 20 || n != 5 {
		t.Errorf("last chunk = (%d,%d,%v), want (20,5,nil)", off, n, err)
	}
	off, n, err = ChunkRange(25, 10, 0)
	if err != nil || off != 0 || n != 10 {
		t.Errorf("first chunk = (%d,%d,%v), want (0,10,nil)", off, n, err)
	}
	if _, _, err := ChunkRange(25, 10, 3); err == nil {
		t.Error("expected error for out-of-range index")
	}
}
