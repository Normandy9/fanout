package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/Normandy9/fanout/internal/chunker"
	"github.com/Normandy9/fanout/internal/manifest"
	"github.com/Normandy9/fanout/internal/session"
	"github.com/Normandy9/fanout/internal/store"
	"github.com/Normandy9/fanout/internal/transport"
)

const usage = `fanout - resilient large-file distribution for LANs

Usage:
  fanout send [-addr :9000] [-chunk-mib 32] <file>
  fanout recv -fingerprint <sha256> [-reverify 2] [-window 4] <sender-addr> <outdir>
  fanout status [dir]
  fanout help

send       hash the file, then serve it to any number of receivers
recv       download and verify a file; rerun the same command to resume
status     show unfinished transfers in a directory

recv -reverify N re-hashes the last N received chunks before resuming
(0 re-hashes every received chunk).
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "help", "-h", "--help":
		fmt.Print(usage)
		return
	case "send":
		err = runSend(os.Args[2:])
	case "recv":
		err = runRecv(os.Args[2:])
	case "status":
		err = runStatus(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "fanout: unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "fanout %s: %v\n", os.Args[1], err)
		os.Exit(1)
	}
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "\n"+format+"\n", args...)
}

func runSend(args []string) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	addr := fs.String("addr", ":9000", "listen address")
	chunkMiB := fs.Int64("chunk-mib", manifest.DefaultChunkSize>>20, "chunk size in MiB")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("expected exactly one file argument")
	}
	path := fs.Arg(0)
	if *chunkMiB < 1 || *chunkMiB > manifest.MaxChunkSize>>20 {
		return fmt.Errorf("chunk size must be between 1 and %d MiB", manifest.MaxChunkSize>>20)
	}

	start := time.Now()
	fmt.Fprintf(os.Stderr, "hashing %s ...\n", path)
	m, err := chunker.Build(path, *chunkMiB<<20, 0)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "hashed %d chunks in %s\n", len(m.Hashes), time.Since(start).Round(time.Millisecond))

	tcp, fingerprint, err := transport.NewServerTCP()
	if err != nil {
		return err
	}
	l, err := tcp.Listen(*addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "serving %s (%d bytes, id %s) on %s\nTLS SHA-256 fingerprint: %s\n", m.Name, m.Size, m.ID()[:16], l.Addr(), fingerprint)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return session.Serve(ctx, l, path, m, logf)
}

func runRecv(args []string) error {
	fs := flag.NewFlagSet("recv", flag.ContinueOnError)
	reverify := fs.Int("reverify", session.DefaultVerifyN, "re-hash the last N received chunks on resume (0 = all)")
	window := fs.Int("window", session.DefaultWindow, "outstanding chunk requests")
	fingerprint := fs.String("fingerprint", "", "sender TLS certificate SHA-256 fingerprint")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("expected <sender-addr> <outdir>")
	}
	if *fingerprint == "" {
		return fmt.Errorf("-fingerprint is required; copy it from the sender")
	}
	tcp, err := transport.NewClientTCP(*fingerprint)
	if err != nil {
		return err
	}
	addr, dir := fs.Arg(0), fs.Arg(1)

	start := time.Now()
	var startDone int64 = -1
	var lastPrint time.Time
	progress := func(done, total, chunkSize int64) {
		if startDone < 0 {
			startDone = done
		}
		now := time.Now()
		if done != total && now.Sub(lastPrint) < 200*time.Millisecond {
			return
		}
		lastPrint = now
		rate := 0.0
		if el := now.Sub(start).Seconds(); el > 0 {
			rate = float64((done-startDone)*chunkSize) / el / 1e6
		}
		fmt.Fprintf(os.Stderr, "\r%d/%d chunks (%.1f%%)  %.1f MB/s   ", done, total, 100*float64(done)/float64(max(total, 1)), rate)
	}

	path, err := session.Fetch(tcp, addr, dir, session.FetchOptions{
		Reverify: *reverify,
		Window:   *window,
		Progress: progress,
		Logf:     logf,
	})
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	fmt.Printf("received and verified %s in %s\n", path, time.Since(start).Round(time.Millisecond))
	return nil
}

func runStatus(args []string) error {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}
	list, err := store.ListStates(filepath.Clean(dir))
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("no unfinished transfers")
		return nil
	}
	for _, s := range list {
		pct := 100 * float64(s.Done) / float64(max(s.ChunkCount, 1))
		fmt.Printf("%s  %d/%d chunks (%.1f%%)  %d bytes\n", s.Name, s.Done, s.ChunkCount, pct, s.Size)
	}
	return nil
}
