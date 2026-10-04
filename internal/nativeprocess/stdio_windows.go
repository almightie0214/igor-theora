package nativeprocess

import (
	"io"
	"os"
	"reflect"
)

func (c *Cmd) inputFile() (*os.File, error) {
	if f, ok := c.Stdin.(*os.File); ok {
		return f, nil
	}
	if c.Stdin == nil {
		f, e := os.Open(os.DevNull)
		c.childFiles = append(c.childFiles, f)
		return f, e
	}
	r, w, e := os.Pipe()
	if e != nil {
		return nil, e
	}
	c.childFiles = append(c.childFiles, r)
	c.parentFiles = append(c.parentFiles, w)
	c.copies = append(c.copies, func() error { _, e := io.Copy(w, c.Stdin); _ = w.Close(); return e })
	return r, nil
}
func (c *Cmd) outputFile(writer io.Writer) (*os.File, error) {
	if f, ok := writer.(*os.File); ok {
		return f, nil
	}
	if writer == nil {
		f, e := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		c.childFiles = append(c.childFiles, f)
		return f, e
	}
	r, w, e := os.Pipe()
	if e != nil {
		return nil, e
	}
	c.childFiles = append(c.childFiles, w)
	c.parentFiles = append(c.parentFiles, r)
	c.copies = append(c.copies, func() error { _, e := io.Copy(writer, r); _ = r.Close(); return e })
	return w, nil
}
func (c *Cmd) stdio() ([]*os.File, error) {
	input, e := c.inputFile()
	if e != nil {
		return nil, e
	}
	output, e := c.outputFile(c.Stdout)
	if e != nil {
		return nil, e
	}
	diagnostic := output
	if c.Stdout == nil || !reflect.TypeOf(c.Stdout).Comparable() || c.Stdout != c.Stderr {
		diagnostic, e = c.outputFile(c.Stderr)
	}
	return []*os.File{input, output, diagnostic}, e
}
