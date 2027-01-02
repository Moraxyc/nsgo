//go:build ios

package main

import (
	"math"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/platform/apple"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

func center() objc.ID {
	return objc.ID(apple.Class("UNUserNotificationCenter")).Send(objc.RegisterName("currentNotificationCenter"))
}

// allowNotifications asks for provisional notifications, which show quietly.
func allowNotifications(done func(bool)) {
	const alert, provisional = 1 << 2, 1 << 6
	apple.WithPool(func() {
		answer := objcblock.New(func(_ objc.Block, ok bool, _ objc.ID) { done(ok) })
		center().Send(objc.RegisterName("requestAuthorizationWithOptions:completionHandler:"), uint(alert|provisional), answer)
		answer.Release()
	})
}

// delivered answers with the identifiers of the notifications iOS shows for the app.
func delivered(done func(string)) {
	apple.WithPool(func() {
		answer := objcblock.New(func(_ objc.Block, items objc.ID) {
			var ids []string
			apple.ForEach(items, func(item objc.ID) {
				ids = append(ids, apple.GoString(item.Send(objc.RegisterName("request")).Send(objc.RegisterName("identifier"))))
			})
			done(strings.Join(ids, ","))
		})
		center().Send(objc.RegisterName("getDeliveredNotificationsWithCompletionHandler:"), answer)
		answer.Release()
	})
}

// remaining is how long iOS still lets the app run in the background.
// watchOS has no UIApplication.backgroundTimeRemaining and reports "n/a".
func remaining() string {
	cls := apple.Class("UIApplication")
	if cls == 0 {
		return "n/a"
	}
	app := objc.ID(cls).Send(objc.RegisterName("sharedApplication"))
	sel := objc.RegisterName("backgroundTimeRemaining")
	if app == 0 || !objc.Send[bool](app, objc.RegisterName("respondsToSelector:"), sel) {
		return "n/a"
	}
	s := objc.Send[float64](app, sel)
	if s > math.MaxInt32 {
		return "unlimited"
	}
	return time.Duration(s * float64(time.Second)).Round(time.Millisecond).String()
}
