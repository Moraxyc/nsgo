//go:build android && cgo

package android

import (
	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/logging"
)

// startBinderThreads starts the process's binder thread pool, which Android
// starts in every process the zygote forks for an app. The app's Go code runs
// in an executable of its own, so without the pool nothing in it reads the
// calls services make back to it: a MediaCodec codec never gets its buffers
// back and stops after the first packets.
func startBinderThreads() {
	lib, err := purego.Dlopen("libbinder_ndk.so", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		logging.Warnf("nsgo: binder thread pool: %v", err)
		return
	}
	start, err := purego.Dlsym(lib, "ABinderProcess_startThreadPool")
	if err != nil {
		logging.Warnf("nsgo: binder thread pool: %v", err)
		return
	}
	purego.SyscallN(start)
}
