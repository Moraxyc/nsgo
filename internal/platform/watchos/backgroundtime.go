//go:build ios

package watchos

import (
	"context"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// watchHideCommitTimeout bounds how long hideForBackground keeps the process
// running for the app's background commit (such as taking HoldBackgroundTime).
const watchHideCommitTimeout = 2 * time.Second

// startNSProcessInfoExpiringActivity calls NSProcessInfo's
// performExpiringActivityWithReason:usingBlock:, falling back to immediate
// expiry if the selector is unavailable.
func startNSProcessInfoExpiringActivity(reason string, fn func(expired bool)) {
	apple.WithPool(func() {
		cls := apple.Class("NSProcessInfo")
		if cls == 0 {
			fn(true)
			return
		}
		info := objc.ID(cls).Send(objc.RegisterName("processInfo"))
		sel := objc.RegisterName("performExpiringActivityWithReason:usingBlock:")
		if info == 0 || !objc.Send[bool](info, objc.RegisterName("respondsToSelector:"), sel) {
			fn(true)
			return
		}
		block := objcblock.New(func(_ objc.Block, expired bool) {
			fn(expired)
		})
		info.Send(sel, apple.NSString(reason), block)
		block.Release()
	})
}

func beginWatchBackgroundActivity(reason string) *watchExpiringActivity {
	return startWatchExpiringActivity(startNSProcessInfoExpiringActivity, reason, 0, nil, nil)
}

func (s *surface) initBackgroundTime() {
	s.backgroundTime.mu.Lock()
	if s.backgroundTime.start == nil {
		s.backgroundTime.start = startNSProcessInfoExpiringActivity
		s.backgroundTime.grace = watchBackgroundGrace
	}
	s.backgroundTime.mu.Unlock()
}

func (s *surface) holdBackgroundTime(id uint32, reason string) {
	s.initBackgroundTime()
	var dispatch func(driver.Event)
	if s.engine != nil {
		dispatch = s.engine.Dispatch
	}
	s.backgroundTime.hold(id, reason, dispatch)
}

func (s *surface) releaseBackgroundTime(id uint32) {
	s.backgroundTime.release(id)
}

// hideForBackground runs OnQuit handlers, flushes storage, and holds a brief
// expiring activity until the engine commits what the app did upon seeing
// LifecycleBackground (such as HoldBackgroundTime).
func (s *surface) hideForBackground() {
	if s == nil || s.engine == nil {
		return
	}
	task := beginWatchBackgroundActivity("NSGo quit")
	e := s.engine
	e.Hide()
	engine.SyncStorage()
	apple.OnMain(func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), watchHideCommitTimeout)
			defer cancel()
			_ = e.SyncContext(ctx)
			apple.OnMain(task.End)
		}()
	})
}

// showWatchNotification wraps apple.ShowNotification in an expiring activity so
// a notification shown in the same commit that releases HoldBackgroundTime
// reaches UNUserNotificationCenter before watchOS suspends the process.
func showWatchNotification(n driver.Notification, answer func(bool)) {
	task := beginWatchBackgroundActivity("NSGo notification")
	apple.ShowNotification(n, func(shown bool) {
		answer(shown)
		task.End()
	})
}
