package main

import (
	"context"
	"fmt"
	"os"

	"github.com/almightie0214/igor-theora/core/agentcli"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/pdf"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

func main() {
	lang.Set(lang.Language(os.Getenv("THEORA_WORKER_LANGUAGE")))
	if len(os.Args) == 3 && os.Args[1] == "terminal" {
		exit, err := sandbox.KeepTerminal(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(exit)
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "사용법: theora-worker <요청 파이프> | theora-worker terminal <셸> | theora-worker mcp-bridge")
		os.Exit(2)
	}
	var err error
	if os.Args[1] == "mcp-bridge" {
		err = agentcli.Bridge(context.Background(), os.Stdin, os.Stdout)
	} else {
		err = sandbox.Serve(os.Args[1], pdf.Take)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
