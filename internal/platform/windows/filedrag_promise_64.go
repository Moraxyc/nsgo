//go:build windows && (amd64 || arm64)

package windows

import (
	"sync"
	"syscall"
)

var (
	promisedFileStreamOnce sync.Once
	promisedFileStreamVtbl [14]uintptr
)

// getPromisedFileStreamVtbl returns IStream's vtable for 64-bit Windows, where
// LARGE_INTEGER and ULARGE_INTEGER arguments each take one register/word.
func getPromisedFileStreamVtbl() *[14]uintptr {
	promisedFileStreamOnce.Do(func() {
		promisedFileStreamVtbl = [14]uintptr{
			syscall.NewCallback(promisedFileStreamQueryInterface),
			syscall.NewCallback(promisedFileStreamAddRef),
			syscall.NewCallback(promisedFileStreamRelease),
			syscall.NewCallback(promisedFileStreamRead),
			syscall.NewCallback(promisedFileStreamWrite),
			syscall.NewCallback(func(s *promisedFileStream, move uintptr, origin uintptr, newPos *uint64) uintptr {
				return promisedFileStreamSeekImpl(s, int64(move), uint32(origin), newPos)
			}),
			syscall.NewCallback(func(_ *promisedFileStream, _ uintptr) uintptr {
				return stgEAccessDenied
			}),
			syscall.NewCallback(func(s *promisedFileStream, dst *comObject, cb uintptr, pcbRead, pcbWritten *uint64) uintptr {
				return promisedFileStreamCopyToImpl(s, dst, uint64(cb), pcbRead, pcbWritten)
			}),
			syscall.NewCallback(promisedFileStreamCommit),
			syscall.NewCallback(promisedFileStreamRevert),
			syscall.NewCallback(func(_ *promisedFileStream, _, _, _ uintptr) uintptr {
				return stgEInvalidFunction
			}),
			syscall.NewCallback(func(_ *promisedFileStream, _, _, _ uintptr) uintptr {
				return stgEInvalidFunction
			}),
			syscall.NewCallback(promisedFileStreamStat),
			syscall.NewCallback(promisedFileStreamClone),
		}
	})
	return &promisedFileStreamVtbl
}
