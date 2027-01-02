//go:build darwin

package apple

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const shaderCacheProbe = "#include <metal_stdlib>\nusing namespace metal;\nkernel void nsgo_shader_cache(uint i [[thread_position_in_grid]]) {}\n"

var (
	shaderCacheOnce sync.Once
	// onShaderCacheIdentifier, when set by a test, is called while the process has its identifier.
	onShaderCacheIdentifier func()
)

// ownShaderCache gives a program without a bundle identifier, as go build makes command-line tools, a directory of its own in macOS's shader cache. All such programs share one otherwise, where each process takes whichever numbered slot is free and compiles again what that slot has not seen.
//
// Metal names the directory after the main bundle's CFBundleIdentifier when it first compiles something, and keeps it. So the process has an identifier while it compiles one empty shader and loses it again. Apple documents the identifier and not this use of it: where it has no effect, the shaders compile as they did.
//
// Call it before the process compiles any other shader. The bundle's information is the process's and has no lock, so only headless devices call it: a program with windows may be reading it on other threads.
func ownShaderCache(dev objc.ID) {
	shaderCacheOnce.Do(func() {
		withPool(func() {
			info := unboundInfo()
			if info == 0 {
				return
			}
			key := NSString("CFBundleIdentifier")
			info.Send(sel("setObject:forKey:"), NSString(shaderCacheIdentifier()), key)
			defer info.Send(sel("removeObjectForKey:"), key)
			compileShaderCacheProbe(dev)
			if onShaderCacheIdentifier != nil {
				onShaderCacheIdentifier()
			}
		})
	})
}

// unboundInfo returns the main bundle's information dictionary when it has no CFBundleIdentifier and can be written to, and 0 otherwise.
func unboundInfo() objc.ID {
	cf, err := loadOptional("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if err != nil {
		return 0
	}
	mainBundle, err := purego.Dlsym(cf, "CFBundleGetMainBundle")
	if err != nil {
		return 0
	}
	information, err := purego.Dlsym(cf, "CFBundleGetInfoDictionary")
	if err != nil {
		return 0
	}
	bundle, _, _ := purego.SyscallN(mainBundle)
	if bundle == 0 {
		return 0
	}
	ref, _, _ := purego.SyscallN(information, bundle)
	info := objc.ID(ref)
	if info == 0 || info.Send(sel("objectForKey:"), NSString("CFBundleIdentifier")) != 0 {
		return 0
	}
	// Writing to an immutable dictionary raises an exception. Core Foundation's own class counts as mutable whether or not the dictionary is.
	if !objc.Send[bool](info, sel("isKindOfClass:"), Class("NSMutableDictionary")) || objc.Send[bool](info, sel("isKindOfClass:"), Class("__NSCFDictionary")) {
		return 0
	}
	return info
}

func compileShaderCacheProbe(dev objc.ID) {
	var errObj objc.ID
	lib := dev.Send(sel("newLibraryWithSource:options:error:"), NSString(shaderCacheProbe), objc.ID(0), unsafe.Pointer(&errObj))
	if lib == 0 {
		return
	}
	defer lib.Send(selRelease)
	fn := lib.Send(sel("newFunctionWithName:"), NSString("nsgo_shader_cache"))
	if fn == 0 {
		return
	}
	defer fn.Send(selRelease)
	if state := dev.Send(sel("newComputePipelineStateWithFunction:error:"), fn, unsafe.Pointer(&errObj)); state != 0 {
		state.Send(selRelease)
	}
}

// shaderCacheIdentifier is the same for every build of a program, whatever its file is called.
func shaderCacheIdentifier() string {
	name := ""
	if b, ok := debug.ReadBuildInfo(); ok {
		name = b.Path
	}
	if name == "" || name == "command-line-arguments" {
		if exe, err := os.Executable(); err == nil {
			name = filepath.Base(exe)
		}
	}
	name = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, name)
	// It names a directory, whose name may have 255 bytes.
	return "dev.nsgo.shaders." + name[max(0, len(name)-200):]
}
