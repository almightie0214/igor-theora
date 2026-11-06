package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

type pushTestTransport func(*http.Request) (*http.Response, error)

func (f pushTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPushWire(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	endpoint := "https://fcm.googleapis.com:443/send/secret-endpoint"
	origin := "https://machine.tail.ts.net"
	t.Run("signature and empty body", func(t *testing.T) {
		transport := pushTestTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "POST" || r.URL.String() != endpoint || r.ContentLength != 0 || r.Header.Get("TTL") != "86400" {
				t.Fatalf("request: %s %s %d %s", r.Method, r.URL, r.ContentLength, r.Header.Get("TTL"))
			}
			if r.Body != nil {
				b, e := io.ReadAll(r.Body)
				if e != nil || len(b) != 0 {
					t.Fatalf("body %q %v", b, e)
				}
			}
			checkPushAuth(t, r.Header.Get("Authorization"), key, origin, now)
			return &http.Response{StatusCode: 201, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
		})
		result, err := sendPush(context.Background(), transport, key, endpoint, origin, now, nil)
		if result != pushAccepted || err != nil {
			t.Fatalf("%v %v", result, err)
		}
	})
	t.Run("RFC 8291 appendix A", checkPushCryptVector)
	checkPushPayload(t, key, endpoint, origin, now)
	checkPushOutcomes(t, key, endpoint, origin, now)
	checkPushLifetime(t, key, endpoint, origin, now)
}

func checkPushLifetime(t *testing.T, key *ecdsa.PrivateKey, endpoint, origin string, now time.Time) {
	t.Run("dial cancellation joins", func(t *testing.T) {
		parent := contractContext(t)
		ctx, cancel := context.WithCancel(parent)
		entered, canceled, release, done := make(chan bool, 1), make(chan struct{}), make(chan struct{}), make(chan error, 1)
		joined := make(chan struct{})
		defer awaitSignal(t, joined)
		releaseDial := sync.OnceFunc(func() { close(release) })
		defer releaseDial()
		defer cancel()
		dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
			deadline, ok := ctx.Deadline()
			entered <- ok && time.Until(deadline) <= 10*time.Second
			<-ctx.Done()
			close(canceled)
			<-release
			return nil, ctx.Err()
		}
		go func() {
			defer close(joined)
			_, err := sendPushWithDial(ctx, nil, key, endpoint, origin, now, nil, dial)
			done <- err
		}()
		select {
		case limited := <-entered:
			if !limited {
				t.Fatal("dial has no 10-second deadline")
			}
		case <-ctx.Done():
			t.Fatal("dial did not start")
		}
		cancel()
		select {
		case <-canceled:
		case <-parent.Done():
			t.Fatal("dial did not observe cancellation")
		}
		select {
		case <-done:
			t.Fatal("returned before dial finished")
		default:
		}
		releaseDial()
		if err := awaitSignal(t, done); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	})
	t.Run("TLS cancellation closes connection", func(t *testing.T) {
		parent := contractContext(t)
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		client, peer := net.Pipe()
		defer peer.Close()
		if deadline, ok := contractDeadline(t); ok {
			if err := peer.SetDeadline(deadline); err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan error, 1)
		dial := func(context.Context, string, string) (net.Conn, error) { return client, nil }
		go func() { _, err := sendPushWithDial(ctx, nil, key, endpoint, origin, now, nil, dial); done <- err }()
		buf := make([]byte, 4096)
		if n, err := peer.Read(buf); n == 0 || err != nil {
			t.Fatalf("TLS did not start: %d %v", n, err)
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: %v", err)
			}
		case <-parent.Done():
			t.Fatal("TLS did not finish")
		}
		if _, err := peer.Read(buf); !errors.Is(err, io.EOF) {
			t.Fatalf("connection left open: %v", err)
		}
	})
}

func checkPushAuth(t *testing.T, authorization string, key *ecdsa.PrivateKey, origin string, now time.Time) {
	auth := strings.TrimPrefix(authorization, "vapid t=")
	parts := strings.Split(auth, ", k=")
	if len(parts) != 2 {
		t.Fatal("invalid authorization")
	}
	pubBytes, e := base64.RawURLEncoding.DecodeString(parts[1])
	if e != nil {
		t.Fatal(e)
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), pubBytes)
	if x == nil || x.Cmp(key.X) != 0 || y.Cmp(key.Y) != 0 {
		t.Fatal("public key mismatch")
	}
	jwt := strings.Split(parts[0], ".")
	if len(jwt) != 3 {
		t.Fatal("invalid token")
	}
	decode := base64.RawURLEncoding.DecodeString
	header, e := decode(jwt[0])
	if e != nil {
		t.Fatal(e)
	}
	var h map[string]any
	if json.Unmarshal(header, &h) != nil || h["alg"] != "ES256" {
		t.Fatal("invalid algorithm")
	}
	checkPushClaims(t, jwt[1], origin, now)
	sig, e := decode(jwt[2])
	if e != nil || len(sig) != 64 {
		t.Fatal("invalid signature")
	}
	digest := sha256.Sum256([]byte(jwt[0] + "." + jwt[1]))
	if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("signature mismatch")
	}
}

func checkPushClaims(t *testing.T, part, origin string, now time.Time) {
	payload, e := base64.RawURLEncoding.DecodeString(part)
	if e != nil {
		t.Fatal(e)
	}
	var claims struct {
		Aud string `json:"aud"`
		Sub string `json:"sub"`
		Exp int64  `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Aud != "https://fcm.googleapis.com" || claims.Sub != origin || claims.Exp <= now.Unix() || claims.Exp > now.Add(24*time.Hour).Unix() {
		t.Fatalf("claims: %+v", claims)
	}
}

func checkPushOutcomes(t *testing.T, key *ecdsa.PrivateKey, endpoint, origin string, now time.Time) {
	t.Run("destinations", func(t *testing.T) {
		for _, bad := range []string{"http://fcm.googleapis.com/x", "https://user@fcm.googleapis.com/x", "https://fcm.googleapis.com/x#", "https://fcm.googleapis.com:444/x", "https://fcm.googleapis.com.evil.test/x", "https://127.0.0.1/x", "https://evil.test/x"} {
			called := false
			tr := pushTestTransport(func(*http.Request) (*http.Response, error) { called = true; return nil, errors.New("unexpected") })
			_, err := sendPush(context.Background(), tr, key, bad, origin, now, nil)
			if err == nil || called || strings.Contains(err.Error(), bad) {
				t.Fatalf("destination accepted or exposed: %q %v", bad, err)
			}
		}
		for _, good := range []string{"https://updates.push.services.mozilla.com/x", "https://a.push.apple.com/x", "https://fcm.googleapis.com:443/x"} {
			if _, e := pushEndpoint(good); e != nil {
				t.Fatal(e)
			}
		}
		if _, err := sendPush(context.Background(), nil, key, endpoint, "http://localhost", now, nil); err == nil {
			t.Fatal("invalid origin accepted")
		}
	})
	t.Run("service outcomes", func(t *testing.T) {
		for _, tc := range []struct {
			status  int
			want    pushResult
			failure bool
		}{{200, pushAccepted, false}, {299, pushAccepted, false}, {404, pushExpired, false}, {410, pushExpired, false}, {503, pushFailed, true}, {302, pushFailed, true}} {
			calls := 0
			tr := pushTestTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": []string{"https://evil.test/secret-endpoint"}}, Body: io.NopCloser(strings.NewReader("secret-endpoint"))}, nil
			})
			got, e := sendPush(context.Background(), tr, key, endpoint, origin, now, nil)
			if got != tc.want || (e != nil) != tc.failure || calls != 1 || e != nil && strings.Contains(e.Error(), "secret-endpoint") {
				t.Fatalf("status %d: %v %v calls %d", tc.status, got, e, calls)
			}
		}
		tr := pushTestTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret-endpoint and secret-key") })
		_, e := sendPush(context.Background(), tr, key, endpoint, origin, now, nil)
		if e == nil || strings.Contains(e.Error(), "secret") {
			t.Fatalf("transport error: %v", e)
		}
		ctx, cancel := context.WithCancel(context.Background())
		tr = pushTestTransport(func(r *http.Request) (*http.Response, error) {
			cancel()
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		_, e = sendPush(ctx, tr, key, endpoint, origin, now, nil)
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("cancel: %v", e)
		}
	})
	t.Run("dial addresses", func(t *testing.T) {
		for _, tc := range []struct {
			ips     []netip.Addr
			allowed bool
		}{{[]netip.Addr{netip.MustParseAddr("8.8.8.8")}, true}, {[]netip.Addr{netip.MustParseAddr("127.0.0.1")}, false}, {[]netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("10.0.0.1")}, false}, {[]netip.Addr{netip.MustParseAddr("100.64.0.1")}, false}, {[]netip.Addr{netip.MustParseAddr("::1")}, false}} {
			called := false
			lookup := func(context.Context, string, string) ([]netip.Addr, error) { return tc.ips, nil }
			dial := func(_ context.Context, _ string, addr string) (net.Conn, error) {
				called = true
				if addr != "8.8.8.8:443" {
					t.Fatalf("dialed %s", addr)
				}
				return nil, nil
			}
			_, e := pushDialWith(context.Background(), "tcp", "fcm.googleapis.com:443", lookup, dial)
			if called != tc.allowed || (e == nil) != tc.allowed {
				t.Fatalf("addresses %v: %v %v", tc.ips, called, e)
			}
		}
	})
}
