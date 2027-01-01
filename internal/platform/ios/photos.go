//go:build ios

package ios

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/logging"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
	"github.com/nsgo-dev/nsgo/internal/platform/privacy"
)

const (
	phAccessLevelAddOnly = int64(1)
	phAuthNotDetermined  = int64(0)
	phAuthAuthorized     = int64(3)
	phAuthLimited        = int64(4)
	phResourceTypePhoto  = int64(1)
)

var (
	photoLibraryOnce sync.Once
	photoLibraryVal1 objc.ID
	photoLibraryVal2 error
)

func photoLibrary() (objc.ID, error) {
	photoLibraryOnce.Do(func() {
		photoLibraryVal1, photoLibraryVal2 = func() (objc.ID, error) {
			_, err := purego.Dlopen("/System/Library/Frameworks/Photos.framework/Photos", purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				return 0, err
			}
			cls := objc.ID(apple.Class("PHPhotoLibrary"))
			if cls == 0 {
				return 0, errors.New("photo library is unavailable")
			}
			return cls, nil
		}()
	})
	return photoLibraryVal1, photoLibraryVal2
}

func (s *surface) savePhoto(r driver.SaveRequest, id uint32) {
	answer := func(saved bool, identifier, message string) {
		ev := driver.Event{Kind: driver.EventFiles, Count: id, Finished: saved, Text: message}
		if saved && identifier != "" {
			ev.Data = identifier
		}
		s.engine.Dispatch(ev)
	}
	if onTV() {
		answer(false, "", "photo library saving is unavailable on tvOS")
		return
	}
	// iOS ends an app that asks for the photo library without a reason in its Info.plist.
	if !privacy.DeclaresUsage("NSPhotoLibraryAddUsageDescription") {
		logging.Errorf("nsgo: SavePhoto needs NSPhotoLibraryAddUsageDescription in the app's Info.plist (nsgo.yaml's apple.info)")
		answer(false, "", "the app declares no NSPhotoLibraryAddUsageDescription")
		return
	}
	libraryClass, err := photoLibrary()
	if err != nil {
		answer(false, "", err.Error())
		return
	}
	write := func(status int64) {
		if status != phAuthAuthorized && status != phAuthLimited {
			answer(false, "", "photo library access denied")
			return
		}
		path, err := r.Stage(filepath.Join(os.TempDir(), "nsgo-photo"))
		if err != nil {
			answer(false, "", err.Error())
			return
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		shared := libraryClass.Send(sel("sharedPhotoLibrary"))
		creationClass := objc.ID(apple.Class("PHAssetCreationRequest"))
		optionsClass := objc.ID(apple.Class("PHAssetResourceCreationOptions"))
		if shared == 0 || creationClass == 0 || optionsClass == 0 {
			os.RemoveAll(filepath.Dir(path))
			answer(false, "", "photo library is unavailable")
			return
		}
		var localID atomic.Pointer[string]
		changes := objcblock.New(func(objc.Block) {
			request := creationClass.Send(sel("creationRequestForAsset"))
			if request == 0 {
				return
			}
			if placeholder := request.Send(sel("placeholderForCreatedAsset")); placeholder != 0 {
				if raw := placeholder.Send(sel("localIdentifier")); raw != 0 {
					s := apple.GoString(raw)
					localID.Store(&s)
				}
			}
			options := optionsClass.Send(selAlloc).Send(sel("init"))
			options.Send(sel("setOriginalFilename:"), apple.NSString(r.Name))
			url := objc.ID(apple.Class("NSURL")).Send(sel("fileURLWithPath:"), apple.NSString(path))
			request.Send(sel("addResourceWithType:fileURL:options:"), phResourceTypePhoto, url, options)
			options.Send(sel("release"))
		})
		completed := objcblock.New(func(_ objc.Block, success bool, err objc.ID) {
			os.RemoveAll(filepath.Dir(path))
			identifier := ""
			if success {
				if p := localID.Load(); p != nil {
					identifier = *p
				}
			}
			message := ""
			if !success {
				message = "the photo library could not save the image"
				if err != 0 {
					if desc := apple.GoString(err.Send(sel("localizedDescription"))); desc != "" {
						message = desc
					}
				}
			}
			answer(success, identifier, message)
		})
		shared.Send(sel("performChanges:completionHandler:"), changes, completed)
		changes.Release()
		completed.Release()
	}
	status := objc.Send[int64](libraryClass, sel("authorizationStatusForAccessLevel:"), phAccessLevelAddOnly)
	if status != phAuthNotDetermined {
		go write(status)
		return
	}
	permission := objcblock.New(func(_ objc.Block, status int64) { go write(status) })
	libraryClass.Send(sel("requestAuthorizationForAccessLevel:handler:"), phAccessLevelAddOnly, permission)
	permission.Release()
}

func (s *surface) saveVideo(r driver.SaveRequest, id uint32) {
	answer := func(saved bool, identifier, message string) {
		ev := driver.Event{Kind: driver.EventFiles, Count: id, Finished: saved, Text: message}
		if saved && identifier != "" {
			ev.Data = identifier
		}
		s.engine.Dispatch(ev)
	}
	if onTV() {
		answer(false, "", "video library saving is unavailable on tvOS")
		return
	}
	// iOS ends an app that asks for the photo library without a reason in its Info.plist.
	if !privacy.DeclaresUsage("NSPhotoLibraryAddUsageDescription") {
		logging.Errorf("nsgo: SaveVideo needs NSPhotoLibraryAddUsageDescription in the app's Info.plist (nsgo.yaml's apple.info)")
		answer(false, "", "the app declares no NSPhotoLibraryAddUsageDescription")
		return
	}
	libraryClass, err := photoLibrary()
	if err != nil {
		answer(false, "", err.Error())
		return
	}
	write := func(status int64) {
		if status != phAuthAuthorized && status != phAuthLimited {
			answer(false, "", "photo library access denied")
			return
		}
		stageReq := r
		stageReq.Name = videoStageName(stageReq.Name, stageReq.MIME)
		path, err := stageReq.Stage(filepath.Join(os.TempDir(), "nsgo-video"))
		if err != nil {
			answer(false, "", err.Error())
			return
		}
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))
		shared := libraryClass.Send(sel("sharedPhotoLibrary"))
		changeClass := objc.ID(apple.Class("PHAssetChangeRequest"))
		if shared == 0 || changeClass == 0 {
			os.RemoveAll(filepath.Dir(path))
			answer(false, "", "photo library is unavailable")
			return
		}
		var created atomic.Bool
		var localID atomic.Pointer[string]
		changes := objcblock.New(func(objc.Block) {
			url := objc.ID(apple.Class("NSURL")).Send(sel("fileURLWithPath:"), apple.NSString(path))
			request := changeClass.Send(sel("creationRequestForAssetFromVideoAtFileURL:"), url)
			if request == 0 {
				return
			}
			created.Store(true)
			if placeholder := request.Send(sel("placeholderForCreatedAsset")); placeholder != 0 {
				if raw := placeholder.Send(sel("localIdentifier")); raw != 0 {
					s := apple.GoString(raw)
					localID.Store(&s)
				}
			}
		})
		completed := objcblock.New(func(_ objc.Block, success bool, err objc.ID) {
			os.RemoveAll(filepath.Dir(path))
			if !created.Load() {
				success = false
			}
			identifier := ""
			if success {
				if p := localID.Load(); p != nil {
					identifier = *p
				}
			}
			message := ""
			if !success {
				message = "the photo library could not save the video"
				if err != 0 {
					if desc := apple.GoString(err.Send(sel("localizedDescription"))); desc != "" {
						message = desc
					}
				}
			}
			answer(success, identifier, message)
		})
		shared.Send(sel("performChanges:completionHandler:"), changes, completed)
		changes.Release()
		completed.Release()
	}
	status := objc.Send[int64](libraryClass, sel("authorizationStatusForAccessLevel:"), phAccessLevelAddOnly)
	if status != phAuthNotDetermined {
		go write(status)
		return
	}
	permission := objcblock.New(func(_ objc.Block, status int64) { go write(status) })
	libraryClass.Send(sel("requestAuthorizationForAccessLevel:handler:"), phAccessLevelAddOnly, permission)
	permission.Release()
}

// videoStageName ensures the staged file carries a video extension when the
// caller gave none, because PHAssetChangeRequest determines the container UTI
// from the file URL's path extension.
func videoStageName(name, mime string) string {
	if filepath.Ext(name) != "" {
		return name
	}
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "video/mp4":
		return name + ".mp4"
	case "video/quicktime":
		return name + ".mov"
	case "video/webm":
		return name + ".webm"
	case "video/x-matroska":
		return name + ".mkv"
	case "video/x-msvideo":
		return name + ".avi"
	case "video/3gpp":
		return name + ".3gp"
	case "video/ogg":
		return name + ".ogv"
	case "video/x-flv":
		return name + ".flv"
	default:
		return name
	}
}
