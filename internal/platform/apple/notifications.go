//go:build darwin

package apple

import (
	"context"
	"encoding/hex"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

// System notifications for macOS and iOS through UserNotifications' UNUserNotificationCenter, as NSH's notifications: its delegate shows them while the app is in front and reports their presses and the actions chosen, the one that launched the app included. A notification's actions are those of a category the center registers for that set of actions, named after its hash; actions run in the background, without bringing the app to the front. The center serves only an app in a bundle, and raises for a bare executable, so one outside a bundle answers unavailable. A scheduled notification is the center's pending request, which the system shows at its trigger with the app's process ended.

const notificationsPath = "/System/Library/Frameworks/UserNotifications.framework/UserNotifications"

// notifications holds what the delegate reports: the presses and actions it heard before a surface listened, and where they go once one does, and the categories of actions registered in this run.
var notifications struct {
	mu         sync.Mutex
	press      func(driver.Event)
	pending    []driver.Event
	categories map[string]bool
}

// hasNotificationCenter reports whether the process has a notification center, an app bundle with the framework, without touching the center, which on macOS ties the Dock badge to the user's badge setting.
var (
	hasNotificationCenterOnce sync.Once
	hasNotificationCenterVal  bool
)

func hasNotificationCenter() bool {
	hasNotificationCenterOnce.Do(func() {
		hasNotificationCenterVal = func() bool {
			bundle := objc.ID(Class("NSBundle")).Send(sel("mainBundle"))
			if bundle.Send(sel("bundleIdentifier")) == 0 || !strings.HasSuffix(GoString(bundle.Send(sel("bundlePath"))), ".app") {
				return false
			}
			if _, err := loadOptional(notificationsPath); err != nil {
				return false
			}
			return Class("UNUserNotificationCenter") != 0
		}()
	})
	return hasNotificationCenterVal
}

// notificationCenter returns the current center, or 0 where the process has none: outside an app bundle, or without the framework.
var (
	notificationCenterOnce sync.Once
	notificationCenterVal  objc.ID
)

func notificationCenter() objc.ID {
	notificationCenterOnce.Do(func() {
		notificationCenterVal = func() objc.ID {
			if !hasNotificationCenter() {
				return 0
			}
			return objc.ID(Class("UNUserNotificationCenter")).Send(sel("currentNotificationCenter"))
		}()
	})
	return notificationCenterVal
}

// notificationsUsedKey is the defaults key NSGo sets once the app checks or asks for the notification permission or shows a notification, so later launches set the delegate before launching ends and hear a press on a notification an earlier run showed.
const notificationsUsedKey = "NSGoNotifications"

// NotificationsUsed reports whether the app checked or asked for the notification permission or showed a notification, in this run or an earlier one, without touching the center: a bundled macOS app whose process touched it has its Dock badge shown only while the user allows its badges.
func NotificationsUsed() bool {
	defaults := objc.ID(Class("NSUserDefaults")).Send(sel("standardUserDefaults"))
	return MsgBool(defaults, sel("boolForKey:"), uintptr(NSString(notificationsUsedKey)))
}

// useNotifications returns the center for the app's use of notifications, or 0 where it has none, recording that use and making NSGo its delegate.
func useNotifications() objc.ID {
	center := notificationCenter()
	if center == 0 {
		return 0
	}
	if !NotificationsUsed() {
		defaults := objc.ID(Class("NSUserDefaults")).Send(sel("standardUserDefaults"))
		defaults.Send(sel("setBool:forKey:"), true, NSString(notificationsUsedKey))
	}
	WatchNotifications()
	return center
}

// notificationDelegate is the one delegate WatchNotifications gives the center: its class can be registered only once.
var (
	notificationDelegateOnce sync.Once
	notificationDelegateVal  objc.ID
)

func notificationDelegate() objc.ID {
	notificationDelegateOnce.Do(func() {
		notificationDelegateVal = func() objc.ID {
			// UNNotificationPresentationOptions: banner, list, sound and badge, as the notification asks.
			const present = 1<<4 | 1<<3 | 1<<1 | 1<<0
			var protocols []*objc.Protocol
			if p := objc.GetProtocol("UNUserNotificationCenterDelegate"); p != nil {
				protocols = append(protocols, p)
			}
			return objc.ID(RegisterClass("NsgoNotificationDelegate", Class("NSObject"), protocols, []objc.MethodDef{
				{Cmd: sel("userNotificationCenter:willPresentNotification:withCompletionHandler:"),
					Fn: func(_ objc.ID, _ objc.SEL, _, _, done objc.ID) { CallBlock(done, present) }},
				{Cmd: sel("userNotificationCenter:didReceiveNotificationResponse:withCompletionHandler:"),
					Fn: func(_ objc.ID, _ objc.SEL, _, response, done objc.ID) {
						action := GoString(response.Send(sel("actionIdentifier")))
						id := GoString(response.Send(sel("notification")).Send(sel("request")).Send(sel("identifier")))
						switch action {
						case "com.apple.UNNotificationDefaultActionIdentifier":
							notificationPressed(driver.Event{Kind: driver.EventNotificationPress, Text: id})
						case "com.apple.UNNotificationDismissActionIdentifier":
						default:
							r := &driver.NotificationResponse{ActionID: action}
							if objc.Send[bool](response, sel("isKindOfClass:"), Class("UNTextInputNotificationResponse")) {
								r.Text = GoString(response.Send(sel("userText")))
							}
							notificationPressed(driver.Event{Kind: driver.EventNotificationPress, Text: id, Data: r})
						}
						CallBlock(done)
					}},
			})).Send(sel("new"))
		}()
	})
	return notificationDelegateVal
}

// WatchNotifications makes NSGo the center's delegate; calling it again changes nothing. Call it as the app starts, before it finishes launching, so the press that launched it is heard; macOS calls it then only for an app that used notifications before (NotificationsUsed), so one that only sets a Dock badge never touches the center.
func WatchNotifications() {
	center := notificationCenter()
	if center == 0 {
		return
	}
	center.Send(sel("setDelegate:"), notificationDelegate())
}

// SetNotificationPress sends the presses of notifications and the actions chosen, as EventNotificationPress, to press, those heard before it first.
func SetNotificationPress(press func(driver.Event)) {
	notifications.mu.Lock()
	notifications.press = press
	pending := notifications.pending
	notifications.pending = nil
	notifications.mu.Unlock()
	for _, ev := range pending {
		press(ev)
	}
}

func notificationPressed(ev driver.Event) {
	notifications.mu.Lock()
	press := notifications.press
	if press == nil {
		notifications.pending = append(notifications.pending, ev)
	}
	notifications.mu.Unlock()
	if press != nil {
		press(ev)
	}
}

// NotificationPermission answers with whether the app may show
// notifications (driver.NotificationsNotAsked, ...), asking the user
// first when ask is set and the user was not asked yet. answer runs on
// any goroutine.
func NotificationPermission(ask bool, answer func(int)) {
	center := useNotifications()
	if center == 0 {
		answer(driver.NotificationsUnavailable)
		return
	}
	query := func() {
		read := objcblock.New(func(_ objc.Block, settings objc.ID) {
			// UNAuthorizationStatus: not determined, denied, authorized,
			// provisional and ephemeral.
			switch objc.Send[int](settings, sel("authorizationStatus")) {
			case 0:
				answer(driver.NotificationsNotAsked)
			case 1:
				answer(driver.NotificationsDenied)
			default:
				answer(driver.NotificationsGranted)
			}
		})
		center.Send(sel("getNotificationSettingsWithCompletionHandler:"), read)
		read.Release()
	}
	if !ask {
		query()
		return
	}
	// UNAuthorizationOptions: badge, sound and alert.
	const options = 1<<0 | 1<<1 | 1<<2
	asked := objcblock.New(func(_ objc.Block, _ bool, _ objc.ID) { query() })
	center.Send(sel("requestAuthorizationWithOptions:completionHandler:"), uint(options), asked)
	asked.Release()
}

// NotificationsAvailable reports whether the process has a notification center, which also shows the notifications it schedules after the process ends, their actions and image attachments, and plays their sounds from the bundle: Environment.ScheduledNotifications, NotificationActions, NotificationReply, NotificationSound, NotificationIcon and NotificationImage. It leaves the center untouched, as the environment is read before the app uses notifications.
func NotificationsAvailable() bool { return hasNotificationCenter() }

// notificationImageTimeout bounds how long ShowNotification waits to load or encode an attachment image before posting without one.
const notificationImageTimeout = 15 * time.Second

// ShowNotification shows n, or schedules it for its At, replacing a notification of its ID, delivered or pending, and answers with whether the center took it: not without the permission. answer runs on any goroutine.
func ShowNotification(n driver.Notification, answer func(bool)) {
	center := useNotifications()
	if center == 0 {
		answer(false)
		return
	}
	attached := notificationAttached(n)
	if attached.Empty() {
		notificationCalls.do(func() { postNotification(center, n, "", answer) })
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), notificationImageTimeout)
		defer cancel()
		path := ""
		WithPool(func() { path = stageNotificationImage(ctx, attached) })
		notificationCalls.do(func() { postNotification(center, n, path, answer) })
	}()
}

// notificationCalls are the calls that show and close notifications and set the badge, in the order the app made them. UserNotifications waits for the system's notification service in some of them, as in removing the pending ones, so they never run on the main thread: a service that is stuck would freeze the app, before its first frame when it closes an old notification as it starts.
var notificationCalls callQueue

// callQueue runs calls one after the other on a goroutine of its own, which ends when none is left.
type callQueue struct {
	mu      sync.Mutex
	calls   []func()
	running bool
}

func (q *callQueue) do(call func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.calls = append(q.calls, call)
	if !q.running {
		q.running = true
		go q.run()
	}
}

func (q *callQueue) run() {
	for {
		q.mu.Lock()
		if len(q.calls) == 0 {
			q.calls, q.running = nil, false
			q.mu.Unlock()
			return
		}
		call := q.calls[0]
		q.calls = q.calls[1:]
		q.mu.Unlock()
		WithPool(call)
	}
}

// notificationAttached is the picture n attaches: its Image, else its Icon, as the center has no place for an icon of the notification's own.
func notificationAttached(n driver.Notification) driver.ImageSource {
	if n.Image.Empty() {
		return n.Icon
	}
	return n.Image
}

func postNotification(center objc.ID, n driver.Notification, imagePath string, answer func(bool)) {
	content := objc.ID(Class("UNMutableNotificationContent")).Send(sel("new"))
	content.Send(sel("setTitle:"), NSString(n.Title))
	content.Send(sel("setBody:"), NSString(n.Body))
	if !n.Silent {
		content.Send(sel("setSound:"), notificationSound(n.Sound))
	}
	if att := notificationAttachment(imagePath); att != 0 {
		list := objc.ID(Class("NSArray")).Send(sel("arrayWithObject:"), att)
		content.Send(sel("setAttachments:"), list)
	}
	add := func() {
		request := objc.ID(Class("UNNotificationRequest")).Send(sel("requestWithIdentifier:content:trigger:"),
			NSString(n.ID), content, notificationTrigger(n))
		content.Send(sel("release"))
		added := objcblock.New(func(_ objc.Block, failure objc.ID) {
			if imagePath != "" {
				_ = os.Remove(imagePath)
			}
			answer(failure == 0)
		})
		center.Send(sel("addNotificationRequest:withCompletionHandler:"), request, added)
		added.Release()
	}
	if len(n.Actions) == 0 {
		add()
		return
	}
	category := notificationCategoryID(n.Actions)
	content.Send(sel("setCategoryIdentifier:"), NSString(category))
	registerNotificationCategory(center, category, n.Actions, add)
}

// notificationAttachment builds a UNNotificationAttachment from a staged local image file, removing the temp file if UserNotifications rejects it.
func notificationAttachment(path string) objc.ID {
	if path == "" {
		return 0
	}
	cls := Class("UNNotificationAttachment")
	if cls == 0 {
		_ = os.Remove(path)
		return 0
	}
	fileURL := objc.ID(Class("NSURL")).Send(sel("fileURLWithPath:"), NSString(path))
	var errObj objc.ID
	att := objc.ID(cls).Send(sel("attachmentWithIdentifier:URL:options:error:"),
		NSString("image"), fileURL, objc.ID(0), unsafe.Pointer(&errObj))
	if att == 0 {
		_ = os.Remove(path)
	}
	return att
}

// stageNotificationImage loads and encodes src into a temporary file with a UNNotificationAttachment-supported extension (.png, .jpg, or .gif), returning "" if loading or encoding fails. UNNotificationAttachment moves the staged file into UserNotifications' store, so original files are never passed directly.
func stageNotificationImage(ctx context.Context, src driver.ImageSource) string {
	data, ext := notificationImageData(ctx, src)
	if len(data) == 0 || ext == "" {
		return ""
	}
	f, err := os.CreateTemp("", "nsgo-notif-*"+ext)
	if err != nil {
		return ""
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return ""
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return ""
	}
	return path
}

func notificationImageData(ctx context.Context, src driver.ImageSource) ([]byte, string) {
	if src.Empty() {
		return nil, ""
	}
	if src.Pixels != nil {
		d := pixelsImage(src, request{})
		defer d.release()
		if d.image == 0 {
			return nil, ""
		}
		pngData, err := PNGImage(d.image)
		if err != nil {
			return nil, ""
		}
		return pngData, ".png"
	}
	if src.Compressed != nil {
		rgba, err := driver.DecodeCompressedImageToRGBA(src.Compressed)
		if err != nil {
			return nil, ""
		}
		return notificationImageData(ctx, driver.ImageSource{Pixels: rgba})
	}
	raw, err := imageload.Load(ctx, src, nil)
	if err != nil || len(raw) == 0 {
		return nil, ""
	}
	switch driver.SniffImage(raw) {
	case "image/png":
		return raw, ".png"
	case "image/jpeg":
		return raw, ".jpg"
	case "image/gif":
		return raw, ".gif"
	}
	if driver.IsKTX2(raw) {
		comp, err := driver.ParseKTX2(raw)
		if err != nil {
			return nil, ""
		}
		return notificationImageData(ctx, driver.ImageSource{Compressed: comp})
	}
	if pngData, _, err := Encode(raw, 0, false, 0); err == nil && len(pngData) > 0 {
		return pngData, ".png"
	}
	d, err := decode(ctx, raw, request{mode: driver.Stretch, still: true})
	if err != nil {
		return nil, ""
	}
	defer d.release()
	if d.image == 0 {
		return nil, ""
	}
	pngData, err := PNGImage(d.image)
	if err != nil {
		return nil, ""
	}
	return pngData, ".png"
}

// notificationCategoryID names the category of a set of actions after their hash, so notifications with the same actions share one, in this run and later ones.
func notificationCategoryID(actions []driver.NotificationAction) string {
	var buf []byte
	for _, a := range actions {
		for _, s := range []string{a.ID, a.Title, strconv.FormatBool(a.Destructive), strconv.FormatBool(a.Reply), a.ReplyPlaceholder} {
			buf = strconv.AppendQuote(buf, s)
		}
	}
	sum := driver.Sum256(buf)
	return "nsgo.actions." + hex.EncodeToString(sum[:])[:16]
}

// registerNotificationCategory adds the category id of actions to the center's, keeping those it has, which notifications earlier runs scheduled may name, and then calls then, at once when this run registered it already.
func registerNotificationCategory(center objc.ID, id string, actions []driver.NotificationAction, then func()) {
	notifications.mu.Lock()
	done := notifications.categories[id]
	notifications.mu.Unlock()
	if done {
		then()
		return
	}
	category := notificationCategory(id, actions)
	got := objcblock.New(func(_ objc.Block, have objc.ID) {
		set := objc.ID(Class("NSSet")).Send(sel("setWithObject:"), category)
		if have != 0 {
			set = have.Send(sel("setByAddingObject:"), category)
		}
		center.Send(sel("setNotificationCategories:"), set)
		category.Send(sel("release"))
		notifications.mu.Lock()
		if notifications.categories == nil {
			notifications.categories = map[string]bool{}
		}
		notifications.categories[id] = true
		notifications.mu.Unlock()
		then()
	})
	center.Send(sel("getNotificationCategoriesWithCompletionHandler:"), got)
	got.Release()
}

// notificationCategory makes the category id of actions, retained: each a background action, destructive where it says, and a text input one for a reply.
func notificationCategory(id string, actions []driver.NotificationAction) objc.ID {
	// UNNotificationActionOptions' destructive.
	const destructive = 1 << 1
	items := make([]objc.ID, len(actions))
	for i, a := range actions {
		var options uint
		if a.Destructive {
			options |= destructive
		}
		if a.Reply {
			items[i] = objc.ID(Class("UNTextInputNotificationAction")).Send(sel("actionWithIdentifier:title:options:textInputButtonTitle:textInputPlaceholder:"),
				NSString(a.ID), NSString(a.Title), options, NSString(a.Title), NSString(a.ReplyPlaceholder))
		} else {
			items[i] = objc.ID(Class("UNNotificationAction")).Send(sel("actionWithIdentifier:title:options:"), NSString(a.ID), NSString(a.Title), options)
		}
	}
	list := objc.ID(Class("NSArray")).Send(sel("arrayWithObjects:count:"), unsafe.Pointer(&items[0]), uint(len(items)))
	none := objc.ID(Class("NSArray")).Send(sel("array"))
	return objc.ID(Class("UNNotificationCategory")).Send(sel("categoryWithIdentifier:actions:intentIdentifiers:options:"),
		NSString(id), list, none, uint(0)).Send(sel("retain"))
}

// notificationSound is the sound of a notification that plays one: its file, which the center finds by its path in the bundle's resources, the resource root asset: paths resolve against, else the default. Apple's platforms name no system sounds for notifications.
func notificationSound(s driver.NotificationSound) objc.ID {
	if s.File != "" {
		return objc.ID(Class("UNNotificationSound")).Send(sel("soundNamed:"), NSString(s.File))
	}
	return objc.ID(Class("UNNotificationSound")).Send(sel("defaultSound"))
}

// notificationTrigger is when the center shows n: nil for now, an interval's trigger for one At, and for a repeated one a calendar trigger matching At's time of day, and its weekday for a weekly one, in the device's time zone as it changes.
func notificationTrigger(n driver.Notification) objc.ID {
	if n.At.IsZero() {
		return 0
	}
	if n.Repeat == driver.NotificationOnce {
		// The interval must be positive; one just passed shows at once.
		return objc.ID(Class("UNTimeIntervalNotificationTrigger")).Send(sel("triggerWithTimeInterval:repeats:"),
			max(time.Until(n.At).Seconds(), 0.001), false)
	}
	parts := objc.ID(Class("NSDateComponents")).Send(sel("new"))
	parts.Send(sel("setHour:"), n.At.Hour())
	parts.Send(sel("setMinute:"), n.At.Minute())
	parts.Send(sel("setSecond:"), n.At.Second())
	if n.Repeat == driver.NotificationWeekly {
		// NSCalendar's weekdays start at 1, Sunday.
		parts.Send(sel("setWeekday:"), int(n.At.Weekday())+1)
	}
	trigger := objc.ID(Class("UNCalendarNotificationTrigger")).Send(sel("triggerWithDateMatchingComponents:repeats:"), parts, true)
	parts.Send(sel("release"))
	return trigger
}

// CloseNotification removes the notification called id, shown or still to show, and every one the app's notification center holds when id is empty, those earlier runs left included. A macOS app that never used notifications has none to close, and closing leaves its center untouched, as an app clearing them each time it comes to the front would otherwise make its Dock badge wait for the user to allow badges.
func CloseNotification(id string) {
	if runtime.GOOS == "darwin" && !NotificationsUsed() {
		return
	}
	center := notificationCenter()
	if center == 0 {
		return
	}
	notificationCalls.do(func() {
		if id == "" {
			center.Send(sel("removeAllDeliveredNotifications"))
			center.Send(sel("removeAllPendingNotificationRequests"))
			return
		}
		ids := objc.ID(Class("NSArray")).Send(sel("arrayWithObject:"), NSString(id))
		center.Send(sel("removeDeliveredNotificationsWithIdentifiers:"), ids)
		center.Send(sel("removePendingNotificationRequestsWithIdentifiers:"), ids)
	})
}

// SetCenterBadge sets the badge through the center, as iOS 16 and later do, and reports whether the center can. The badge is set after the notification calls made before it (notificationCalls), as the center makes a caller wait for those.
func SetCenterBadge(count uint32) bool {
	center := notificationCenter()
	if center == 0 || !MsgBool(center, sel("respondsToSelector:"), uintptr(sel("setBadgeCount:withCompletionHandler:"))) {
		return false
	}
	notificationCalls.do(func() { center.Send(sel("setBadgeCount:withCompletionHandler:"), int(count), objc.ID(0)) })
	return true
}
