package main

import (
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/sandbox"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "terminal" {
		exit, err := sandbox.KeepTerminal(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(exit)
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: theora-worker <request-pipe> | theora-worker terminal <shell>")
		os.Exit(2)
	}
	if err := sandbox.Serve(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
