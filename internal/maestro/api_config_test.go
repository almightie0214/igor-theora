package maestro

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAPIConfigRequiresExplicitDelivery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path           string
		capacity, port int
		bypass         bool
		handle         uint64
	}{
		{path, 0, 0, true, 0}, {path, 1, -1, true, 0}, {path, 1, 65536, true, 0},
		{path, 1, 0, false, 0}, {path, 1, 0, true, 99}, {"", 1, 0, true, 0},
		{path, 1, 0, false, uint64(os.Stdout.Fd())},
	} {
		if _, err := ResolveAPIConfig(c.path, c.capacity, c.port, c.bypass, c.handle); err == nil {
			t.Fatal("unsafe API configuration accepted", c)
		}
	}
	c, err := ResolveAPIConfig(path, 2, 4173, true, 0)
	if err != nil || c.Path != path || c.Capacity != 2 || c.Port != 4173 {
		t.Fatal("valid local opt-in rejected", c, err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err = ResolveAPIConfig(path, 1, 0, false, uint64(file.Fd())); err == nil {
		t.Fatal("regular file accepted as session channel")
	}
}
