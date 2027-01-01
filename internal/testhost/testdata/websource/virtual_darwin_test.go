package websource_test

import "syscall"

// inVirtualMac reports whether macOS runs in a virtual machine, as CI's runners do.
func inVirtualMac() bool {
	present, err := syscall.SysctlUint32("kern.hv_vmm_present")
	return err == nil && present == 1
}
