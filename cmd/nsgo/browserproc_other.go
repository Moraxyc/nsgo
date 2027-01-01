//go:build !darwin && !linux && !windows

package main

import (
	"context"
	"io"
	"os"
	"os/exec"
)

func startBrowserProcess(path string, args []string, log *os.File, pipes browserPipes) (browserProcess, error) {
	cmd := exec.Command(path, args...)
	cmd.Stderr = log
	cmd.ExtraFiles = []*os.File{pipes.in, pipes.out}
	err := cmd.Start()
	if pipes.in != nil {
		pipes.in.Close()
	}
	if pipes.out != nil {
		pipes.out.Close()
	}
	if err != nil {
		return browserProcess{}, err
	}
	kill := func() { _ = cmd.Process.Kill() }
	return browserProcess{wait: cmd.Wait, terminate: kill, kill: kill}, nil
}

func startWatchedServiceProcess(run, dir string, env []string, stdout, stderr io.Writer) (watchedProcess, error) {
	cmd := serviceCommand(run)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return watchedProcess{}, err
	}
	return watchedProcess{
		wait:      cmd.Wait,
		terminate: func() { _ = cmd.Process.Signal(os.Interrupt) },
		kill:      func() { _ = cmd.Process.Kill() },
	}, nil
}

func startTestProcess(ctx context.Context, cmd *exec.Cmd, stderr io.Writer) (watchedProcess, io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return watchedProcess{}, nil, err
	}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return watchedProcess{}, nil, err
	}
	if err := cmd.Start(); err != nil {
		return watchedProcess{}, nil, err
	}
	kill := func() { _ = cmd.Process.Kill() }
	stopCancel := context.AfterFunc(ctx, kill)
	return watchedProcess{
		wait: func() error {
			defer stopCancel()
			return cmd.Wait()
		},
		terminate: kill,
		kill:      kill,
	}, stdout, nil
}
