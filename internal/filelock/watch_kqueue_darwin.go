//go:build darwin

package filelock

import "syscall"

const kqueueOpenFlags = syscall.O_EVTONLY | syscall.O_CLOEXEC
