package core

import (
	"errors"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// NotificationPermission is whether the app may show notifications.
type NotificationPermission uint8

const (
	// NotificationsNotAsked is the user not asked yet:
	// RequestNotificationPermission shows the system's prompt.
	NotificationsNotAsked NotificationPermission = iota
	// NotificationsGranted lets the app show them.
	NotificationsGranted
	// NotificationsDenied keeps the app from showing them; only the
	// system's settings change it.
	NotificationsDenied
	// NotificationsUnavailable is a platform or a build that shows none,
	// such as a macOS app run outside its bundle, or code its Access does
	// not grant AccessNotifications.
	NotificationsUnavailable
)

// String returns NSH's name of p: "default", "granted", "denied" or
// "unavailable".
func (p NotificationPermission) String() string {
	switch p {
	case NotificationsGranted:
		return "granted"
	case NotificationsDenied:
		return "denied"
	case NotificationsUnavailable:
		return "unavailable"
	}
	return "default"
}

// Notification is a system notification (ShowNotification).
type Notification struct {
	// ID is the app's name for it: showing another with the same ID replaces it, shown or still to show, CloseNotification removes it and a press reports it. Keep in it what the press opens ("chat:42"), as a press can start the app anew.
	ID string
	// Title and Body are its text.
	Title, Body string
	// Icon is an optional picture of who or what it is from, such as a sender's avatar, shown in the place of the app's icon where Env.CanNotificationIcon says the platform has one: Linux's image-data, Windows' app logo, Android's large icon and the web's icon. macOS, iOS and watchOS, which have no such place, attach it when Image is empty. Elsewhere it is ignored.
	Icon ImageSource
	// Image is an optional picture it shares, such as a photo, shown large where Env.CanNotificationImage says the platform does: inline on Windows, as Android's big picture, as the web's image, and attached on macOS, iOS and watchOS. Elsewhere, Linux included, it is ignored. ShowNotification copies the bytes and pixels of both before it returns.
	Image ImageSource
	// Silent shows it without the system's sound or vibration, whatever Sound says.
	Silent bool
	// Sound is the sound it plays, the system's default when zero, where Env.CanNotificationSound says the platform plays one of the app's; elsewhere it plays the default.
	Sound NotificationSound
	// At, when later than now (Scope.WallTime), schedules it to show then, where Env.CanScheduleNotifications says the platform does (whether the app runs or not on macOS, iOS, watchOS, Android and Windows, and while the app or page runs on Linux and the web); zero or earlier shows it at once.
	At time.Time
	// Repeat shows it again and again, at At's time of day, its clock reading in At's location, which the device keeps to in its own time zone, and for NotificationWeekly on At's weekday: first at the next such time after now, whatever At's date. It needs At.
	Repeat NotificationRepeat
	// Actions are the buttons it shows, in order, where Env.CanNotificationActions says the platform does; elsewhere it shows without them. Choosing one calls OnNotificationAction's handlers and closes the notification, without bringing the app to the front.
	Actions []NotificationAction
	// Conversation adds Android messaging and grouping to immediate notifications.
	// Other platforms use Title and Body. Icon represents the conversation.
	Conversation *NotificationConversation
	// Channel selects an Android notification channel for non-silent notifications
	// without a custom Sound.File. Other platforms ignore it.
	Channel NotificationChannel
}

// NotificationConversation gives an immediate notification Android's messaging style.
type NotificationConversation struct {
	// User is the local user's display name. Title names a group chat; leave it empty for a direct message.
	User, Title string
	// GroupID groups separate notifications and identifies their summary on press. GroupTitle labels it.
	GroupID, GroupTitle string
	// Messages are new messages in timeline order. An empty slice replaces history with the plain notification.
	Messages []NotificationMessage
}

// NotificationMessage is one message from Sender, identified by SenderID. ID identifies the message across updates.
type NotificationMessage struct {
	ID, SenderID, Sender, Text string
	// UnixMilli is when it was sent, or 0 for now.
	UnixMilli int64
}

// NotificationChannel selects an Android notification channel (Notification.Channel).
type NotificationChannel struct {
	// ID names the channel under nsgo's namespace ("nsgo.ch.<ID>").
	// Empty uses the default notification channel.
	ID string
	// Name is the user-visible channel label in Android settings.
	Name string
	// High requests IMPORTANCE_HIGH with vibration when creating the channel.
	High bool
}

// NotificationAction is a button of a notification (Notification.Actions).
type NotificationAction struct {
	// ID is the app's name for it, which NotificationResponse.ActionID reports, and Title its label.
	ID, Title string
	// Destructive marks it as one that deletes or refuses, which macOS, iOS and watchOS show in red and Windows 11 as a critical button.
	Destructive bool
	// Reply lets the user type a reply, which NotificationResponse.Text reports, where Env.CanNotificationReply says the platform does; elsewhere it is a plain button. ReplyPlaceholder is the hint the empty field shows.
	Reply            bool
	ReplyPlaceholder string
}

// NotificationResponse is the user's choice of a notification's action (OnNotificationAction).
type NotificationResponse struct {
	// NotificationID is the notification's ID and ActionID the action's.
	NotificationID, ActionID string
	// Text is what the user typed into a reply action, "" for another.
	Text string
}

// NotificationSound is the sound a notification plays (Notification.Sound): File where the platform plays the app's own files, else Name where it names its own sounds, else the system's default.
type NotificationSound struct {
	// File is a sound file in the app's resources, its path under resources/ as an asset: URL's ("sounds/approval.caf"): a .caf, .aiff or .wav of 30 seconds or less for macOS, iOS and watchOS, any file Android plays, and on Windows, only in an MSIX package, an .m4a, .mp3, .wav, .wma, .aac or .flac.
	File string
	// Name is a sound the platform names: one of Windows' ms-winsoundevent sounds ("Notification.Reminder"), or a name of the freedesktop sound naming specification on Linux ("message-new-instant"). Apple platforms and Android have none.
	Name string
}

// NotificationRepeat is how often a scheduled notification shows (Notification.Repeat).
type NotificationRepeat uint8

const (
	// NotificationOnce shows it once.
	NotificationOnce NotificationRepeat = iota
	// NotificationDaily shows it every day at At's time of day.
	NotificationDaily
	// NotificationWeekly shows it every week on At's weekday at its time of day.
	NotificationWeekly
)

// ErrNotification is ShowNotification's error for a notification without an ID or a title, with a Repeat it does not know or no At to repeat, with an action without an ID or a title or with another's ID, or with a Sound.File that is not a path in the app's resources.
var ErrNotification = errors.New("nsgo: a notification needs an ID and a title, a repeated one a time, each action an ID of its own and a title, and a sound file a path in the app's resources")

// NotificationPermission answers done with whether the app may show notifications, without asking the user. On macOS checking uses the notification center as asking does, so from then on the app's Dock badge shows only while the user allows its badges.
func (cx *Scope) NotificationPermission(done func(NotificationPermission)) {
	cx.notificationPermission(false, done)
}

// RequestNotificationPermission asks the user to let the app show notifications, with the system's prompt the first time, and answers done with the permission. Ask as the user does something that needs them: browsers refuse a prompt the user did not cause, and iOS and Android ask only once. An iOS app's badge needs it too, as does a macOS app's once it checks or asks for the permission or shows a notification.
func (cx *Scope) RequestNotificationPermission(done func(NotificationPermission)) {
	cx.notificationPermission(true, done)
}

func notificationStatus(p NotificationPermission) PermissionStatus {
	switch p {
	case NotificationsNotAsked:
		return PermissionNotAsked
	case NotificationsGranted:
		return PermissionGranted
	case NotificationsDenied:
		return PermissionDenied
	}
	return PermissionUnavailable
}

func (cx *Scope) notificationPermission(ask bool, done func(NotificationPermission)) {
	t := cx.tree()
	if t == nil || cx.denied(serviceNotifications, "") {
		if done != nil {
			done(NotificationsUnavailable)
		}
		return
	}
	enableService(t, driver.NotificationEnabler.EnableNotifications)
	t.request(cx, driver.MountItem{Kind: driver.ItemNotificationPermission, On: ask}, func(ev driver.Event) {
		if done != nil {
			done(NotificationPermission(ev.Index))
		}
	})
}

// ShowNotification shows n, also while the app is in front, or schedules it for its At or Repeat, and answers done, when not nil, with whether the system took it: false without the permission, and for a scheduled one where Env.CanScheduleNotifications is false. It returns ErrNotification, calling no done, for n without an ID or a title, with a Repeat but no At, with an action without an ID or a title or with another's ID, or with a Sound.File that is not a path in the app's resources.
func (cx *Scope) ShowNotification(n Notification, done func(shown bool)) error {
	n.Icon = prepareNotificationImage(cx, n.Icon)
	n.Image = prepareNotificationImage(cx, n.Image)
	dn, err := n.driverNotification(cx.WallTime())
	if err != nil {
		return err
	}
	answer := func(shown bool) {
		if done != nil {
			done(shown)
		}
	}
	t := cx.tree()
	if t == nil || cx.denied(serviceNotifications, "") {
		answer(false)
		return nil
	}
	if !dn.At.IsZero() && !Untracked(cx, cx.Env().CanScheduleNotifications) {
		answer(false)
		return nil
	}
	enableService(t, driver.NotificationEnabler.EnableNotifications)
	t.request(cx, driver.MountItem{Kind: driver.ItemShowNotification, Payload: &dn},
		func(ev driver.Event) { answer(ev.Finished) })
	return nil
}

// prepareNotificationImage resolves src's density variants and drops it where the app's access rules block it, which shows the notification without it.
func prepareNotificationImage(cx *Scope, src ImageSource) ImageSource {
	if src.Pixels != nil && src.Pixels.Rect.Empty() {
		src.Pixels = nil
	}
	if src.Empty() {
		return ImageSource{}
	}
	prepared, err := PrepareImageSource(cx, src)
	if err != nil {
		return ImageSource{}
	}
	return prepared
}

// notificationImage is a copy of src for a platform, empty for pixels of no size.
func notificationImage(src ImageSource) ImageSource {
	if src.Pixels != nil && src.Pixels.Rect.Empty() {
		src.Pixels = nil
	}
	if src.Empty() {
		return ImageSource{}
	}
	return driver.CloneImageSource(src)
}

// driverNotification is n as the platforms show it at now, or ErrNotification for n without an ID or a title, with a Repeat but no At, with an action without an ID or a title or with another's ID, or with a Sound.File that is not a path in the app's resources.
func (n Notification) driverNotification(now time.Time) (driver.Notification, error) {
	if n.ID == "" || n.Title == "" || n.Repeat > NotificationWeekly || n.Repeat != NotificationOnce && n.At.IsZero() {
		return driver.Notification{}, ErrNotification
	}
	actions := make([]driver.NotificationAction, len(n.Actions))
	for i, a := range n.Actions {
		if a.ID == "" || a.Title == "" || slices.ContainsFunc(n.Actions[:i], func(o NotificationAction) bool { return o.ID == a.ID }) {
			return driver.Notification{}, ErrNotification
		}
		actions[i] = driver.NotificationAction(a)
	}
	if f := n.Sound.File; f != "" {
		if p, err := assetPath("asset:" + f); err != nil || p != f {
			return driver.Notification{}, ErrNotification
		}
	}
	if n.Channel.ID != "" && (!validNotificationChannelID(n.Channel.ID) || n.Channel.Name == "") {
		return driver.Notification{}, ErrNotification
	}
	dn := driver.Notification{ID: n.ID, Title: n.Title, Body: n.Body, Icon: notificationImage(n.Icon), Image: notificationImage(n.Image), Silent: n.Silent, Repeat: driver.NotificationRepeat(n.Repeat)}
	if n.Conversation != nil && n.Repeat == NotificationOnce && !n.At.After(now) {
		c := n.Conversation
		dn.Conversation = &driver.NotificationConversation{User: c.User, Title: c.Title, GroupID: c.GroupID, GroupTitle: c.GroupTitle}
		for _, m := range c.Messages {
			dn.Conversation.Messages = append(dn.Conversation.Messages, driver.NotificationMessage(m))
		}
	}
	if !n.Silent {
		dn.Sound = driver.NotificationSound(n.Sound)
		dn.Channel = driver.NotificationChannel(n.Channel)
	}
	if len(actions) > 0 {
		dn.Actions = actions
	}
	if n.Repeat != NotificationOnce {
		dn.At = nextRepeat(n.At, n.Repeat, now)
	} else if n.At.After(now) {
		dn.At = n.At
	}
	return dn, nil
}

func validNotificationChannelID(id string) bool {
	for i := range len(id) {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// nextRepeat is the first time after now that a notification repeated as r shows: at's clock reading in its location, on at's weekday for a weekly one.
func nextRepeat(at time.Time, r NotificationRepeat, now time.Time) time.Time {
	return driver.NextNotificationRepeat(at, driver.NotificationRepeat(r), now.In(at.Location()))
}

// CloseNotification removes the notification called id, if it still shows, or keeps it from showing if it is scheduled.
func (cx *Scope) CloseNotification(id string) {
	if t := cx.tree(); t != nil && id != "" && !cx.denied(serviceNotifications, "") {
		enableService(t, driver.NotificationEnabler.EnableNotifications)
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemCloseNotification, Value: id})
		t.changed = true
	}
}

// CloseNotifications removes every notification ShowNotification showed or scheduled, also those earlier runs left where the system keeps them: on macOS, iOS, watchOS, Windows and Android. Linux and the web reach only those this run showed or scheduled. It leaves the app's other notifications alone, such as Android's Live Updates and its foreground services', and the badge.
func (cx *Scope) CloseNotifications() {
	if t := cx.tree(); t != nil && !cx.denied(serviceNotifications, "") {
		enableService(t, driver.NotificationEnabler.EnableNotifications)
		// An empty Value, which CloseNotification never sends, means all.
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemCloseNotification})
		t.changed = true
	}
}

// SetBadge shows count on the app's icon, and 0 or less clears it: the Dock's on macOS, which needs the user to allow the app's badges once it checks or asks for the notification permission or shows a notification, the Home Screen's on iOS, which needs the notification permission, the taskbar button's on Windows, the launcher's on Linux where it follows Unity's LauncherEntry API, such as Ubuntu's dock, Plasma and Dash to Dock, and an installed web app's. Android has no count to set: launchers mark an app whose notifications show, and count goes with those shown after it. Elsewhere nothing happens.
func (cx *Scope) SetBadge(count int) {
	t := cx.tree()
	if t == nil || cx.denied(serviceNotifications, "") {
		return
	}
	enableService(t, driver.NotificationEnabler.EnableNotifications)
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemBadge, Count: uint32(min(max(count, 0), 1<<31-1))})
	t.changed = true
}

type notificationPressHandler struct {
	owner *Scope
	fn    func(id string)
}

// OnNotificationPress runs fn, while the current owner lives, with the ID of a notification the user pressed, which brings the app to the front. Presses that came before any handler, as the one that started the app, go to the first one registered. The choice of one of its actions goes to OnNotificationAction instead.
func (cx *Scope) OnNotificationPress(fn func(id string)) {
	if cx.denied(serviceNotifications, "") {
		return
	}
	if t := cx.tree(); t != nil {
		enableService(t, driver.NotificationEnabler.EnableNotifications)
	}
	rt := cx.rt
	h := &notificationPressHandler{owner: cx.current(), fn: fn}
	rt.notificationPresses = append(rt.notificationPresses, h)
	h.owner.addCleanup(func() {
		rt.notificationPresses = slices.DeleteFunc(rt.notificationPresses, func(o *notificationPressHandler) bool { return o == h })
	})
	if ids := rt.pressesPending; len(ids) > 0 {
		rt.pressesPending = nil
		// Not while the caller builds its view: the handler may well
		// change what it shows.
		h.owner.Post(func() {
			for _, id := range ids {
				h.fn(id)
			}
		})
	}
}

// notificationPressed hands the press of notification id to the
// handlers, or keeps it for the first one.
func (rt *runtime) notificationPressed(id string) {
	if len(rt.notificationPresses) == 0 {
		rt.pressesPending = append(rt.pressesPending, id)
		return
	}
	for _, h := range slices.Clone(rt.notificationPresses) {
		rt.tree.within(h.owner, func() { h.fn(id) })
	}
}

type notificationActionHandler struct {
	owner *Scope
	fn    func(NotificationResponse)
}

// OnNotificationAction runs fn, while the current owner lives, with the action of a notification (Notification.Actions) the user chose, and the reply typed into a reply action. Choices that came before any handler, as one that started the app, go to the first one registered. On Android a choice made while the app does not run reaches it as it next starts.
func (cx *Scope) OnNotificationAction(fn func(NotificationResponse)) {
	if cx.denied(serviceNotifications, "") {
		return
	}
	if t := cx.tree(); t != nil {
		enableService(t, driver.NotificationEnabler.EnableNotifications)
	}
	rt := cx.rt
	h := &notificationActionHandler{owner: cx.current(), fn: fn}
	rt.notificationActions = append(rt.notificationActions, h)
	h.owner.addCleanup(func() {
		rt.notificationActions = slices.DeleteFunc(rt.notificationActions, func(o *notificationActionHandler) bool { return o == h })
	})
	if rs := rt.actionsPending; len(rs) > 0 {
		rt.actionsPending = nil
		// Not while the caller builds its view: the handler may well change what it shows.
		h.owner.Post(func() {
			for _, r := range rs {
				h.fn(r)
			}
		})
	}
}

// notificationActed hands the choice of a notification's action to the handlers, or keeps it for the first one.
func (rt *runtime) notificationActed(r NotificationResponse) {
	if len(rt.notificationActions) == 0 {
		rt.actionsPending = append(rt.actionsPending, r)
		return
	}
	for _, h := range slices.Clone(rt.notificationActions) {
		rt.tree.within(h.owner, func() { h.fn(r) })
	}
}
