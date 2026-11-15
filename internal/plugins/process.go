package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"netcatty/internal/domain"
)

type processRuntime struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	done    chan struct{}
	mu      sync.Mutex
	writeMu sync.Mutex
	nextID  int64
	pending map[int64]chan response
	once    sync.Once
}

type request struct {
	Type   string         `json:"type"`
	ID     int64          `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

type response struct {
	Type   string          `json:"type"`
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func newProcess(p domain.Plugin, dir string, log func(string)) (*processRuntime, error) {
	command := p.Command
	if !filepath.IsAbs(command) && !strings.ContainsRune(command, filepath.Separator) {
		command = filepath.Join(dir, command)
	}
	cmd := exec.Command(command, p.Args...)
	cmd.Dir = dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		stdin.Close()
		stdout.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		stderr.Close()
		return nil, err
	}
	r := &processRuntime{cmd: cmd, stdin: stdin, done: make(chan struct{}), pending: map[int64]chan response{}}
	go r.read(stdout, log)
	go func() {
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 4096), maxMessageBytes)
		for scanner.Scan() {
			log(scanner.Text())
		}
	}()
	go func() {
		_ = cmd.Wait()
		close(r.done)
	}()
	return r, nil
}

func (r *processRuntime) close() {
	r.once.Do(func() {
		_ = r.stdin.Close()
		_ = r.cmd.Process.Kill()
	})
}

func (r *processRuntime) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	r.mu.Lock()
	r.nextID++
	id := r.nextID
	ch := make(chan response, 1)
	r.pending[id] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.pending, id)
		r.mu.Unlock()
	}()
	data, err := json.Marshal(request{Type: "request", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	if len(data) > maxMessageBytes {
		return nil, fmt.Errorf("plugin request exceeds 1 MiB")
	}
	written := make(chan error, 1)
	go func() {
		r.writeMu.Lock()
		defer r.writeMu.Unlock()
		_, err := r.stdin.Write(append(data, '\n'))
		written <- err
	}()
	select {
	case err := <-written:
		if err != nil {
			return nil, &runtimeError{err}
		}
	case <-ctx.Done():
		return nil, &runtimeError{ctx.Err()}
	case <-r.done:
		return nil, &runtimeError{errors.New("plugin exited")}
	}
	select {
	case reply := <-ch:
		if reply.Error != "" {
			return nil, errors.New(reply.Error)
		}
		return reply.Result, nil
	case <-ctx.Done():
		return nil, &runtimeError{ctx.Err()}
	case <-r.done:
		return nil, &runtimeError{errors.New("plugin exited")}
	}
}

func (r *processRuntime) read(reader io.Reader, log func(string)) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), maxMessageBytes)
	for scanner.Scan() {
		var reply response
		if err := json.Unmarshal(scanner.Bytes(), &reply); err != nil {
			log("invalid plugin response")
			continue
		}
		r.mu.Lock()
		ch := r.pending[reply.ID]
		if ch != nil {
			select {
			case ch <- reply:
			default:
			}
		}
		r.mu.Unlock()
	}
	if err := scanner.Err(); err != nil {
		log("plugin output: " + err.Error())
		r.close()
	}
}
