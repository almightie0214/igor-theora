package main

import (
	"io"
	"testing"
)

func configProject(t *testing.T, dir string) {
	if err := initialize(arguments{project: dir, branch: "main"}, dir); err != nil {
		t.Fatal(err)
	}
	if err := draftGate(dir, io.Discard); err != nil {
		t.Fatal(err)
	}
}
