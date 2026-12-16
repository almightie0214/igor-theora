package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Explicit proxy settings, including NO_PROXY and authentication, belong
// to net/http. Otherwise let Windows resolve its own proxy and PAC settings.
func fetch(url, path string) (err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	out := io.MultiWriter(h, file)
	var total int64
	report := func(n int) {
		before := total
		total += int64(n)
		if before == 0 || before>>20 != total>>20 {
			progress(url, total)
		}
	}
	progress(url, 0)
	if os.Getenv("HTTPS_PROXY") != "" {
		err = proxyDownload(url, out, report)
	} else {
		err = windowsDownload(url, out, report)
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if url == webSetup {
		return nil
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != hashes[url] {
		return fmt.Errorf("%s · SHA-256 불일치", path)
	}
	progress(url, -1)
	return nil
}

func progress(url string, n int64) {
	var product string
	switch url {
	case nodeMSI:
		product = "Node.js"
	case gitSetup:
		product = "Git"
	default:
		return
	}
	// Failure of the display alone must not interrupt installation.
	text := fmt.Sprintf("%s %d", product, n)
	if err := os.WriteFile(filepath.Join(payload, "download.txt"), []byte(text), 0600); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func proxyDownload(url string, out io.Writer, report func(int)) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	idle := time.AfterFunc(time.Minute, cancel)
	defer idle.Stop()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	buf := make([]byte, 64<<10)
	for {
		n, e := resp.Body.Read(buf)
		if n > 0 {
			idle.Reset(time.Minute)
			if _, err = out.Write(buf[:n]); err != nil {
				return err
			}
			report(n)
		}
		if ctx.Err() != nil {
			return errors.New("1분 동안 내려받기 진행이 없습니다")
		}
		if errors.Is(e, io.EOF) {
			return nil
		}
		if e != nil {
			return e
		}
	}
}

var winhttp = windows.NewLazySystemDLL("winhttp.dll")
var closeHTTP = winhttp.NewProc("WinHttpCloseHandle")
var readHTTP = winhttp.NewProc("WinHttpReadData")

func windowsDownload(url string, out io.Writer, report func(int)) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	const automaticProxy = 4
	session, _, err := winhttp.NewProc("WinHttpOpen").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Theora Setup"))), automaticProxy, 0, 0, 0)
	if session == 0 {
		return err
	}
	defer closeHTTP.Call(session)
	if ok, _, e := winhttp.NewProc("WinHttpSetTimeouts").Call(session, 60000, 60000, 60000, 60000); ok == 0 {
		return e
	}
	host := windows.StringToUTF16Ptr(req.URL.Hostname())
	conn, _, err := winhttp.NewProc("WinHttpConnect").Call(session, uintptr(unsafe.Pointer(host)), 443, 0)
	runtime.KeepAlive(host)
	if conn == 0 {
		return err
	}
	defer closeHTTP.Call(conn)
	const secure = 0x00800000
	path := windows.StringToUTF16Ptr(req.URL.RequestURI())
	request, _, err := winhttp.NewProc("WinHttpOpenRequest").Call(conn, 0, uintptr(unsafe.Pointer(path)), 0, 0, 0, secure)
	runtime.KeepAlive(path)
	if request == 0 {
		return err
	}
	defer closeHTTP.Call(request)
	if ok, _, e := winhttp.NewProc("WinHttpSendRequest").Call(request, 0, 0, 0, 0, 0, 0); ok == 0 {
		return e
	}
	if ok, _, e := winhttp.NewProc("WinHttpReceiveResponse").Call(request, 0); ok == 0 {
		return e
	}
	const statusNumber = 19 | 0x20000000
	var status uint32
	size := uint32(unsafe.Sizeof(status))
	if ok, _, e := winhttp.NewProc("WinHttpQueryHeaders").Call(request, statusNumber, 0, uintptr(unsafe.Pointer(&status)), uintptr(unsafe.Pointer(&size)), 0); ok == 0 {
		return e
	}
	if status != http.StatusOK {
		return fmt.Errorf("HTTP %d · %s", status, http.StatusText(int(status)))
	}
	return readResponse(request, out, report)
}

func readResponse(request uintptr, out io.Writer, report func(int)) error {
	buf := make([]byte, 64<<10)
	for {
		var n uint32
		if ok, _, err := readHTTP.Call(request, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n))); ok == 0 {
			return err
		}
		if n == 0 {
			return nil
		}
		if _, err := out.Write(buf[:n]); err != nil {
			return err
		}
		report(int(n))
	}
}
