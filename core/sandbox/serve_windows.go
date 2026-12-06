package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/sys/windows"
)

type server struct {
	env     map[string]string
	state   string
	spawned map[uint64]*spawned
	jobs    sync.Map // request ID to *process
	wg      sync.WaitGroup
	out     *json.Encoder
	mu      sync.Mutex
}

func Serve(pipe string) error {
	input, err := os.Open(pipe)
	if err != nil {
		return err
	}
	defer input.Close()
	in := json.NewDecoder(input)
	s := server{out: json.NewEncoder(os.Stdout), spawned: make(map[uint64]*spawned)}
	if err := s.out.Encode("ready"); err != nil {
		return err
	}
	var init request
	if err := in.Decode(&init); err != nil {
		return err
	}
	env, err := initialize(init)
	if send := s.respond(response{ID: init.ID}, err); err != nil || send != nil {
		return send
	}
	s.env = env
	s.state = init.Folders.State
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		for _, p := range s.spawned {
			p.close()
		}
		s.wg.Wait()
	}()
	for {
		var req request
		if err := in.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if err := s.dispatch(ctx, req); err != nil {
			return err
		}
	}
}

func (s *server) respond(res response, err error) error {
	if err != nil {
		if res.Exit == 0 {
			res.Exit = -1
		}
		res.Error = err.Error()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.Encode(res)
}

func initialize(req request) (map[string]string, error) {
	if req.Op == "init-host" {
		return map[string]string{"NODEFAULTCURRENTDIRECTORYINEXEPATH": "1"}, os.Chdir(req.Dir)
	}
	if req.Op != "init" {
		return nil, errors.New("worker requires init")
	}
	if err := checkUnreadable(req.Secrets, true); err != nil {
		return nil, err
	}
	if err := checkUnreadable(req.Private, false); err != nil {
		return nil, err
	}
	if err := os.Chdir(req.Dir); err != nil {
		return nil, err
	}
	return req.Folders.prepare(req.Dir)
}

func checkUnreadable(paths []string, optional bool) error {
	for _, path := range paths {
		p, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		// Request only read-data (list-directory for a directory).
		// A denial of some unrelated generic-read right isn't enough.
		f, err := windows.CreateFile(p, windows.FILE_READ_DATA,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err == nil {
			windows.CloseHandle(f)
			return fmt.Errorf("sandbox can read protected path %s", path)
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !(optional && errors.Is(err, os.ErrNotExist)) {
			return fmt.Errorf("cannot verify protected path %s: %w", path, err)
		}
	}
	return nil
}

func (s *server) dispatch(ctx context.Context, req request) error {
	res := response{ID: req.ID}
	switch req.Op {
	case "spawn", "process-read", "process-stderr", "process-stop", "process-write", "process-close":
		return s.processRequest(req)
	case "format-output":
		output := shellOutput{state: s.state, stem: fmt.Sprintf("%d-mcp", req.ID)}
		output.Write(req.Data)
		res.Data, _ = output.drain().excerpt("")
		return s.respond(res, nil)
	case "run", "background":
		p, err := startShell(ctx, req, s.env, s.state)
		if err != nil {
			return s.respond(res, err)
		}
		s.jobs.Store(req.ID, p)
		s.wg.Go(func() {
			p.wait()
			if req.Op == "run" {
				s.jobs.Delete(req.ID)
				res, err := p.output()
				res.ID = req.ID
				s.respond(res, err)
			}
		})
		if req.Op == "run" {
			return nil
		}
		return s.respond(res, nil)
	case "cancel", "output", "stop", "status":
		v, found := s.jobs.Load(req.Target)
		if !found {
			return s.respond(res, fmt.Errorf("unknown shell id %d", req.Target))
		}
		p := v.(*process)
		if req.Op != "cancel" && !p.background {
			return s.respond(res, fmt.Errorf("shell id %d is not a background command", req.Target))
		}
		if req.Op == "status" {
			status, err := p.status()
			if status.Done && status.Exit != 0 {
				status.Stdout = p.stdout.prefix()
				status.Stderr = p.stderr.prefix()
			}
			status.ID = req.ID
			return s.respond(status, err)
		}
		if req.Op != "output" {
			p.cancel()
			<-p.done
			return s.respond(res, p.err)
		}
		out, err := p.output()
		if out.Done {
			s.jobs.Delete(req.Target)
		}
		out.ID = req.ID
		return s.respond(out, err)
	default:
		err := fileRequest(req, &res)
		return s.respond(res, err)
	}
}

func readFile(path string, limit int64) ([]byte, error) {
	if limit == 0 {
		return os.ReadFile(path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds %d byte limit", limit)
	}
	return data, err
}

func fileRequest(req request, res *response) error {
	switch req.Op {
	case "read":
		var err error
		res.Data, err = readFile(req.Path, req.Limit)
		return err
	case "write":
		return fileio.WriteFile(req.Path, req.Data, 0666)
	case "edit":
		data, err := os.ReadFile(req.Path)
		if err != nil {
			return err
		}
		old := []byte(req.Old)
		i := bytes.Index(data, old)
		if len(old) == 0 || i < 0 || bytes.Contains(data[i+1:], old) {
			return fmt.Errorf("edit %q: expected exactly one occurrence", req.Path)
		}
		return fileio.WriteFile(req.Path, bytes.Replace(data, old, []byte(req.New), 1), 0666)
	default:
		return fmt.Errorf("unknown operation %q", req.Op)
	}
}
