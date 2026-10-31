package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func askDevTools(ctx context.Context, port, target string) (cookies []cdpCookie, err error) {
	err = withDevTools(ctx, port, target, func(writer io.Writer, reader *bufio.Reader) error {
		if err := writeMaskedText(writer, `{"id":1,"method":"Storage.getCookies"}`); err != nil {
			return err
		}
		cookies, err = readCookiesReply(reader)
		return err
	})
	return cookies, err
}

// Both consumers use one loopback socket, never a target/session routing layer.
func withDevTools(ctx context.Context, port, target string, read func(io.Writer, *bufio.Reader) error) error {
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 || !devToolsTarget(target) {
		return errBrowserDebug
	}
	host := net.JoinHostPort("127.0.0.1", port)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", host)
	if err != nil {
		return errBrowserDebug
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return errBrowserDebug
		}
	}
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", target, host); err != nil {
		return errBrowserDebug
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, nil)
	if err != nil {
		return errBrowserDebug
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSwitchingProtocols {
		return errBrowserDebug
	}
	if err := read(conn, reader); err != nil {
		return errBrowserDebug
	}
	return nil
}

func devToolsTarget(target string) bool {
	u, err := url.ParseRequestURI(target)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || u.EscapedPath() != target {
		return false
	}
	parts := strings.Split(u.Path, "/")
	return len(parts) == 4 && parts[0] == "" && parts[1] == "devtools" && (parts[2] == "browser" || parts[2] == "page") && parts[3] != ""
}

// A client frame must be masked; command URLs can require extended lengths.
func writeMaskedText(writer io.Writer, text string) error {
	payload := []byte(text)
	if len(payload) > devToolsFrameLimit {
		return errBrowserDebug
	}
	frame := []byte{0x81}
	switch {
	case len(payload) < 126:
		frame = append(frame, 0x80|byte(len(payload)))
	case len(payload) <= 65535:
		frame = binary.BigEndian.AppendUint16(append(frame, 0x80|126), uint16(len(payload)))
	default:
		frame = binary.BigEndian.AppendUint64(append(frame, 0x80|127), uint64(len(payload)))
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return errBrowserDebug
	}
	frame = append(frame, mask[:]...)
	for index, value := range payload {
		frame = append(frame, value^mask[index%4])
	}
	if n, err := writer.Write(frame); err != nil {
		return err
	} else if n != len(frame) {
		return io.ErrShortWrite
	}
	return nil
}

// Only one complete text frame is a CDP answer, so a control or fragmented frame ends the read.
func readCookiesReply(reader *bufio.Reader) ([]cdpCookie, error) {
	for {
		payload, err := readTextFrame(reader)
		if err != nil {
			return nil, err
		}
		var reply struct {
			ID     int `json:"id"`
			Result struct {
				Cookies []cdpCookie `json:"cookies"`
			} `json:"result"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &reply); err != nil {
			// The unmarshal error quotes the payload, which holds cookie values.
			return nil, errBrowserDebug
		}
		if reply.Error != nil {
			return nil, errBrowserDebug
		}
		if reply.ID == 1 {
			return reply.Result.Cookies, nil
		}
	}
}

// A cookie answer of 64KiB or more uses the 64-bit length, so all three WebSocket forms are accepted.
func readTextFrame(reader *bufio.Reader) ([]byte, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(reader, head); err != nil {
		return nil, err
	}
	if head[0] != 0x81 || head[1]&0x80 != 0 {
		return nil, errBrowserDebug
	}
	size, err := frameLength(reader, head[1]&0x7f)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// The 64-bit form is refused above the limit before the payload is allocated.
func frameLength(reader io.Reader, field byte) (int, error) {
	switch field {
	case 126:
		extended := make([]byte, 2)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, err
		}
		return int(binary.BigEndian.Uint16(extended)), nil
	case 127:
		extended := make([]byte, 8)
		if _, err := io.ReadFull(reader, extended); err != nil {
			return 0, err
		}
		// The limit is far below MaxInt32, so passing it keeps the int conversion safe.
		size := binary.BigEndian.Uint64(extended)
		if size > devToolsFrameLimit {
			return 0, errBrowserDebug
		}
		return int(size), nil
	default:
		return int(field), nil
	}
}
