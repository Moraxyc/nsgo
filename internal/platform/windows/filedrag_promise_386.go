//go:build windows && 386

package windows

import (
	"sync"
	"syscall"
)

var (
	promisedFileStreamOnce sync.Once
	promisedFileStreamVtbl [14]uintptr
)

// getPromisedFileStreamVtbl returns IStream's vtable for 32-bit Windows, where
// LARGE_INTEGER and ULARGE_INTEGER arguments each take two 32-bit stack words.
func getPromisedFileStreamVtbl() *[14]uintptr {
	promisedFileStreamOnce.Do(func() {
		promisedFileStreamVtbl = [14]uintptr{
			syscall.NewCallback(promisedFileStreamQueryInterface),
			syscall.NewCallback(promisedFileStreamAddRef),
			syscall.NewCallback(promisedFileStreamRelease),
			syscall.NewCallback(promisedFileStreamRead),
			syscall.NewCallback(promisedFileStreamWrite),
			syscall.NewCallback(func(s *promisedFileStream, moveLow, moveHigh, origin uintptr, newPos *uint64) uintptr {
				move := int64(uint64(uint32(moveLow)) | uint64(uint32(moveHigh))<<32)
				return promisedFileStreamSeekImpl(s, move, uint32(origin), newPos)
			}),
			syscall.NewCallback(func(_ *promisedFileStream, _, _ uintptr) uintptr {
				return stgEAccessDenied
			}),
			syscall.NewCallback(func(s *promisedFileStream, dst *comObject, cbLow, cbHigh uintptr, pcbRead, pcbWritten *uint64) uintptr {
				cb := uint64(uint32(cbLow)) | uint64(uint32(cbHigh))<<32
				return promisedFileStreamCopyToImpl(s, dst, cb, pcbRead, pcbWritten)
			}),
			syscall.NewCallback(promisedFileStreamCommit),
			syscall.NewCallback(promisedFileStreamRevert),
			syscall.NewCallback(func(_ *promisedFileStream, _, _, _, _, _ uintptr) uintptr {
				return stgEInvalidFunction
			}),
			syscall.NewCallback(func(_ *promisedFileStream, _, _, _, _, _ uintptr) uintptr {
				return stgEInvalidFunction
			}),
			syscall.NewCallback(promisedFileStreamStat),
			syscall.NewCallback(promisedFileStreamClone),
		}
	})
	return &promisedFileStreamVtbl
}
