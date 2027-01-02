package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/net/http/httpguts"

	projectcfg "github.com/nsgo-dev/nsgo/project"
)

// nsgo serve serves a finished web build, the directory nsgo build -target web writes, as a host would: the module and its chunks negotiated as the dev server negotiates them (webFiles), the cache headers the web docs recommend (siteHandler), and the headers the embedder chooses with -header on every response, on -addr alone, never moving to another port, so an E2E suite or a preview environment runs the release page under production's policy.

// headerFlags are -header's values, each "Name: value", which serve sends with every response.
type headerFlags http.Header

func (h headerFlags) String() string {
	var lines []string
	for name, values := range h {
		for _, value := range values {
			lines = append(lines, name+": "+value)
		}
	}
	return strings.Join(lines, ", ")
}

// Set adds one "Name: value", refusing what is not an HTTP header and the headers serve decides for each response itself.
func (h headerFlags) Set(line string) error {
	name, value, ok := strings.Cut(line, ":")
	if !ok {
		return fmt.Errorf("%q is not Name: value", line)
	}
	value = strings.TrimSpace(value)
	switch {
	case !httpguts.ValidHeaderFieldName(name):
		return fmt.Errorf("%q is not an HTTP header's name", name)
	case projectcfg.ServerHeader(name):
		return fmt.Errorf("%s is the server's own", http.CanonicalHeaderKey(name))
	case !httpguts.ValidHeaderFieldValue(value):
		return fmt.Errorf("%s's value %q is not an HTTP header's value", name, value)
	}
	http.Header(h).Add(name, value)
	return nil
}

func runServeCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "serve on this `host:port` alone, exiting when it is taken; port 0 takes any free one")
	headers := headerFlags{}
	fs.Var(headers, "header", "send this `Name: value` header with every response; repeat it for more")
	open := fs.Bool("open", false, "open the page in the browser")
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("serve: name the directory nsgo build -target web wrote")
	}
	dir, err := webBuildDir(fs.Arg(0))
	if err != nil {
		return err
	}
	ln, err := listenServe(*addr)
	if err != nil {
		return err
	}
	return serveWeb(ctx, ln, siteHandler(dir, http.Header(headers)), *open)
}

// webBuildDir checks that dir holds a web build, whose nsgo.json every web build writes, and returns it absolute.
func webBuildDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(abs, "nsgo.json")); err == nil {
		return abs, nil
	}
	if _, err := os.Stat(filepath.Join(abs, manifestFileName)); err == nil {
		return "", fmt.Errorf("serve: %s is an app's directory: serve the directory nsgo build -target web wrote, under build.output", dir)
	}
	return "", fmt.Errorf("serve: %s holds no web build (nsgo.json): build one with nsgo build -target web", dir)
}

// listenServe listens on addr, a host:port, and no other port, naming the port's holder when it is taken.
func listenServe(addr string) (*net.TCPListener, error) {
	tcp, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("serve: -addr %s: %w", addr, err)
	}
	ln, err := listenPort(tcp)
	if err != nil {
		return nil, fmt.Errorf("serve: cannot listen on %s%s and does not move to another port: %w", addr, heldBy(tcp.Port), err)
	}
	return ln, nil
}

// siteHandler serves the web build in dir with the cache headers a CDN should send, the files named by their content for good and the page, its descriptor and manifest checked each time, then headers, which serve's -header gives.
func siteHandler(dir string, headers http.Header) http.Handler {
	files := webFiles(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hashed.MatchString(r.URL.Path) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		for name, values := range headers {
			w.Header()[name] = append([]string(nil), values...)
		}
		files.ServeHTTP(w, r)
	})
}

// serveWeb serves h on ln until ctx ends, printing the page's address and, when open is set, opening it in the browser.
func serveWeb(ctx context.Context, ln net.Listener, h http.Handler, open bool) error {
	srv := &http.Server{Handler: h}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	url := "http://" + ln.Addr().String() + "/"
	if ip := ln.Addr().(*net.TCPAddr).IP; ip.IsUnspecified() {
		url = fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port)
	}
	note("%s (interrupt to stop)", link(url))
	if open {
		name, args := openCommand(url)
		exec.Command(name, args...).Start()
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
