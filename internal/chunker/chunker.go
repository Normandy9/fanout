package chunker

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/Normandy9/fanout/internal/manifest"
)

type MismatchError struct {
	Bad []int64
}

func (e *MismatchError) Error() string {
	if len(e.Bad) == 0 {
		return "chunker: chunks differ from manifest"
	}
	return fmt.Sprintf("chunker: %d chunk(s) differ from manifest, first at index %d", len(e.Bad), e.Bad[0])
}

const (
	maxWorkers         = 64
	maxHashBufferBytes = 512 << 20
)

type job struct {
	index int64
	buf   []byte
	n     int
}

func defaultWorkers(workers int) int {
	if workers > 0 {
		return workers
	}
	n := runtime.NumCPU()
	if n > 4 {
		n = 4
	}
	if n < 1 {
		n = 1
	}
	return n
}

func Hashes(path string, chunkSize int64, workers int) (int64, []string, error) {
	if chunkSize <= 0 || chunkSize > manifest.MaxChunkSize {
		return 0, nil, fmt.Errorf("chunker: chunk size %d outside (0,%d]", chunkSize, manifest.MaxChunkSize)
	}
	if workers > maxWorkers {
		return 0, nil, fmt.Errorf("chunker: worker count %d exceeds limit %d", workers, maxWorkers)
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return 0, nil, err
	}
	if info.IsDir() {
		return 0, nil, fmt.Errorf("chunker: %s is a directory", path)
	}
	size := info.Size()

	count, err := manifest.ChunkCount(size, chunkSize)
	if err != nil {
		return 0, nil, err
	}
	if count > manifest.MaxChunks {
		return 0, nil, fmt.Errorf("chunker: %d chunks exceeds limit %d", count, manifest.MaxChunks)
	}
	hashes := make([]string, count)
	if count == 0 {
		return size, hashes, nil
	}

	workers = defaultWorkers(workers)
	bufSize := chunkSize
	if size < bufSize {
		bufSize = size
	}
	bufferWorkers := int(maxHashBufferBytes/bufSize) - 1
	if bufferWorkers < 1 {
		bufferWorkers = 1
	}
	if workers > bufferWorkers {
		workers = bufferWorkers
	}
	free := make(chan []byte, workers+1)
	for i := 0; i < workers+1; i++ {
		free <- make([]byte, bufSize)
	}
	jobs := make(chan job, workers)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				hashes[j.index] = manifest.HashChunk(j.buf[:j.n])
				free <- j.buf
			}
		}()
	}

	var readErr error
	for i := int64(0); i < count; i++ {
		off, length, err := manifest.ChunkRange(size, chunkSize, i)
		if err != nil {
			readErr = err
			break
		}
		buf := <-free
		if _, err := io.ReadFull(io.NewSectionReader(f, off, length), buf[:length]); err != nil {
			readErr = fmt.Errorf("chunker: read chunk %d: %w", i, err)
			break
		}
		jobs <- job{index: i, buf: buf, n: int(length)}
	}
	close(jobs)
	wg.Wait()
	if readErr != nil {
		return 0, nil, readErr
	}
	return size, hashes, nil
}

func Build(path string, chunkSize int64, workers int) (*manifest.Manifest, error) {
	if chunkSize <= 0 || chunkSize > manifest.MaxChunkSize {
		return nil, fmt.Errorf("chunker: chunk size %d outside (0,%d]", chunkSize, manifest.MaxChunkSize)
	}
	size, hashes, err := Hashes(path, chunkSize, workers)
	if err != nil {
		return nil, err
	}
	root, err := manifest.RootHash(hashes)
	if err != nil {
		return nil, err
	}
	m := &manifest.Manifest{
		Name:      filepath.Base(path),
		Size:      size,
		ChunkSize: chunkSize,
		Hashes:    hashes,
		RootHash:  root,
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}

func Verify(path string, m *manifest.Manifest, workers int) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() != m.Size {
		return fmt.Errorf("chunker: file is %d bytes, manifest says %d", info.Size(), m.Size)
	}
	_, hashes, err := Hashes(path, m.ChunkSize, workers)
	if err != nil {
		return err
	}
	var bad []int64
	for i := range hashes {
		if hashes[i] != m.Hashes[i] {
			bad = append(bad, int64(i))
		}
	}
	if len(bad) > 0 {
		return &MismatchError{Bad: bad}
	}
	return nil
}
