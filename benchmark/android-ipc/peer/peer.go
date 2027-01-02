//go:build android

// Package main is the Go side of the transport benchmark, built twice: as the executable the Java side starts and talks to over pipes, as NSGo's Android runtime does, and, with -tags inprocess -buildmode=c-shared, as a library in the Java side's own process. Both serve the same commands.
package main

import (
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// What a message asks or answers, as Main.java names them.
const (
	echo = iota + 1
	rpc
	rpcAsk
	rpcResult
	stream
	streamFrame
	streamEnd
	stats
)

// serve answers commands until receive fails.
func serve(receive func() (kind byte, payload []byte, err error), send func(kind byte, payload []byte) error) error {
	for {
		kind, payload, err := receive()
		if err != nil {
			return err
		}
		switch kind {
		case echo:
			err = send(echo, payload)
		case rpc:
			// Go asks Java and waits, as it does to measure text: the answer is as long as the question.
			n, ask := binary.BigEndian.Uint32(payload), make([]byte, binary.BigEndian.Uint32(payload[4:]))
			times := make([]byte, 0, 8*n)
			for range n {
				start := time.Now()
				if err = send(rpcAsk, ask); err != nil {
					return err
				}
				if _, _, err = receive(); err != nil {
					return err
				}
				times = binary.BigEndian.AppendUint64(times, uint64(time.Since(start)))
			}
			err = send(rpcResult, times)
		case stream:
			n, hz := binary.BigEndian.Uint32(payload), binary.BigEndian.Uint32(payload[4:])
			frame := make([]byte, binary.BigEndian.Uint32(payload[8:]))
			next := time.Now()
			for range n {
				if hz > 0 {
					next = next.Add(time.Second / time.Duration(hz))
					time.Sleep(time.Until(next))
				}
				if err = send(streamFrame, frame); err != nil {
					return err
				}
			}
			err = send(streamEnd, nil)
		case stats:
			var use syscall.Rusage
			syscall.Getrusage(syscall.RUSAGE_SELF, &use)
			pss, rss := memory()
			b := binary.BigEndian.AppendUint64(nil, uint64(use.Utime.Nano()+use.Stime.Nano()))
			err = send(stats, binary.BigEndian.AppendUint64(binary.BigEndian.AppendUint64(b, pss), rss))
		}
		if err != nil {
			return err
		}
	}
}

// memory returns the process's proportional and resident set sizes in KiB.
func memory() (pss, rss uint64) {
	data, _ := os.ReadFile("/proc/self/smaps_rollup")
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) == 3 {
			n, _ := strconv.ParseUint(f[1], 10, 64)
			switch f[0] {
			case "Pss:":
				pss = n
			case "Rss:":
				rss = n
			}
		}
	}
	return pss, rss
}
