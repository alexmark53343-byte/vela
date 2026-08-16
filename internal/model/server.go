package model

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Server supervises one llama-server process.
//
// The runtime is a child process rather than a library because it must be
// killable: a wedged inference must never take the assistant with it, and
// unloading on idle has to actually give the memory back.
type Server struct {
	exePath   string
	modelPath string
	opts      ServerOptions

	mu      sync.Mutex
	cmd     *exec.Cmd
	port    int
	ready   bool
	lastErr error
	// tail keeps the last lines the runtime printed, which is the only useful
	// evidence when it refuses to start.
	tail []string

	OnLog func(line string)
}

// ServerOptions are the knobs the selection layer decides on the user's behalf.
type ServerOptions struct {
	Context int
	Threads int
	// GPUAuto lets llama.cpp decide how much of the model goes on the card.
	//
	// It knows the real tensor sizes, the real KV-cache footprint and the real
	// free video memory; we know none of those from the outside. Passing an
	// explicit --n-gpu-layers disables that fitting entirely, which is how a
	// carefully computed layer count still ended in ErrorOutOfDeviceMemory.
	GPUAuto bool
	// GPULayers applies only when GPUAuto is false; zero keeps everything on
	// the processor.
	GPULayers int
	// StartTimeout bounds how long a model may take to load before we give up
	// and fall back to a smaller one.
	StartTimeout time.Duration
}

const maxTailLines = 40

// NewServer prepares a supervisor. Nothing is launched until Start.
func NewServer(exePath, modelPath string, opts ServerOptions) *Server {
	if opts.StartTimeout == 0 {
		// Large models genuinely take a while to memory-map from a cold cache.
		opts.StartTimeout = 3 * time.Minute
	}
	if opts.Context <= 0 {
		opts.Context = 8192
	}
	if opts.Threads <= 0 {
		opts.Threads = 4
	}
	return &Server{exePath: exePath, modelPath: modelPath, opts: opts}
}

// freePort asks the OS for an unused loopback port.
//
// A fixed port would collide with another copy of llama.cpp the user is already
// running, and the failure would look like Vela being broken.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// Start launches the runtime and waits until it answers.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.cmd != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	port, err := freePort()
	if err != nil {
		return fmt.Errorf("reserve a port: %w", err)
	}

	args := []string{
		"--model", s.modelPath,
		"--host", "127.0.0.1",
		"--port", fmt.Sprint(port),
		"--ctx-size", fmt.Sprint(s.opts.Context),
		"--threads", fmt.Sprint(s.opts.Threads),
		// The panel is the only client and it asks one question at a time.
		"--parallel", "1",
		// Vela sends its own system prompt and expects raw completions back.
		"--no-webui",
	}
	if !s.opts.GPUAuto {
		// Only pin the count when we deliberately want no offload at all.
		args = append(args, "--n-gpu-layers", fmt.Sprint(s.opts.GPULayers))
	}

	cmd := exec.Command(s.exePath, args...)
	hideWindow(cmd)

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("capture runtime output: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("capture runtime output: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the inference runtime: %w", err)
	}

	s.mu.Lock()
	s.cmd, s.port, s.ready, s.lastErr, s.tail = cmd, port, false, nil, nil
	s.mu.Unlock()

	go s.drain(stderr)
	go s.drain(stdout)
	go s.reap(cmd)

	if err := s.waitHealthy(ctx); err != nil {
		s.Stop()
		return err
	}
	s.mu.Lock()
	s.ready = true
	s.mu.Unlock()
	return nil
}

// drain keeps the last lines of runtime output for diagnostics.
func (s *Server) drain(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		s.mu.Lock()
		s.tail = append(s.tail, line)
		if len(s.tail) > maxTailLines {
			s.tail = s.tail[len(s.tail)-maxTailLines:]
		}
		s.mu.Unlock()
		if s.OnLog != nil {
			s.OnLog(line)
		}
	}
}

// reap notices the runtime dying on its own.
func (s *Server) reap(cmd *exec.Cmd) {
	err := cmd.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != cmd {
		return // superseded by a restart
	}
	s.ready = false
	s.cmd = nil
	if err != nil {
		s.lastErr = fmt.Errorf("the inference runtime exited: %w", err)
	}
}

// waitHealthy polls until the runtime serves requests or the deadline passes.
func (s *Server) waitHealthy(ctx context.Context) error {
	deadline := time.Now().Add(s.opts.StartTimeout)
	client := &http.Client{Timeout: 3 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d/health", s.Port())

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.mu.Lock()
		died := s.cmd == nil
		lastErr := s.lastErr
		s.mu.Unlock()
		if died {
			if lastErr == nil {
				lastErr = errors.New("the inference runtime stopped during start-up")
			}
			return fmt.Errorf("%w\n%s", lastErr, s.Tail())
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the AI model did not finish loading within %s", s.opts.StartTimeout)
		}

		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Port is the loopback port the runtime is listening on.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// BaseURL is the runtime's HTTP root.
func (s *Server) BaseURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d", s.Port())
}

// Ready reports whether the runtime is loaded and answering.
func (s *Server) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready && s.cmd != nil
}

// Tail returns the last output the runtime produced, for Diagnostics.
func (s *Server) Tail() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.tail, "\n")
}

// Stop ends the runtime and releases its memory.
func (s *Server) Stop() {
	s.mu.Lock()
	cmd := s.cmd
	s.cmd = nil
	s.ready = false
	s.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return
	}
	// llama-server has no graceful shutdown endpoint; killing it is the
	// supported way to unload, and there is no state to lose.
	_ = cmd.Process.Kill()
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}
