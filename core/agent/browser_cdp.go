package agent

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const browserMessageLimit = 8 << 20

type browserEvent struct {
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params"`
	SessionID string          `json:"sessionId"`
}

type browserReply struct {
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	browserEvent
}

type browserCDP struct {
	conn                net.Conn
	reader              *bufio.Reader
	write               chan struct{}
	mu                  sync.Mutex
	next                uint64
	pending             map[uint64]chan browserReply
	events              []browserEvent
	observe             func(browserEvent)
	eventBytes, dropped int
	ready               chan struct{}
	err                 error
	done                chan struct{}
}

func dialBrowserCDP(ctx context.Context, port, target string) (*browserCDP, error) {
	n, err := strconv.Atoi(port)
	u, parseErr := url.ParseRequestURI(target)
	if err != nil || n < 1 || n > 65535 || parseErr != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasPrefix(target, "/devtools/browser/") || u.EscapedPath() != target {
		return nil, errors.New("invalid browser DevTools address")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, err
	}
	reader := bufio.NewReader(conn)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	err = browserHandshake(conn, reader, port, target)
	stop()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	c := &browserCDP{conn: conn, reader: reader, write: make(chan struct{}, 1), pending: make(map[uint64]chan browserReply), ready: make(chan struct{}, 1), done: make(chan struct{})}
	go c.readLoop()
	return c, nil
}

func browserHandshake(conn io.Writer, reader *bufio.Reader, port, target string) error {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	key := base64.StdEncoding.EncodeToString(nonce[:])
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: 127.0.0.1:%s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n\r\n", target, port, key); err != nil {
		return err
	}
	response, err := http.ReadResponse(reader, nil)
	if err != nil {
		return err
	}
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if response.StatusCode != 101 || !strings.EqualFold(response.Header.Get("Upgrade"), "websocket") || !browserHeaderToken(response.Header.Get("Connection"), "upgrade") || response.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return errors.New("invalid browser WebSocket handshake")
	}
	return nil
}

func browserHeaderToken(value, token string) bool {
	for _, part := range strings.Split(value, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func (c *browserCDP) call(ctx context.Context, session, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.next++
	id := c.next
	reply := make(chan browserReply, 1)
	c.pending[id] = reply
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, id); c.mu.Unlock() }()
	data, err := json.Marshal(struct {
		ID      uint64 `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
		Session string `json:"sessionId,omitempty"`
	}{id, method, params, session})
	if err != nil {
		return err
	}
	if err := c.writeFrame(ctx, 1, data); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		return err
	case r := <-reply:
		if r.Error != nil {
			return fmt.Errorf("CDP %s (%d): %s", method, r.Error.Code, r.Error.Message)
		}
		if result != nil {
			return json.Unmarshal(r.Result, result)
		}
		return nil
	}
}

// The write slot is context-aware; a canceled blocked write cannot strand the next call.
func (c *browserCDP) writeFrame(ctx context.Context, opcode byte, data []byte) error {
	select {
	case c.write <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return net.ErrClosed
	}
	defer func() { <-c.write }()
	if err := ctx.Err(); err != nil {
		return err
	}
	finished := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = c.conn.SetWriteDeadline(time.Unix(1, 0)); close(finished) })
	err := writeBrowserFrame(c.conn, opcode, data)
	if !stop() {
		<-finished
	}
	_ = c.conn.SetWriteDeadline(time.Time{})
	if err != nil {
		c.fail(err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func writeBrowserFrame(w io.Writer, opcode byte, data []byte) error {
	if len(data) > browserMessageLimit {
		return errors.New("browser WebSocket message exceeds 8 MiB")
	}
	frame := []byte{0x80 | opcode}
	switch {
	case len(data) < 126:
		frame = append(frame, 0x80|byte(len(data)))
	case len(data) <= 65535:
		frame = binary.BigEndian.AppendUint16(append(frame, 0xfe), uint16(len(data)))
	default:
		frame = binary.BigEndian.AppendUint64(append(frame, 0xff), uint64(len(data)))
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	frame = append(frame, mask[:]...)
	for i, b := range data {
		frame = append(frame, b^mask[i%4])
	}
	n, err := w.Write(frame)
	if err == nil && n != len(frame) {
		err = io.ErrShortWrite
	}
	return err
}

func readBrowserFrame(r io.Reader, remaining int) (byte, bool, []byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, false, nil, err
	}
	if h[0]&0x70 != 0 || h[1]&0x80 != 0 {
		return 0, false, nil, errors.New("invalid browser WebSocket frame")
	}
	size, err := browserFrameSize(r, h[1]&127)
	if err != nil {
		return 0, false, nil, err
	}
	op, final := h[0]&15, h[0]&128 != 0
	if size > uint64(browserMessageLimit) || (op < 8 && size > uint64(remaining)) {
		return 0, false, nil, errors.New("browser WebSocket message exceeds 8 MiB")
	}
	if op >= 8 && (!final || size > 125) {
		return 0, false, nil, errors.New("invalid browser WebSocket control frame")
	}
	data := make([]byte, int(size))
	_, err = io.ReadFull(r, data)
	return op, final, data, err
}

func browserFrameSize(r io.Reader, field byte) (uint64, error) {
	var extended [8]byte
	switch field {
	case 126:
		_, err := io.ReadFull(r, extended[:2])
		return uint64(binary.BigEndian.Uint16(extended[:2])), err
	case 127:
		_, err := io.ReadFull(r, extended[:])
		return binary.BigEndian.Uint64(extended[:]), err
	default:
		return uint64(field), nil
	}
}

func (c *browserCDP) readLoop() {
	defer close(c.done)
	var message []byte
	fragmented := false
	for {
		op, final, data, err := readBrowserFrame(c.reader, browserMessageLimit-len(message))
		if err != nil {
			c.fail(err)
			return
		}
		switch op {
		case 8:
			c.fail(io.EOF)
			return
		case 9:
			if err := c.writeFrame(context.Background(), 10, data); err != nil {
				c.fail(err)
				return
			}
			continue
		case 10:
			continue
		case 1:
			if fragmented {
				c.fail(errors.New("unexpected browser text frame"))
				return
			}
		case 0:
			if !fragmented {
				c.fail(errors.New("unexpected browser continuation"))
				return
			}
		default:
			c.fail(errors.New("unsupported browser WebSocket opcode"))
			return
		}
		message = append(message, data...)
		fragmented = !final
		if !final {
			continue
		}
		if err := c.deliver(message); err != nil {
			c.fail(err)
			return
		}
		message = nil
	}
}

func (c *browserCDP) deliver(data []byte) error {
	var r browserReply
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.ID != 0 {
		if ch := c.pending[r.ID]; ch != nil {
			select {
			case ch <- r:
			default:
			}
		}
		return nil
	}
	if r.Method == "" {
		return errors.New("invalid CDP event")
	}
	if c.observe != nil {
		c.observe(r.browserEvent)
		return nil
	}
	size := len(r.Method) + len(r.Params) + len(r.SessionID)
	c.events = append(c.events, r.browserEvent)
	c.eventBytes += size
	for c.eventBytes > 64<<10 {
		e := c.events[0]
		n := len(e.Method) + len(e.Params) + len(e.SessionID)
		c.eventBytes -= n
		c.dropped += n
		c.events = c.events[1:]
	}
	select {
	case c.ready <- struct{}{}:
	default:
	}
	return nil
}

func (c *browserCDP) takeEvents() ([]browserEvent, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	events, dropped := c.events, c.dropped
	c.events, c.eventBytes, c.dropped = nil, 0, 0
	return events, dropped
}

func (c *browserCDP) fail(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.mu.Unlock()
	_ = c.conn.Close()
}

func (c *browserCDP) close() {
	c.fail(net.ErrClosed)
	<-c.done
}
