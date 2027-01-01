package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	neturl "net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// devServices are nsgo.yaml's dev.services that one nsgo dev run keeps running on this machine beside the app: each restarts when its watched files change, and stop ends them all, the last started first.
type devServices struct {
	list   []*devService
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// devService is one service and the process that runs it now, nil after it exited.
type devService struct {
	cfg devServiceConfig
	dir string
	out *prefixWriter
	// watched is the fingerprint of the watched files the running process started from, taken before it starts so a change while it starts restarts it too.
	watched string

	mu   sync.Mutex
	proc *serviceProcess
}

// serviceProcess is one start of a service: its shell's watched process group, ended together.
type serviceProcess struct {
	proc watchedProcess
	done chan struct{}
	err  error // the shell's exit, once done is closed
}

// devServiceReadyPoll is how often a service's ready address is tried while it starts, and devServiceReadyRunPoll how often its ready command runs, which costs more, as docker compose exec does.
const (
	devServiceReadyPoll    = 250 * time.Millisecond
	devServiceReadyRunPoll = time.Second
)

// startDevServices starts p's dev.services in order, each once the one before it is ready, and returns them running; on a failure it stops those it started. With none it returns nil.
func startDevServices(ctx context.Context, p *project) (*devServices, error) {
	if len(p.Dev.Services) == 0 {
		return nil, nil
	}
	watchCtx, cancel := context.WithCancel(ctx)
	ds := &devServices{cancel: cancel}
	for _, cfg := range p.Dev.Services {
		s := &devService{cfg: cfg, dir: p.Dir, out: &prefixWriter{prefix: cfg.Name + " | "}, watched: scanServiceWatch(cfg.Watch)}
		ds.list = append(ds.list, s)
		step := begin("starting %s", cfg.Name)
		if err := s.start(ctx); err != nil {
			step.fail()
			ds.stop()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("dev.services: %s: %w; -services=false runs the app without dev.services", cfg.Name, err)
		}
		step.done("started "+cfg.Name, "")
	}
	for _, s := range ds.list {
		ds.wg.Go(func() { s.watch(watchCtx) })
	}
	return ds, nil
}

// reloadDevServices restarts the services when nsgo.yaml's dev.services changed from cur's to next's, and returns those running then: next's, none when they fail to start, which it reports, or ds unchanged.
func reloadDevServices(ctx context.Context, ds *devServices, cur, next *project) *devServices {
	if slices.EqualFunc(cur.Dev.Services, next.Dev.Services, func(a, b devServiceConfig) bool {
		return a.Name == b.Name && a.Run == b.Run && a.Ready == b.Ready && slices.Equal(a.Watch, b.Watch)
	}) {
		return ds
	}
	ds.stop()
	started, err := startDevServices(ctx, next)
	if err != nil {
		if ctx.Err() == nil {
			fail("%v", err)
		}
		return nil
	}
	return started
}

// stop ends every service, the last started first, and waits for their process groups to exit. It does nothing for nil.
func (ds *devServices) stop() {
	if ds == nil {
		return
	}
	ds.cancel()
	ds.wg.Wait()
	for _, s := range slices.Backward(ds.list) {
		s.mu.Lock()
		proc := s.proc
		s.proc = nil
		s.mu.Unlock()
		if proc != nil {
			proc.stop()
		}
	}
}

// start runs the service and waits until its ready probe answers, or for no probe returns once it runs. A service that exits first fails with its exit.
func (s *devService) start(ctx context.Context) error {
	proc, err := startServiceProcess(s.cfg.Run, s.dir, nil, s.out)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.proc = proc
	s.mu.Unlock()
	if s.cfg.Ready == "" {
		return nil
	}
	poll := devServiceReadyPoll
	if projectcfg.DevReadyCommand(s.cfg.Ready) {
		poll = devServiceReadyRunPoll
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		if devServiceReady(ctx, s.cfg.Ready, s.dir) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-proc.done:
			s.mu.Lock()
			if s.proc == proc {
				s.proc = nil
			}
			s.mu.Unlock()
			if proc.err != nil {
				return fmt.Errorf("exited before %s answered: %w", s.cfg.Ready, proc.err)
			}
			return fmt.Errorf("exited before %s answered", s.cfg.Ready)
		case <-tick.C:
		}
	}
}

// watch reports the service exiting on its own and restarts it when its watched files change, until ctx ends.
func (s *devService) watch(ctx context.Context) {
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	last := s.watched
	for {
		s.mu.Lock()
		proc := s.proc
		s.mu.Unlock()
		var exited chan struct{}
		if proc != nil {
			exited = proc.done
		}
		select {
		case <-ctx.Done():
			return
		case <-exited:
			s.mu.Lock()
			if s.proc == proc {
				s.proc = nil
			}
			s.mu.Unlock()
			if proc.err != nil {
				warn("%s exited: %v", s.cfg.Name, proc.err)
			} else {
				warn("%s exited", s.cfg.Name)
			}
			if len(s.cfg.Watch) > 0 {
				detail("%s starts again when its watched files change", s.cfg.Name)
			}
		case <-tick.C:
			if len(s.cfg.Watch) == 0 {
				continue
			}
			now := scanServiceWatch(s.cfg.Watch)
			if now == last {
				continue
			}
			last = settledServiceWatch(s.cfg.Watch, now)
			s.restart(ctx)
		}
	}
}

// restart stops the service's process, if it runs, and starts it again.
func (s *devService) restart(ctx context.Context) {
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.mu.Unlock()
	if proc != nil {
		proc.stop()
	}
	step := begin("restarting %s", s.cfg.Name)
	if err := s.start(ctx); err != nil {
		step.fail()
		if ctx.Err() == nil {
			fail("%s: %v", s.cfg.Name, err)
		}
		return
	}
	step.done("restarted "+s.cfg.Name, "")
}

// startServiceProcess runs the command line run in dir, with env added to the tool's environment, through the system's shell, in a watched process group of its own, its output going to out.
func startServiceProcess(run, dir string, env []string, out *prefixWriter) (*serviceProcess, error) {
	w, err := startWatchedServiceProcess(run, dir, env, out, out)
	if err != nil {
		return nil, err
	}
	proc := &serviceProcess{proc: w, done: make(chan struct{})}
	go func() {
		proc.err = w.wait()
		out.flush()
		close(proc.done)
	}()
	return proc, nil
}

// stop ends the process group and waits for it.
func (p *serviceProcess) stop() { stopWatchedService(p.proc, p.done) }

// stopWatchedService interrupts the service's process group and waits up to 15 seconds for all of it to exit, as docker compose stops its containers, then kills what remains.
func stopWatchedService(proc watchedProcess, done <-chan struct{}) {
	select {
	case <-done:
		return
	default:
	}
	proc.terminate()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		proc.kill()
		<-done
	}
}

// devServiceReady reports whether ready answers: a TCP connection to a host:port, an http or https URL answering below 400, or a command line run in dir exiting 0.
func devServiceReady(ctx context.Context, ready, dir string) bool {
	if projectcfg.DevReadyCommand(ready) {
		return devServiceReadyRun(ctx, ready, dir)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if !strings.Contains(ready, "://") {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", ready)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ready, nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 400
}

// devServiceReadyRun runs the ready command line run in dir, in a watched process group of its own as a service is, and reports whether it exits 0 within 10 seconds; its output is dropped, as it fails until the service is up.
func devServiceReadyRun(ctx context.Context, run, dir string) bool {
	proc, err := startWatchedServiceProcess(run, dir, nil, nil, nil)
	if err != nil {
		return false
	}
	done := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = proc.wait()
		close(done)
	}()
	select {
	case <-done:
		return waitErr == nil
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
	}
	stopWatchedService(proc, done)
	return false
}

// scanServiceWatch fingerprints the Go and YAML files in paths and every directory under them but hidden ones.
func scanServiceWatch(paths []string) string {
	var dirs []string
	for _, root := range paths {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() {
				if path == root {
					dirs = append(dirs, path)
				}
				return nil
			}
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			dirs = append(dirs, path)
			return nil
		})
	}
	return scan(dirs)
}

// settledServiceWatch waits until the watched files stop changing and returns their fingerprint then.
func settledServiceWatch(paths []string, last string) string {
	for range 20 {
		time.Sleep(100 * time.Millisecond)
		now := scanServiceWatch(paths)
		if now == last {
			break
		}
		last = now
	}
	return last
}

// prefixWriter writes each whole line it is given to the app's console after prefix.
type prefixWriter struct {
	prefix string
	mu     sync.Mutex
	buf    []byte
}

func (w *prefixWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		appConsole.Write([]byte(w.prefix + string(w.buf[:i+1])))
		w.buf = w.buf[i+1:]
	}
}

// flush writes what is left of a line the process ended without a newline.
func (w *prefixWriter) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		appConsole.Write([]byte(w.prefix + string(w.buf) + "\n"))
		w.buf = nil
	}
}

// devEnvQuery is env, NAME=value entries, as the URL query internal/dev's devEnv takes, built into the apps nsgo dev starts without an environment. With host, the URLs among the values that name this machine's loopback name host instead, the address a phone reaches this machine at.
func devEnvQuery(env []string, host string) string {
	values := neturl.Values{}
	for _, e := range env {
		name, value, _ := strings.Cut(e, "=")
		if u, err := neturl.Parse(value); host != "" && err == nil && u.Host != "" && isLoopbackHost(u.Hostname()) {
			if port := u.Port(); port != "" {
				u.Host = net.JoinHostPort(host, port)
			} else {
				u.Host = host
			}
			value = u.String()
		}
		values.Set(name, value)
	}
	return values.Encode()
}

// devEnvLoopbackPorts are the ports of the URLs among env's values that name this machine's loopback, which an Android device reaches through adb reverse.
func devEnvLoopbackPorts(env []string) []int {
	var ports []int
	for _, e := range env {
		_, value, _ := strings.Cut(e, "=")
		u, err := neturl.Parse(value)
		if err != nil || u.Host == "" || !isLoopbackHost(u.Hostname()) {
			continue
		}
		port, err := strconv.Atoi(u.Port())
		if err != nil {
			switch u.Scheme {
			case "http":
				port = 80
			case "https":
				port = 443
			default:
				continue
			}
		}
		if !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	return ports
}

// devServiceEnv is dev.env as NAME=value entries, sorted by name.
func devServiceEnv(env map[string]string) []string {
	var out []string
	for name, value := range env {
		out = append(out, name+"="+value)
	}
	slices.Sort(out)
	return out
}
