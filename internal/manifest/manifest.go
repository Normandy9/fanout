// Package manifest describes a file as a list of fixed-size, hashed chunks.
package manifest

import "fmt"

// DefaultChunkSize is 32 MiB, a good starting point for multi-GB files.
const DefaultChunkSize int64 = 32 << 20

// Manifest describes one file to be transferred.
type Manifest struct {
	Name      string   `json:"name"`
	Size      int64    `json:"size"`
	ChunkSize int64    `json:"chunk_size"`
	Hashes    []string `json:"hashes"`    // hex hash per chunk (BLAKE3 in Phase 1)
	RootHash  string   `json:"root_hash"` // hash over the whole file
}

// ChunkCount returns how many chunks a file of the given size needs.
func ChunkCount(size, chunkSize int64) (int64, error) {
	if size < 0 {
		return 0, fmt.Errorf("manifest: negative size %d", size)
	}
	if chunkSize <= 0 {
		return 0, fmt.Errorf("manifest: chunk size must be positive, got %d", chunkSize)
	}
	if size == 0 {
		return 0, nil
	}
	return 1 + (size-1)/chunkSize, nil
}

// ChunkRange returns the byte offset and length of chunk index i.
func ChunkRange(size, chunkSize, i int64) (offset, length int64, err error) {
	n, err := ChunkCount(size, chunkSize)
	if err != nil {
		return 0, 0, err
	}
	if i < 0 || i >= n {
		return 0, 0, fmt.Errorf("manifest: chunk index %d out of range [0,%d)", i, n)
	}
	offset = i * chunkSize
	length = size - offset
	if length > chunkSize {
		length = chunkSize
	}
	return offset, length, nil
}
