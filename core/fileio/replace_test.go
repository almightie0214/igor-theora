package fileio

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestReplaceNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	destination := filepath.Join(dir, "published")
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, value := range []string{"one", "two"} {
		source := filepath.Join(dir, value)
		if err := os.WriteFile(source, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() { <-start; errs <- Replace(source, destination, false) })
	}
	close(start)
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful publications=%d; want one", successes)
	}
	before, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "third")
	if err := os.WriteFile(source, []byte("third"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(source, destination, false); err == nil {
		t.Fatal("overwrote destination")
	}
	after, err := os.ReadFile(destination)
	if err != nil || string(after) != string(before) {
		t.Fatalf("destination changed: %q, %v", after, err)
	}
	if err := Replace(source, destination, true); err != nil {
		t.Fatal(err)
	}
	after, err = os.ReadFile(destination)
	if err != nil || string(after) != "third" {
		t.Fatalf("replacement: %q, %v", after, err)
	}
}
