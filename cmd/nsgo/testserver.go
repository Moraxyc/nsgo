package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
)

// The variables of a web test and of the command of -server: the origin the test's page has, and the address the command listens on.
const (
	testPageOriginEnv = "NSGO_TEST_PAGE_ORIGIN"
	testServerAddrEnv = "NSGO_TEST_SERVER_ADDR"
)

// testServerStart is how long -server's command has to listen, go run building it first included.
var testServerStart = 2 * time.Minute

// testServer is the command of -server, running while a target's tests do. It starts here as a test in a browser can listen on nothing, and a server started before nsgo cannot know the page's origin.
type testServer struct {
	addr string
	proc *serviceProcess
	stop func()
}

// startTestServer runs the command line run with env and a free address in testServerAddrEnv, and returns once it listens there.
func startTestServer(ctx context.Context, run string, env []string) (*testServer, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().String()
	ln.Close()
	step := begin("starting the test server")
	proc, err := startServiceProcess(run, "", append(env[:len(env):len(env)], testServerAddrEnv+"="+addr), &prefixWriter{prefix: "server | "})
	if err != nil {
		step.fail()
		return nil, fmt.Errorf("-server: %w", err)
	}
	if err := waitTestServer(ctx, addr, proc); err != nil {
		step.fail()
		proc.stop()
		return nil, err
	}
	step.done("started the test server", "")
	stopping := make(chan struct{})
	go func() {
		select {
		case <-stopping:
		case <-proc.done:
			// Its tests fail for want of it: say why.
			warn("the test server exited: %v", exitOf(proc))
		}
	}()
	return &testServer{addr: addr, proc: proc, stop: func() { close(stopping); proc.stop() }}, nil
}

func waitTestServer(ctx context.Context, addr string, proc *serviceProcess) error {
	limit := time.NewTimer(testServerStart)
	defer limit.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if conn, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			return conn.Close()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-proc.done:
			return fmt.Errorf("-server: the command exited before it listened on %s: %w", testServerAddrEnv, exitOf(proc))
		case <-limit.C:
			return fmt.Errorf("-server: nothing listens on %s after %v: the command has to listen on the address in %s", addr, testServerStart, testServerAddrEnv)
		case <-tick.C:
		}
	}
}

// exitOf is why proc, which is done, ended.
func exitOf(proc *serviceProcess) error {
	if proc.err != nil {
		return proc.err
	}
	return errors.New("exit status 0")
}
