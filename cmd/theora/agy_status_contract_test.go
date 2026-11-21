package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

const agyStatusLog = "[INFO] OAuth: authenticated successfully as account@example.com\r\n"
const agyStatusRows = "Gemini Models\tWeekly Limit Remaining\t80%\t2026-11-27T09:00:00+09:00\r\n" +
	"Gemini Models\tFive Hour Limit Remaining\t25%\t2026-11-27T09:00:00+09:00\r\n" +
	"Claude and GPT models\tWeekly Limit Remaining\t0%\t2026-11-27T09:00:00+09:00\r\n" +
	"Claude and GPT models\tFive Hour Limit Remaining\t100%\t2026-11-27T09:00:00+09:00\r\n"

type agyStatusCase struct {
	name, output, log                   string
	code                                int
	want                                error
	labels                              []string
	used                                []float64
	startErr, readErr, waitErr, timeout bool
}

func TestAgyStatus(t *testing.T) {
	cases := []agyStatusCase{
		{name: "four windows", output: agyStatusRows, log: agyStatusLog,
			labels: []string{"1주 · Gemini", "5h · Gemini", "1주 · Claude/GPT", "5h · Claude/GPT"}, used: []float64{20, 75, 100, 0}},
		{name: "unknown names", output: "New Models\tNew Window\t12.5%\t2026-11-27T09:00:00+09:00\n", log: agyStatusLog,
			labels: []string{"New Window · New Models"}, used: []float64{87.5}},
		{name: "case insensitive", output: "CLAUDE AND GPT MODELS\tFIVE HOUR LIMIT REMAINING\t0%\t2026-11-27T09:00:00+09:00\n", log: agyStatusLog,
			labels: []string{"5h · Claude/GPT"}, used: []float64{100}},
		{name: "nonzero", output: agyStatusRows, log: agyStatusLog, code: 1, want: errAgyStatusUnavailable},
		{name: "no email", output: agyStatusRows, want: errAgyStatusUnavailable},
		{name: "empty email", output: agyStatusRows, log: "OAuth: authenticated successfully as \n", want: errAgyStatusUnavailable},
		{name: "timeout", timeout: true, want: errAgyStatusUnavailable},
		{name: "start failure", startErr: true, want: errAgyStatusUnavailable},
		{name: "read failure", readErr: true, log: agyStatusLog, want: errAgyStatusUnavailable},
		{name: "wait failure", output: agyStatusRows, log: agyStatusLog, waitErr: true, want: errAgyStatusUnavailable},
		{name: "invalid grant", log: "Print mode: silent auth failed\ninvalid_grant\n", code: 1, want: errAgyRejected},
		{name: "no credentials", log: "Print mode: silent auth failed: no stored credentials found\n", code: 1, want: errAgyRejected},
		{name: "auth marker alone", log: "Print mode: silent auth failed\n", code: 1, want: errAgyStatusUnavailable},
		{name: "grant alone", log: "invalid_grant\n", code: 1, want: errAgyStatusUnavailable},
	}
	for _, disabled := range []string{"disabled", "disabled\t", "disabled\t2026-11-27T09:00:00+09:00", "DISABLED\t"} {
		output := strings.Replace(agyStatusRows, "100%\t2026-11-27T09:00:00+09:00", disabled, 1)
		cases = append(cases, agyStatusCase{name: "disabled " + disabled, output: output, log: agyStatusLog,
			labels: []string{"1주 · Gemini", "5h · Gemini", "1주 · Claude/GPT"}, used: []float64{20, 75, 100}})
	}
	cases = append(cases, agyStatusCase{name: "all disabled", output: "Gemini Models\tWeekly Limit Remaining\tdisabled\r\nClaude and GPT models\tFive Hour Limit Remaining\tDISABLED\t\r\n", log: agyStatusLog})
	for _, output := range []string{
		"", " \r\n\t\n", "not a table", "Gemini Models\tWeekly Limit Remaining\t20%", agyStatusRows + "bad row\n",
		"\tWeekly Limit Remaining\t20%\t2026-11-27T00:00:00Z",
		"Gemini Models\t\t20%\t2026-11-27T00:00:00Z",
		"Gemini Models\tWeekly Limit Remaining\t20%\tnot a date",
		"\tWeekly Limit Remaining\tdisabled",
		"Gemini Models\t\tdisabled\t",
		"Gemini Models\tWeekly Limit Remaining\tdisabled\t\textra",
		"Gemini Models\tWeekly Limit Remaining\tdisabled\tnot-a-date",
		"Gemini Models\tWeekly Limit Remaining\tdisabled\nClaude and GPT models\tWeekly Limit Remaining\toops%\t2026-11-27T00:00:00Z",
	} {
		cases = append(cases, agyStatusCase{name: "invalid table " + output, output: output, log: agyStatusLog, want: codex.ErrQuotaFormat})
	}
	for _, percent := range []string{"NaN%", "+Inf%", "-1%", "101%", "20", "oops%", "%"} {
		cases = append(cases, agyStatusCase{name: "invalid percentage " + percent,
			output: "Gemini Models\tWeekly Limit Remaining\t" + percent + "\t2026-11-27T00:00:00Z", log: agyStatusLog, want: codex.ErrQuotaFormat})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { checkAgyStatus(t, tc) })
	}
}

func checkAgyStatus(t *testing.T, tc agyStatusCase) {
	t.Helper()
	ctx := context.Background()
	if tc.timeout {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, 0))
		defer cancel()
	}
	var dir string
	var waited bool
	closed := make(chan struct{})
	secretErr := errors.New("credential blob must not appear in errors")
	start := func(ctx context.Context, workdir string, argv []string) (io.ReadCloser, func() (int, error), error) {
		dir = workdir
		want := []string{"agy", "-p", "/usage", "--log-file", filepath.Join(dir, "agy.log")}
		if !reflect.DeepEqual(argv, want) {
			t.Fatalf("argv = %q, want %q", argv, want)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 30*time.Second {
			t.Fatal("missing 30s query deadline")
		}
		if tc.startErr {
			return nil, nil, secretErr
		}
		if err := os.WriteFile(argv[4], []byte(tc.log), 0600); err != nil {
			t.Fatal(err)
		}
		var reader io.Reader = strings.NewReader(tc.output)
		if tc.readErr {
			reader = iotest.ErrReader(secretErr)
		}
		var closePipe func() error
		if tc.timeout {
			r, w := io.Pipe()
			reader, closePipe = r, r.Close
			t.Cleanup(func() { w.Close() })
		}
		return &agyStatusReader{Reader: reader, closePipe: closePipe, closed: closed}, func() (int, error) {
			waited = true
			if tc.waitErr {
				return tc.code, secretErr
			}
			return tc.code, nil
		}, nil
	}
	email, q, err := agyStatus(ctx, start)
	if !errors.Is(err, tc.want) || (tc.want != errAgyRejected && errors.Is(err, errAgyRejected)) {
		t.Fatalf("email=%q quota=%+v error=%v, want %v", email, q, err, tc.want)
	}
	if err != nil && strings.Contains(err.Error(), secretErr.Error()) {
		t.Fatal("execution diagnostic leaked")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("query directory remains: %v", err)
	}
	if !tc.startErr {
		if !waited {
			t.Fatal("query did not collect process")
		}
		select {
		case <-closed:
		default:
			t.Fatal("query did not close output")
		}
	}
	if tc.want != nil {
		if email != "" || len(q.Windows) != 0 {
			t.Fatal("failed query returned partial status")
		}
		return
	}
	checkAgyStatusWindows(t, email, q, tc)
}

func checkAgyStatusWindows(t *testing.T, email string, q codex.Quota, tc agyStatusCase) {
	t.Helper()
	if email != "account@example.com" || len(q.Windows) != len(tc.labels) {
		t.Fatalf("email=%q quota=%+v", email, q)
	}
	reset := time.Date(2026, 11, 27, 9, 0, 0, 0, time.FixedZone("", 9*60*60))
	for i, w := range q.Windows {
		if w.Label != tc.labels[i] || w.UsedPercent != tc.used[i] || !w.ResetsAt.Equal(reset) {
			t.Fatalf("window %d = %+v", i, w)
		}
	}
}

type agyStatusReader struct {
	io.Reader
	closePipe func() error
	closed    chan struct{}
	once      sync.Once
}

func (r *agyStatusReader) Close() error {
	// The deadline callback can close concurrently with the caller.
	r.once.Do(func() {
		if r.closePipe != nil {
			r.closePipe()
		}
		close(r.closed)
	})
	return nil
}
