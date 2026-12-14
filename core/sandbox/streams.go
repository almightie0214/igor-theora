package sandbox

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Give os/exec and CreateProcess the same file handles. Waiting for the
// process must be independent of descendants holding the pipe open.
func startJob(cmd *exec.Cmd, launchingWorker bool) (*runningJob, error) {
	s := &jobStreams{progress: make(chan struct{}, 1), copied: make(chan error, 2)}
	for _, dest := range []*io.Writer{&cmd.Stdout, &cmd.Stderr} {
		if _, file := (*dest).(*os.File); file || *dest == nil {
			continue
		}
		r, w, err := os.Pipe()
		if err != nil {
			s.closeReaders()
			return nil, err
		}
		defer w.Close()
		s.readers = append(s.readers, r)
		s.targets = append(s.targets, *dest)
		*dest = w
	}
	job, err := startPlatformJob(cmd, launchingWorker)
	if err != nil {
		s.closeReaders()
		return nil, err
	}
	if len(s.readers) == 0 {
		return job, nil
	}
	for i, r := range s.readers {
		go s.copy(r, s.targets[i])
	}
	job.streams = s
	wait := job.wait
	job.wait = func() (int, error) {
		exit, err := wait()
		return exit, errors.Join(err, s.drain())
	}
	return job, nil
}

type jobStreams struct {
	readers  []*os.File
	targets  []io.Writer
	progress chan struct{}
	copied   chan error
}

func (s *jobStreams) copy(r *os.File, dest io.Writer) {
	defer r.Close()
	activity := printer(func([]byte) {
		select {
		case s.progress <- struct{}{}:
		default:
		}
	})
	_, err := io.Copy(io.MultiWriter(dest, activity), r)
	s.copied <- err
}

func (s *jobStreams) closeReaders() {
	for _, r := range s.readers {
		r.Close()
	}
}

// Once the shell exits, keep reading both streams for as long as either
// delivers output. The inactivity interval starts again on each write.
func (s *jobStreams) drain() error {
	const quiet = time.Second
	timer := time.NewTimer(quiet)
	defer timer.Stop()
	var result error
	idle := timer.C
	for remaining := len(s.readers); remaining > 0; {
		select {
		case err := <-s.copied:
			remaining--
			if idle != nil || !errors.Is(err, os.ErrClosed) {
				result = errors.Join(result, err)
			}
		case <-s.progress:
			if idle != nil {
				timer.Reset(quiet)
			}
		case <-idle:
			// If both were ready when we woke, honor the latest write.
			select {
			case <-s.progress:
				timer.Reset(quiet)
				continue
			default:
			}
			idle = nil
			s.closeReaders()
			result = errors.Join(result, exec.ErrWaitDelay)
		}
	}
	return result
}
