// Package pdf takes pages out of a PDF. Only the worker has it: what a PDF holds is not to be trusted, and the console would fall
// with it and carry the library for nothing.
package pdf

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"runtime/debug"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

const timeLimit = time.Minute

// A PDF of thousands of pages takes hundreds of megabytes while its pages are told apart, so one is at a time.
var pagesMu sync.Mutex

// request is which pages of which file are asked for, and the most bytes that they may take.
type request struct {
	path        string
	first, last int
	limit       int64
}

// Take gives the pages from first to last, or the first ones where neither is named.
func Take(path string, first, last int, limit int64) (out sandbox.PDFPages, err error) {
	req := request{path, first, last, limit}
	file, size, err := open(path)
	if file == nil || err != nil {
		return out, err
	}
	defer file.Close()
	pagesMu.Lock()
	defer pagesMu.Unlock()
	defer debug.FreeOSMemory()
	ctx, cancel := context.WithTimeout(context.Background(), timeLimit)
	defer cancel()
	api.DisableConfigDir()
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	doc, err := api.ReadValidateAndOptimize(ctx, file, conf, nil)
	fits := size <= req.limit
	switch {
	case errors.Is(err, pdfcpu.ErrWrongPassword):
		return out, lang.Errorf("암호가 걸린 PDF라 읽을 수 없음")
	case err != nil && fits && req.first+req.last == 0:
		out.Data, err = os.ReadFile(req.path) // The model's provider may make more of it.
		return out, err
	case err != nil:
		return out, lang.Errorf("PDF의 쪽을 나누지 못함: %w", err)
	}
	return pick(ctx, doc, req, fits)
}

// open opens nothing for a file that is no PDF.
func open(path string) (file *os.File, size int64, err error) {
	if file, err = os.Open(path); err != nil {
		return nil, 0, err
	}
	head := make([]byte, 5)
	if n, _ := io.ReadFull(file, head); !fileio.IsPDF(head[:n]) {
		return nil, 0, file.Close()
	}
	info, err := file.Stat()
	if err == nil && info.Size() > sandbox.MaxPDFFile {
		err = lang.Errorf("PDF 파일이 %d MiB를 넘음", sandbox.MaxPDFFile>>20)
	}
	if err != nil {
		return nil, 0, errors.Join(err, file.Close())
	}
	return file, info.Size(), nil
}

// pick gives the pages that are asked for, as the file itself where they are all of one that fits.
func pick(ctx context.Context, doc *model.Context, req request, fits bool) (out sandbox.PDFPages, err error) {
	out.Total, out.First = doc.PageCount, max(1, req.first)
	if out.First > out.Total {
		return out, lang.Errorf("%d쪽이 없음. 전체 %d쪽인 PDF", out.First, out.Total)
	}
	out.Last = min(out.Total, out.First+sandbox.PagesAtOnce-1)
	if req.last > 0 {
		out.Last = min(out.Last, req.last)
	}
	if fits && out.First == 1 && out.Last == out.Total {
		out.Data, err = os.ReadFile(req.path)
		return out, err
	}
	if out.Data, err = write(ctx, doc, out.First, out.Last); err != nil {
		return out, lang.Errorf("PDF의 쪽을 나누지 못함: %w", err)
	}
	if int64(len(out.Data)) > req.limit {
		return sandbox.PDFPages{}, lang.Errorf("%d~%d쪽이 %d MiB를 넘음. 전체 %d쪽 가운데 더 적은 쪽을 골라야 함", out.First, out.Last, req.limit>>20, out.Total)
	}
	return out, nil
}

func write(ctx context.Context, doc *model.Context, first, last int) ([]byte, error) {
	var numbers []int
	for n := first; n <= last; n++ {
		page, _, _, err := doc.PageDict(ctx, n, false)
		if err != nil {
			return nil, err
		}
		page.Delete("B") // The thread of an article runs through its other pages, which would all come along.
		numbers = append(numbers, n)
	}
	part, err := pdfcpu.ExtractPages(ctx, doc, numbers, false)
	if err != nil {
		return nil, err
	}
	var data bytes.Buffer
	err = api.WriteContext(ctx, part, &data)
	return data.Bytes(), err
}
