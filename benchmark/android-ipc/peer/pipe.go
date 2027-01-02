//go:build android && !inprocess

package main

import (
	"bufio"
	"encoding/binary"
	"io"
	"os"
)

// main serves over standard input and output in the runtime's frames: a kind, a big-endian length and the payload, written at once from a buffer kept between messages.
func main() {
	in := bufio.NewReader(os.Stdin)
	var buf []byte
	serve(func() (byte, []byte, error) {
		var head [5]byte
		if _, err := io.ReadFull(in, head[:]); err != nil {
			return 0, nil, err
		}
		payload := make([]byte, binary.BigEndian.Uint32(head[1:]))
		_, err := io.ReadFull(in, payload)
		return head[0], payload, err
	}, func(kind byte, payload []byte) error {
		buf = binary.BigEndian.AppendUint32(append(buf[:0], kind), uint32(len(payload)))
		buf = append(buf, payload...)
		_, err := os.Stdout.Write(buf)
		return err
	})
}
