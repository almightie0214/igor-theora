package speech

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func archiveName(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	for _, part := range strings.Split(name, "/") {
		if part == ".." || strings.Contains(part, ":") {
			return "", fmt.Errorf("unsafe archive path: %q", name)
		}
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("unsafe archive path: %q", name)
	}
	return path.Base(name), nil
}

// runtimeFile tells what an engine runs with: its program and the libraries beside it.
func runtimeFile(name, program string) bool {
	return name == program || strings.HasSuffix(strings.ToLower(name), ".dll") || strings.Contains(name, ".so")
}
func extractArchive(ctx context.Context, archive, dest, program string) error {
	if err := os.MkdirAll(dest, 0700); err != nil {
		return err
	}
	if strings.HasSuffix(archive, ".zip") {
		return extractZip(ctx, archive, dest, program)
	}
	return extractTar(ctx, archive, dest, program)
}
func extractFile(ctx context.Context, dest, name string, r io.Reader, size int64) error {
	if size < 0 || size > 2<<30 {
		return fmt.Errorf("invalid archive size: %s", name)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dest, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(r, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("incomplete archive file: %s", name)
	}
	return f.Close()
}
func extractZip(ctx context.Context, archive, dest, program string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, entry := range r.File {
		name, err := archiveName(entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() || !runtimeFile(name, program) {
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("unsupported archive entry: %s", entry.Name)
		}
		reader, err := entry.Open()
		if err != nil {
			return err
		}
		err = extractFile(ctx, dest, name, reader, int64(entry.UncompressedSize64))
		reader.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
func extractTar(ctx context.Context, archive, dest, program string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	plain, err := decompressed(f)
	if err != nil {
		return err
	}
	r := tar.NewReader(plain)
	links := map[string]string{}
	for {
		h, err := r.Next()
		if err == io.EOF {
			return materializeLinks(ctx, dest, links)
		}
		if err != nil {
			return err
		}
		name, err := archiveName(h.Name)
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeDir || !runtimeFile(name, program) {
			continue
		}
		if h.Typeflag == tar.TypeSymlink {
			target, err := archiveName(h.Linkname)
			if err != nil {
				return err
			}
			if !runtimeFile(target, program) || target != h.Linkname {
				return fmt.Errorf("unsafe archive link: %s", h.Linkname)
			}
			links[name] = target
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("unsupported archive entry: %s", h.Name)
		}
		if err := extractFile(ctx, dest, name, r, h.Size); err != nil {
			return err
		}
	}
}

func decompressed(f *os.File) (io.Reader, error) {
	if strings.HasSuffix(f.Name(), ".bz2") {
		return bzip2.NewReader(f), nil
	}
	return gzip.NewReader(f)
}

func materializeLinks(ctx context.Context, dest string, links map[string]string) error {
	for len(links) > 0 {
		before := len(links)
		for name, target := range links {
			if _, pending := links[target]; pending {
				continue
			}
			f, err := os.Open(filepath.Join(dest, target))
			if err != nil {
				return err
			}
			i, err := f.Stat()
			if err == nil {
				err = extractFile(ctx, dest, name, f, i.Size())
			}
			f.Close()
			if err != nil {
				return err
			}
			delete(links, name)
		}
		if before == len(links) {
			return fmt.Errorf("cyclic archive links")
		}
	}
	return nil
}
