//go:build android && inprocess

package main

import "C"

import (
	"unsafe"

	"github.com/ebitengine/purego"
)

// The prototype's transport: Java's threads call in to hand over a message or wait for one, and each message is copied once between a Java array and Go memory. Go channels stand where the pipes are.

type message struct {
	kind    byte
	payload []byte
}

var toGo, toJava = make(chan message, 64), make(chan message, 64)

func main() {}

//export Java_dev_nsgo_bench_ipc_InProcess_start
func Java_dev_nsgo_bench_ipc_InProcess_start(env, class uintptr) {
	go serve(func() (byte, []byte, error) {
		m := <-toGo
		return m.kind, m.payload, nil
	}, func(kind byte, payload []byte) error {
		// The app's writer reuses its buffer, so the message takes a copy, its kind first.
		toJava <- message{payload: append(append(make([]byte, 0, len(payload)+1), kind), payload...)}
		return nil
	})
}

//export Java_dev_nsgo_bench_ipc_InProcess_send
func Java_dev_nsgo_bench_ipc_InProcess_send(env, class uintptr, kind int32, array uintptr) {
	n, _, _ := purego.SyscallN(jni(env, getArrayLength), env, array)
	payload := make([]byte, int32(n))
	if len(payload) > 0 {
		purego.SyscallN(jni(env, getByteArrayRegion), env, array, 0, n, uintptr(unsafe.Pointer(&payload[0])))
	}
	toGo <- message{byte(kind), payload}
}

//export Java_dev_nsgo_bench_ipc_InProcess_receive
func Java_dev_nsgo_bench_ipc_InProcess_receive(env, class uintptr) uintptr {
	m := <-toJava
	n := uintptr(len(m.payload))
	array, _, _ := purego.SyscallN(jni(env, newByteArray), env, n)
	purego.SyscallN(jni(env, setByteArrayRegion), env, array, 0, n, uintptr(unsafe.Pointer(&m.payload[0])))
	return array
}

// Indices into the JNINativeInterface table.
const (
	getArrayLength     = 171
	newByteArray       = 176
	getByteArrayRegion = 200
	setByteArrayRegion = 208
)

func jni(env uintptr, index int) uintptr {
	table := *(*unsafe.Pointer)(ptr(env))
	return *(*uintptr)(unsafe.Add(table, uintptr(index)*unsafe.Sizeof(uintptr(0))))
}

// ptr is the C pointer p, which is not Go's to move.
func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }
