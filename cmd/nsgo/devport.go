package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// listenPort listens on addr and no other port. On macOS and the BSDs a listener on every interface binds beside one on a single address, since Go sets SO_REUSEADDR, and on Windows it does without, and a URL with that address would then reach the other server; so on every interface it first checks each address of the machine is free. It checks before it listens, as on Linux its own listener would hold them. Port 0 takes any free port.
func listenPort(addr *net.TCPAddr) (*net.TCPListener, error) {
	if addr.Port != 0 && (addr.IP == nil || addr.IP.IsUnspecified()) {
		if err := addressInUse(addr.Port); err != nil {
			return nil, err
		}
	}
	return net.ListenTCP("tcp", addr)
}

// heldBy is ", held by name (pid N)," naming the process listening on port, for the error of a server that cannot take it, or "" when the platform cannot tell.
func heldBy(port int) string {
	if holder := portHolder(port); holder != "" {
		return ", held by " + holder + ","
	}
	return ""
}

// addressInUse returns the error of listening on port at 127.0.0.1, ::1 or another address of this machine when another socket holds it there, or nil; an address that fails for another reason, as ::1 does on a machine without IPv6, does not count.
func addressInUse(port int) error {
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		// A link-local IPv6 address needs its interface's name, and no URL of nsgo dev's has one.
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			ips = append(ips, n.IP)
		}
	}
	for _, ip := range ips {
		ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: ip, Port: port})
		if err == nil {
			ln.Close()
		} else if errors.Is(err, syscall.EADDRINUSE) {
			return err
		}
	}
	return nil
}

// portHolder names the process listening on TCP port on this machine, as "name (pid N)", for the error of a server that cannot take it, or "" when the platform cannot tell: lsof on macOS and Linux, which on Linux may miss another user's processes, and netstat with tasklist on Windows.
func portHolder(port int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if runtime.GOOS == "windows" {
		out, err := exec.CommandContext(ctx, "netstat", "-ano").Output()
		if err != nil {
			return ""
		}
		pid := netstatListener(out, port)
		if pid == "" {
			return ""
		}
		out, _ = exec.CommandContext(ctx, "tasklist", "/FI", "PID eq "+pid, "/FO", "CSV", "/NH").Output()
		return tasklistHolder(out, pid)
	}
	// lsof exits 1 when nothing listens, and prints what it found even when it cannot read every process.
	out, _ := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fpc").Output()
	return lsofHolder(out)
}

// lsofHolder reads lsof -Fpc's output: the first process's p (its ID) and c (its command) fields.
func lsofHolder(out []byte) string {
	var pid, name string
	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			if pid != "" {
				return holderName(name, pid)
			}
			pid = line[1:]
		case 'c':
			name = line[1:]
		}
	}
	return holderName(name, pid)
}

// netstatListener finds in netstat -ano's output the ID of the process listening on TCP port: a TCP line whose local address ends in the port and whose foreign address is unset, as netstat writes a listener's whatever its language calls the state.
func netstatListener(out []byte, port int) string {
	suffix := ":" + strconv.Itoa(port)
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) != 5 || f[0] != "TCP" || !strings.HasSuffix(f[1], suffix) || (f[2] != "0.0.0.0:0" && f[2] != "[::]:0") {
			continue
		}
		if _, err := strconv.Atoi(f[4]); err == nil {
			return f[4]
		}
	}
	return ""
}

// tasklistHolder reads tasklist /FO CSV /NH's line for pid, whose first field is the image name.
func tasklistHolder(out []byte, pid string) string {
	records, _ := csv.NewReader(bytes.NewReader(out)).ReadAll()
	for _, r := range records {
		if len(r) > 1 && r[1] == pid {
			return holderName(r[0], pid)
		}
	}
	return holderName("", pid)
}

// holderName writes a process as "name (pid N)", or "pid N" without its name, "" without either.
func holderName(name, pid string) string {
	switch {
	case pid == "":
		return ""
	case name == "":
		return "pid " + pid
	}
	return name + " (pid " + pid + ")"
}
