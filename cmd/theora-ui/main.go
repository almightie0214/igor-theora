// theora-ui serves the operating UI and owner APIs without dispatching work.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/almightie0214/igor-theora/internal/bridge"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Theora UI startup or shutdown failed:", err)
		os.Exit(1)
	}
}

func run(args []string, output io.Writer) error {
	flags := flag.NewFlagSet("theora-ui", flag.ContinueOnError)
	data := flags.String("data-dir", "", "exclusive Bridge data directory")
	config := flags.String("api-config", "", "trusted LocalAPIConfig JSON")
	capacity := flags.Int("capacity", 0, "existing Flow runtime NodeRun capacity")
	bypass := flags.Bool("local-no-auth", false, "temporary loopback-only authentication bypass")
	port := flags.Int("port", 0, "IPv4 loopback port; zero chooses a free port")
	session := flags.Uint64("session-channel", 0, "inherited private output pipe")
	shutdown := flags.Uint64("shutdown-channel", 0, "inherited lifetime input pipe")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *bypass {
		if flags.NArg() != 0 || *session != 0 || *shutdown != 0 || *capacity < 1 {
			return errors.New("local-no-auth requires capacity and no private channels")
		}
		return runLocalBypass(*data, *config, *capacity, *port, output)
	}
	if *port != 0 {
		return errors.New("fixed port requires explicit local-no-auth mode")
	}
	if flags.NArg() != 0 || *session == *shutdown || *capacity < 1 {
		return errors.New("distinct private session and lifetime channels required")
	}
	return runPrivateUI(*data, *config, *capacity, *session, *shutdown, output)
}

func runPrivateUI(data, path string, capacity int, session, shutdown uint64, output io.Writer) error {
	channel, err := privatePipe(session)
	if err != nil {
		return err
	}
	defer channel.Close()
	lifetime, err := privatePipe(shutdown)
	if err != nil {
		return err
	}
	defer lifetime.Close()
	api, err := readAPIConfig(path)
	if err != nil {
		return err
	}
	identity := make([]byte, 16)
	if _, err = rand.Read(identity); err != nil {
		return err
	}
	runtime, err := bridge.ResolveConfig(data, hex.EncodeToString(identity))
	if err != nil {
		return err
	}
	runtime.ExecutionCapacity = capacity
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() { _, _ = io.Copy(io.Discard, lifetime); cancel() }()
	return serve(ctx, runtime, api, channel, output)
}

func runLocalBypass(data, path string, capacity, port int, output io.Writer) error {
	api, err := readAPIConfig(path)
	if err != nil {
		return err
	}
	api.LocalAuthBypass, api.ListenPort = true, port
	identity := make([]byte, 16)
	if _, err = rand.Read(identity); err != nil {
		return err
	}
	runtime, err := bridge.ResolveConfig(data, hex.EncodeToString(identity))
	if err != nil {
		return err
	}
	runtime.ExecutionCapacity = capacity
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	fmt.Fprintln(output, "Temporary local authentication bypass enabled (loopback only).")
	return serve(ctx, runtime, api, io.Discard, output)
}

func serve(ctx context.Context, runtime bridge.Config, api bridge.LocalAPIConfig, channel, output io.Writer) error {
	server, bearer, err := bridge.StartLocalAPI(ctx, runtime, api)
	if err != nil {
		return fmt.Errorf("open local API: %w", err)
	}
	defer server.Close()
	if err = json.NewEncoder(channel).Encode(struct{ Origin, Project, Bearer string }{server.Origin, string(api.Project), bearer}); err != nil {
		return errors.New("private session delivery failed")
	}
	bearer = ""
	if _, err = fmt.Fprintln(output, server.Origin); err != nil {
		return err
	}
	<-ctx.Done()
	return server.Close()
}

func privatePipe(handle uint64) (*os.File, error) {
	fd := uintptr(handle)
	if handle == 0 || uint64(fd) != handle || fd == os.Stdin.Fd() || fd == os.Stdout.Fd() || fd == os.Stderr.Fd() {
		return nil, errors.New("inherited private pipe required; standard streams denied")
	}
	f := os.NewFile(fd, "theora-private-channel")
	if f == nil {
		return nil, errors.New("invalid private pipe")
	}
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		_ = f.Close()
		return nil, errors.New("files and consoles cannot deliver session credentials")
	}
	return f, nil
}

func readAPIConfig(path string) (bridge.LocalAPIConfig, error) {
	var config bridge.LocalAPIConfig
	f, err := os.Open(path)
	if err != nil {
		return config, errors.New("API configuration unavailable")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 65536 {
		return config, errors.New("API configuration exceeds 64 KiB")
	}
	decoder := json.NewDecoder(io.LimitReader(f, 65536))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&config) != nil || decoder.Decode(new(any)) != io.EOF {
		return config, errors.New("invalid API configuration")
	}
	return config, nil
}
