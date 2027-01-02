//go:build !darwin

package main

import "os/exec"

// endLeftovers does nothing, as Apple's tools run on macOS alone.
func endLeftovers(*exec.Cmd) func() { return func() {} }
