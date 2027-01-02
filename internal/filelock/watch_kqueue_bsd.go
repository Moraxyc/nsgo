//go:build freebsd || netbsd || openbsd || dragonfly

package filelock

import "syscall"

const kqueueOpenFlags = syscall.O_RDONLY | syscall.O_CLOEXEC
