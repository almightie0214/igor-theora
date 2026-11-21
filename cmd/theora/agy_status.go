package main

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
)

var errAgyRejected = errors.New("agy 저장 자격이 거절되었습니다")
var errAgyStatusUnavailable = errors.New("agy 사용량을 조회할 수 없습니다")

// The reader must unblock on Close; wait collects the process and releases its tree.
type agyStatusStart func(context.Context, string, []string) (io.ReadCloser, func() (int, error), error)

func startAgyStatus(ctx context.Context, dir string, argv []string) (io.ReadCloser, func() (int, error), error) {
	process, stdin, stdout, err := gate.StartPipe(ctx, dir, argv, gate.Environment(nil), io.Discard)
	if err != nil {
		return nil, nil, err
	}
	if err := stdin.Close(); err != nil {
		return nil, nil, errors.Join(err, process.Stop(), stdout.Close())
	}
	return stdout, func() (int, error) {
		<-process.Done()
		return process.ExitCode(), process.Stop()
	}, nil
}

func agyStatus(ctx context.Context, start agyStatusStart) (string, codex.Quota, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "theora-agy-status-")
	if err != nil {
		return "", codex.Quota{}, errAgyStatusUnavailable
	}
	defer os.RemoveAll(dir)
	logPath := filepath.Join(dir, "agy.log")
	stdout, wait, err := start(ctx, dir, []string{"agy", "-p", "/usage", "--log-file", logPath})
	if err != nil {
		return "", codex.Quota{}, errors.Join(errAgyStatusUnavailable, ctx.Err())
	}
	// A descendant may retain stdout after the launcher exits. Bound draining too.
	stopClose := context.AfterFunc(ctx, func() { stdout.Close() })
	defer stopClose()
	data, readErr := io.ReadAll(stdout)
	closeErr := stdout.Close()
	if readErr != nil || closeErr != nil {
		cancel()
	}
	code, waitErr := wait()
	if ctx.Err() != nil {
		return "", codex.Quota{}, errors.Join(errAgyStatusUnavailable, ctx.Err())
	}
	log, logErr := fileio.ReadFile(logPath)
	email, identityErr := agyStatusIdentity(string(log))
	if errors.Is(identityErr, errAgyRejected) {
		return "", codex.Quota{}, errAgyRejected
	}
	if errors.Join(readErr, closeErr, waitErr, logErr, identityErr) != nil || code != 0 {
		return "", codex.Quota{}, errAgyStatusUnavailable
	}
	q, err := agyUsage(string(data))
	if err != nil {
		return "", codex.Quota{}, err
	}
	return email, q, nil
}

func agyStatusIdentity(text string) (string, error) {
	if strings.Contains(text, "Print mode: silent auth failed") && (strings.Contains(text, "invalid_grant") || strings.Contains(text, "no stored credentials found")) {
		return "", errAgyRejected
	}
	email := ""
	for _, line := range strings.Split(text, "\n") {
		if _, value, ok := strings.Cut(line, "authenticated successfully as "); ok {
			email = strings.TrimSpace(value)
		}
	}
	if email == "" {
		return "", errAgyStatusUnavailable
	}
	return email, nil
}

func agyUsage(text string) (codex.Quota, error) {
	q := codex.Quota{}
	rows := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		window, err := agyUsageRow(strings.Split(line, "\t"))
		if err != nil {
			return codex.Quota{}, err
		}
		rows++
		if window != nil {
			q.Windows = append(q.Windows, *window)
		}
	}
	if rows == 0 {
		return codex.Quota{}, codex.ErrQuotaFormat
	}
	return q, nil
}

func agyUsageRow(fields []string) (*codex.QuotaWindow, error) {
	if len(fields) < 3 || len(fields) > 4 || fields[0] == "" || fields[1] == "" {
		return nil, codex.ErrQuotaFormat
	}
	if strings.EqualFold(fields[2], "disabled") {
		if len(fields) == 4 && fields[3] != "" {
			if _, err := time.Parse(time.RFC3339, fields[3]); err != nil {
				return nil, codex.ErrQuotaFormat
			}
		}
		return nil, nil
	}
	return agyUsageWindow(fields)
}

func agyUsageWindow(fields []string) (*codex.QuotaWindow, error) {
	if len(fields) != 4 || !strings.HasSuffix(fields[2], "%") {
		return nil, codex.ErrQuotaFormat
	}
	remaining, err := strconv.ParseFloat(strings.TrimSuffix(fields[2], "%"), 64)
	if err != nil || math.IsNaN(remaining) || math.IsInf(remaining, 0) || remaining < 0 || remaining > 100 {
		return nil, codex.ErrQuotaFormat
	}
	reset, err := time.Parse(time.RFC3339, fields[3])
	if err != nil {
		return nil, codex.ErrQuotaFormat
	}
	return &codex.QuotaWindow{Label: agyUsageLabel(fields[1], fields[0]), UsedPercent: 100 - remaining, ResetsAt: reset}, nil
}

func agyUsageLabel(window, group string) string {
	switch strings.ToLower(window) {
	case "weekly limit remaining":
		window = "1주"
	case "five hour limit remaining":
		window = "5h"
	}
	switch strings.ToLower(group) {
	case "gemini models":
		group = "Gemini"
	case "claude and gpt models":
		group = "Claude/GPT"
	}
	return window + " · " + group
}
