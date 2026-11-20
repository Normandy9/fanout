// Command fanout distributes very large files to many devices on a LAN.
package main

import (
	"fmt"
	"os"
)

const usage = `fanout - resilient large-file distribution for LANs

Usage:
  fanout send <file>                  serve a file to receivers
  fanout recv <sender-addr> <outdir>  download a file from a sender or swarm
  fanout status                       show transfer state
  fanout help                         show this help

Status: early development; transfer commands are not implemented yet.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	switch os.Args[1] {
	case "help", "-h", "--help":
		fmt.Print(usage)
	case "send", "recv", "status":
		fmt.Fprintf(os.Stderr, "fanout %s: not implemented yet (see docs/PLAN.md)\n", os.Args[1])
		os.Exit(1)
	default:
		fmt.Fprintf(os.Stderr, "fanout: unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}
