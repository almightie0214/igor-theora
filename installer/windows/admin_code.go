//go:build ignore

// Prints a value that changes only with what the administrator copy does for the app. Setup asks for an approval to
// replace the copy when it changed, so what makes no difference to that is left out: comments, the sentences for the
// person and their translations. The libraries are left out too, except for the Go release, whose standard library runs
// with administrator rights.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/scanner"
	"go/token"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type listed struct {
	Dir, ImportPath     string
	GoFiles, EmbedFiles []string
	Module              *struct {
		Main      bool
		GoVersion string
	}
}

func main() {
	cmd := exec.Command("go", "list", "-deps", "-json", "./core/elevated")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	sum := sha256.New()
	for dec := json.NewDecoder(strings.NewReader(string(out))); ; {
		var p listed
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			log.Fatal(err)
		}
		if p.Module == nil || !p.Module.Main || strings.HasSuffix(p.ImportPath, "/core/lang") {
			continue
		}
		fmt.Fprintln(sum, p.ImportPath, p.Module.GoVersion)
		for _, name := range p.GoFiles {
			if err := code(sum, filepath.Join(p.Dir, name)); err != nil {
				log.Fatal(err)
			}
		}
		for _, name := range p.EmbedFiles {
			data, err := os.ReadFile(filepath.Join(p.Dir, name))
			if err != nil {
				log.Fatal(err)
			}
			fmt.Fprintf(sum, "%q\n", data)
		}
	}
	fmt.Printf("%X\n", sum.Sum(nil))
}

// code writes the tokens of a file, without the first argument of lang.Say and lang.Errorf.
func code(out io.Writer, path string) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var failed error
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile(path, -1, len(src)), src, func(at token.Position, msg string) { failed = fmt.Errorf("%s: %s", at, msg) }, 0)
	var last [4]string
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return failed
		}
		text := tok.String()
		if tok == token.SEMICOLON {
			lit = "" // written or not
		} else if lit != "" {
			text = lit
		}
		if tok == token.STRING && last[0] == "lang" && last[1] == "." && (last[2] == "Say" || last[2] == "Errorf") && last[3] == "(" {
			text = "sentence"
		}
		fmt.Fprintf(out, "%s %q\n", tok, text)
		last = [4]string{last[1], last[2], last[3], text}
	}
}
