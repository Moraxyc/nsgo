package main

import (
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// endLeftovers makes cmd, not started yet, lead a session of its own, and returns what ends the processes cmd leaves in it, to call once cmd ended. Cancelling cmd's context ends them too.
//
// A process group is not enough: Foundation, which Apple's tools start their helpers with, gives each child a group of its own, but leaves it in the session.
func endLeftovers(cmd *exec.Cmd) func() {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	end := func() {
		if cmd.Process != nil {
			endSession(cmd.Process.Pid, processIDs)
		}
	}
	cmd.Cancel = func() error {
		err := cmd.Process.Kill()
		end()
		return err
	}
	return end
}

// endSession kills the processes of a session, which list finds among all.
//
// A process may be starting another one while it is killed, which the list read before does not hold yet. One that already ends has no session to ask for and starts no more, so nothing is left once two lists in a row hold none of the session.
func endSession(id int, list func() []int) {
	for none, deadline := 0, time.Now().Add(10*time.Second); none < 2 && time.Now().Before(deadline); {
		none++
		for _, pid := range list() {
			if session, err := unix.Getsid(pid); err == nil && session == id {
				none = 0
				syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		time.Sleep(time.Millisecond)
	}
}

// processIDs lists every process, none when the system does not tell.
func processIDs() []int {
	processes, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	ids := make([]int, len(processes))
	for i, p := range processes {
		ids[i] = int(p.Proc.P_pid)
	}
	return ids
}
