package core_test

import (
	"bytes"
	"errors"
	"image"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNotificationsAskShowCloseAndReportPresses(t *testing.T) {
	var scope *core.Scope
	var asked []core.NotificationPermission
	var shown []bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	answer := func(p core.NotificationPermission) { asked = append(asked, p) }
	show := func(n core.Notification) {
		if err := scope.ShowNotification(n, func(ok bool) { shown = append(shown, ok) }); err != nil {
			t.Fatal(err)
		}
	}

	show(core.Notification{ID: "early", Title: "Too early"})
	scope.NotificationPermission(answer)
	scope.RequestNotificationPermission(answer)
	scope.NotificationPermission(answer)
	app.Settle()
	if want := []core.NotificationPermission{core.NotificationsNotAsked, core.NotificationsGranted, core.NotificationsGranted}; !slices.Equal(asked, want) {
		t.Errorf("permissions %v, want %v", asked, want)
	}
	show(core.Notification{ID: "chat:1", Title: "Ada", Body: "Hi"})
	show(core.Notification{ID: "chat:2", Title: "Bo", Silent: true})
	show(core.Notification{ID: "chat:1", Title: "Ada", Body: "Hi again"})
	scope.CloseNotification("chat:2")
	scope.SetBadge(3)
	app.Settle()
	if !slices.Equal(shown, []bool{false, true, true, true}) {
		t.Errorf("shown %v", shown)
	}
	if len(app.Notifications) != 1 || app.Notifications[0].Body != "Hi again" || app.Badge != 3 {
		t.Errorf("notifications %+v, badge %d", app.Notifications, app.Badge)
	}
	if err := scope.ShowNotification(core.Notification{ID: "x"}, nil); !errors.Is(err, core.ErrNotification) {
		t.Errorf("a notification without a title: %v", err)
	}

	// A press before any handler waits for the first.
	app.PressNotification("chat:1")
	var pressed []string
	scope.OnNotificationPress(func(id string) { pressed = append(pressed, id) })
	app.Settle()
	show(core.Notification{ID: "chat:3", Title: "Cy"})
	app.Settle()
	app.PressNotification("chat:3")
	if !slices.Equal(pressed, []string{"chat:1", "chat:3"}) {
		t.Errorf("pressed %v", pressed)
	}

	// An empty ID names no notification, and closing all presses none.
	show(core.Notification{ID: "chat:4", Title: "Dee"})
	show(core.Notification{ID: "chat:5", Title: "Eli"})
	scope.CloseNotification("")
	app.Settle()
	if len(app.Notifications) != 2 {
		t.Fatalf("CloseNotification(\"\") left %+v", app.Notifications)
	}
	scope.CloseNotifications()
	scope.SetBadge(2)
	app.Settle()
	if len(app.Notifications) != 0 || app.Badge != 2 {
		t.Errorf("after CloseNotifications: notifications %+v, badge %d", app.Notifications, app.Badge)
	}
	if !slices.Equal(pressed, []string{"chat:1", "chat:3"}) {
		t.Errorf("closing all pressed %v", pressed)
	}
}

func TestCloseNotificationsHeldToAccess(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	scope.RequestNotificationPermission(nil)
	app.Settle()
	for _, id := range []string{"a", "b"} {
		if err := scope.ShowNotification(core.Notification{ID: id, Title: id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	refused := scope.Child()
	refused.ProvideAccess(denyAll{})
	refused.CloseNotifications()
	app.Settle()
	if len(app.Notifications) != 2 {
		t.Errorf("refused code closed notifications: %+v", app.Notifications)
	}
}

func TestNotificationsHeldToAccess(t *testing.T) {
	var got core.NotificationPermission
	var shown = true
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.ProvideAccess(denyAll{})
		cx.RequestNotificationPermission(func(p core.NotificationPermission) { got = p })
		_ = cx.ShowNotification(core.Notification{ID: "a", Title: "A"}, func(ok bool) { shown = ok })
		cx.SetBadge(2)
		return core.View{}
	})
	app.Settle()
	if got != core.NotificationsUnavailable || shown || app.Badge != 0 {
		t.Errorf("refused code: permission %v, shown %v, badge %d", got, shown, app.Badge)
	}
}

// TestTaskProgressClampsAndClears checks what nsgotest records; TestTaskProgressRepeatsWhatAnotherTreeChanged checks which repeats are sent.
func TestTaskProgressClampsAndClears(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	scope.SetTaskProgress(core.TaskProgress{State: core.TaskProgressNormal, Value: 2})
	app.Settle()
	if got := app.TaskProgress; got.State != core.TaskProgressNormal || got.Value != 1 {
		t.Errorf("progress = %+v, want normal 1", got)
	}
	scope.SetTaskProgress(core.TaskProgress{State: core.TaskProgressIndeterminate, Value: .8})
	app.Settle()
	if got := app.TaskProgress; got != (core.TaskProgress{State: core.TaskProgressIndeterminate}) {
		t.Errorf("indeterminate progress = %+v, want no value", got)
	}
	scope.SetTaskProgress(core.TaskProgress{})
	app.Settle()
	if got := app.TaskProgress; got != (core.TaskProgress{}) {
		t.Errorf("cleared progress = %+v", got)
	}
}

func TestTaskProgressRejectsNaN(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	scope.SetTaskProgress(core.TaskProgress{State: core.TaskProgressNormal, Value: math.NaN()})
	app.Settle()
	if got := app.TaskProgress.Value; got != 0 {
		t.Errorf("NaN progress = %g, want 0", got)
	}
}

type denyAll struct{}

func (denyAll) Allows(core.AccessRequest) bool { return false }
func (denyAll) WebHosts() []string             { return nil }

func TestScheduledNotificationsShowAsTheClockReachesThem(t *testing.T) {
	var scope *core.Scope
	var shown []bool
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, nsgotest.Environment(core.Environment{ScheduledNotifications: true}))
	app.NotificationPermission = core.NotificationsGranted
	show := func(n core.Notification) {
		if err := scope.ShowNotification(n, func(ok bool) { shown = append(shown, ok) }); err != nil {
			t.Fatal(err)
		}
	}
	now := scope.WallTime()
	show(core.Notification{ID: "review", Title: "Review", At: now.Add(2 * time.Minute)})
	show(core.Notification{ID: "gone", Title: "Gone", At: now.Add(time.Minute)})
	// Showing it again replaces the pending one: it moves.
	show(core.Notification{ID: "review", Title: "Review", Body: "5 cards", At: now.Add(time.Minute)})
	show(core.Notification{ID: "past", Title: "Past", At: now.Add(-time.Minute)})
	scope.CloseNotification("gone")
	app.Settle()
	if !slices.Equal(shown, []bool{true, true, true, true}) {
		t.Errorf("shown %v", shown)
	}
	if len(app.Notifications) != 1 || app.Notifications[0].ID != "past" {
		t.Errorf("a past one shows at once: %+v", app.Notifications)
	}
	if len(app.PendingNotifications) != 1 || app.PendingNotifications[0].Body != "5 cards" {
		t.Fatalf("pending %+v", app.PendingNotifications)
	}
	app.FastForward(59 * time.Second)
	if len(app.Notifications) != 1 {
		t.Errorf("shown early: %+v", app.Notifications)
	}
	app.FastForward(time.Second)
	if len(app.Notifications) != 2 || app.Notifications[1].ID != "review" || len(app.PendingNotifications) != 0 {
		t.Errorf("at its time: shown %+v, pending %+v", app.Notifications, app.PendingNotifications)
	}
	var pressed []string
	scope.OnNotificationPress(func(id string) { pressed = append(pressed, id) })
	app.PressNotification("review")
	if !slices.Equal(pressed, []string{"review"}) {
		t.Errorf("pressed %v", pressed)
	}

	// A daily one shows first at At's time of day after now, then each day.
	nine := time.Date(2020, 3, 4, 9, 0, 0, 0, time.UTC)
	show(core.Notification{ID: "daily", Title: "Daily", At: nine, Repeat: core.NotificationDaily})
	app.Settle()
	if got, want := app.PendingNotifications[0].At, time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("daily first at %v, want %v", got, want)
	}
	daily := func() bool {
		return slices.ContainsFunc(app.Notifications, func(n core.Notification) bool { return n.ID == "daily" })
	}
	app.FastForward(9 * time.Hour)
	if !daily() {
		t.Errorf("no daily one at nine: %+v", app.Notifications)
	}
	app.Notifications = nil
	app.FastForward(24 * time.Hour)
	if !daily() || len(app.PendingNotifications) != 1 {
		t.Errorf("the next day: shown %+v, pending %+v", app.Notifications, app.PendingNotifications)
	}
	scope.CloseNotification("daily")
	app.Settle()
	if len(app.PendingNotifications) != 0 {
		t.Errorf("closed, still pending: %+v", app.PendingNotifications)
	}

	// Weekly: on At's weekday, a Wednesday.
	show(core.Notification{ID: "weekly", Title: "Weekly", At: nine, Repeat: core.NotificationWeekly})
	app.Settle()
	if at := app.PendingNotifications[0].At; at.Weekday() != time.Wednesday || at.Hour() != 9 || !at.After(scope.WallTime()) {
		t.Errorf("weekly first at %v", at)
	}
	if err := scope.ShowNotification(core.Notification{ID: "x", Title: "X", Repeat: core.NotificationDaily}, nil); !errors.Is(err, core.ErrNotification) {
		t.Errorf("a repeat without At: %v", err)
	}
}

func TestScheduledNotificationsUnavailable(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	app.NotificationPermission = core.NotificationsGranted
	shown := true
	_ = scope.ShowNotification(core.Notification{ID: "later", Title: "Later", At: scope.WallTime().Add(time.Hour)}, func(ok bool) { shown = ok })
	app.Settle()
	if scope.Env().CanScheduleNotifications() || shown || len(app.PendingNotifications) != 0 {
		t.Errorf("unscheduled platform: can %v, shown %v, pending %+v", scope.Env().CanScheduleNotifications(), shown, app.PendingNotifications)
	}
}

func TestNotificationActionsReachTheirHandlers(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	scope.RequestNotificationPermission(nil)
	app.Settle()
	actions := []core.NotificationAction{
		{ID: "allow", Title: "Allow once"},
		{ID: "deny", Title: "Deny", Destructive: true},
		{ID: "reply", Title: "Reply", Reply: true, ReplyPlaceholder: "Message"},
	}
	show := func(id string) {
		if err := scope.ShowNotification(core.Notification{ID: id, Title: "Run a command?", Actions: actions}, nil); err != nil {
			t.Fatal(err)
		}
		app.Settle()
	}
	for _, bad := range [][]core.NotificationAction{{{ID: "a"}}, {{Title: "A"}}, {{ID: "a", Title: "A"}, {ID: "a", Title: "B"}}} {
		if err := scope.ShowNotification(core.Notification{ID: "x", Title: "X", Actions: bad}, nil); !errors.Is(err, core.ErrNotification) {
			t.Errorf("actions %+v: %v", bad, err)
		}
	}

	show("tool:1")
	if len(app.Notifications) != 1 || !slices.Equal(app.Notifications[0].Actions, actions) {
		t.Fatalf("notifications %+v", app.Notifications)
	}
	// A choice before any handler waits for the first, and never reaches the press handlers.
	app.ChooseNotificationAction("tool:1", "deny", "")
	var got []core.NotificationResponse
	var pressed []string
	scope.OnNotificationPress(func(id string) { pressed = append(pressed, id) })
	scope.OnNotificationAction(func(r core.NotificationResponse) { got = append(got, r) })
	app.Settle()
	show("tool:2")
	app.ChooseNotificationAction("tool:2", "reply", "only in ./src")
	want := []core.NotificationResponse{{NotificationID: "tool:1", ActionID: "deny"}, {NotificationID: "tool:2", ActionID: "reply", Text: "only in ./src"}}
	if !slices.Equal(got, want) || len(pressed) != 0 || len(app.Notifications) != 0 {
		t.Errorf("responses %+v, presses %v, notifications %+v", got, pressed, app.Notifications)
	}
}

func TestNotificationConversationCopiesMessages(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	scope.RequestNotificationPermission(nil)
	app.Settle()
	chat := &core.NotificationConversation{GroupID: "inbox", Messages: []core.NotificationMessage{{ID: "1", Text: "one"}}}
	if err := scope.ShowNotification(core.Notification{ID: "room", Title: "Chat", Body: "one", Conversation: chat}, nil); err != nil {
		t.Fatal(err)
	}
	chat.GroupID = "other"
	chat.Messages[0].Text = "two"
	app.Settle()
	got := app.Notifications[0].Conversation
	if got == nil || got.GroupID != "inbox" || len(got.Messages) != 1 || got.Messages[0].Text != "one" {
		t.Fatalf("conversation = %+v", got)
	}
}

func TestNotificationChannelIsRecordedValidatedAndSilentWins(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	scope.RequestNotificationPermission(nil)
	app.Settle()

	dm := core.NotificationChannel{ID: "dm", Name: "Direct Messages", High: true}
	if err := scope.ShowNotification(core.Notification{ID: "a", Title: "Alice", Channel: dm}, nil); err != nil {
		t.Fatal(err)
	}
	if err := scope.ShowNotification(core.Notification{ID: "b", Title: "Bob", Silent: true, Channel: dm}, nil); err != nil {
		t.Fatal(err)
	}
	app.Settle()
	if len(app.Notifications) != 2 || app.Notifications[0].Channel != dm || app.Notifications[1].Channel != (core.NotificationChannel{}) {
		t.Fatalf("channels = %+v, %+v", app.Notifications[0].Channel, app.Notifications[1].Channel)
	}
	for _, bad := range []core.NotificationChannel{
		{ID: "dm"},
		{ID: "bad/id", Name: "Bad"},
		{ID: "bad id", Name: "Bad"},
	} {
		if err := scope.ShowNotification(core.Notification{ID: "x", Title: "X", Channel: bad}, nil); !errors.Is(err, core.ErrNotification) {
			t.Errorf("ShowNotification(Channel=%+v) = %v, want ErrNotification", bad, err)
		}
	}
}

func TestNotificationSoundIsRecordedAndSilentWins(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	scope.RequestNotificationPermission(nil)
	app.Settle()
	approval := core.NotificationSound{File: "sounds/approval.caf", Name: "Notification.Reminder"}
	for _, n := range []core.Notification{
		{ID: "approval", Title: "Approval needed", Sound: approval},
		{ID: "quiet", Title: "Done", Silent: true, Sound: approval},
	} {
		if err := scope.ShowNotification(n, nil); err != nil {
			t.Fatal(err)
		}
	}
	app.Settle()
	if len(app.Notifications) != 2 || app.Notifications[0].Sound != approval || app.Notifications[1].Sound != (core.NotificationSound{}) {
		t.Errorf("notifications %+v", app.Notifications)
	}
	for _, file := range []string{"../approval.caf", "/sounds/a.caf", `sounds\a.caf`, "sounds/a.caf?x", "."} {
		if err := scope.ShowNotification(core.Notification{ID: "x", Title: "X", Sound: core.NotificationSound{File: file}}, nil); !errors.Is(err, core.ErrNotification) {
			t.Errorf("sound file %q: %v", file, err)
		}
	}
}

type notificationsOnlyAccess struct{}

func (notificationsOnlyAccess) Allows(req core.AccessRequest) bool {
	return req.Permission == core.AccessNotifications
}
func (notificationsOnlyAccess) WebHosts() []string { return nil }

func TestNotificationIconAndImageAreRecordedCopiedAndGated(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, nsgotest.Environment(core.Environment{
		PixelRatio:             2,
		ScheduledNotifications: true,
		NotificationIcon:       true,
		NotificationImage:      true,
	}))
	if !scope.Env().CanNotificationIcon() || !scope.Env().CanNotificationImage() {
		t.Fatal("CanNotificationIcon() or CanNotificationImage() = false, want true")
	}
	scope.RequestNotificationPermission(nil)
	app.Settle()

	// Asset URI resolves density variants for the surface pixel ratio.
	assetSrc := core.ImageSource{URI: "asset:/avatars/ada.png", Scales: core.ScalesOf(1, 2)}
	if err := scope.ShowNotification(core.Notification{ID: "uri", Title: "Ada", Icon: assetSrc}, nil); err != nil {
		t.Fatal(err)
	}

	// Encoded bytes are defensively copied before ShowNotification returns.
	data := []byte{0x89, 'P', 'N', 'G', 1, 2, 3}
	if err := scope.ShowNotification(core.Notification{ID: "data", Title: "Bytes", Image: core.ImageSource{Data: data}}, nil); err != nil {
		t.Fatal(err)
	}
	data[4] = 99

	// Pixels are defensively copied before ShowNotification returns.
	pix := image.NewRGBA(image.Rect(0, 0, 2, 2))
	pix.Pix[0], pix.Pix[1], pix.Pix[2], pix.Pix[3] = 200, 100, 50, 255
	if err := scope.ShowNotification(core.Notification{ID: "pix", Title: "Pixels", Icon: core.ImageSource{Pixels: pix}}, nil); err != nil {
		t.Fatal(err)
	}
	pix.Pix[0] = 1

	// Empty pixel buffer is normalized to an empty ImageSource.
	emptyPix := image.NewRGBA(image.Rect(0, 0, 0, 0))
	if err := scope.ShowNotification(core.Notification{ID: "empty", Title: "Empty", Image: core.ImageSource{Pixels: emptyPix}}, nil); err != nil {
		t.Fatal(err)
	}

	// Scheduled notifications keep their Icon and Image through delivery.
	due := scope.WallTime().Add(time.Minute)
	if err := scope.ShowNotification(core.Notification{ID: "sched", Title: "Later", Icon: core.Src("asset:/sender.png"), Image: core.Src("asset:/later.png"), At: due}, nil); err != nil {
		t.Fatal(err)
	}

	// Restricted scope with AccessNotifications but no AccessNetwork drops blocked image URLs while still showing the notification.
	restricted := scope.Child()
	restricted.ProvideAccess(notificationsOnlyAccess{})
	if err := restricted.ShowNotification(core.Notification{ID: "gated", Title: "Gated", Icon: core.Src("https://blocked.example/avatar.png"), Image: core.Src("https://blocked.example/photo.png")}, nil); err != nil {
		t.Fatal(err)
	}

	app.Settle()
	if len(app.Notifications) != 5 {
		t.Fatalf("got %d notifications, want 5: %+v", len(app.Notifications), app.Notifications)
	}
	if got := app.Notifications[0].Icon.URI; got != "asset:/avatars/ada@2x.png" {
		t.Errorf("asset URI = %q, want asset:/avatars/ada@2x.png", got)
	}
	if got := app.Notifications[1].Image.Data; !bytes.Equal(got, []byte{0x89, 'P', 'N', 'G', 1, 2, 3}) {
		t.Errorf("data = %v, want unmutated copy", got)
	}
	if got := app.Notifications[2].Icon.Pixels; got == nil || got.Pix[0] != 200 || got.Pix[3] != 255 {
		t.Errorf("pixels = %+v, want unmutated copy with R=200 A=255", got)
	}
	if !app.Notifications[3].Image.Empty() {
		t.Errorf("empty pixels left non-empty image: %+v", app.Notifications[3].Image)
	}
	if g := app.Notifications[4]; !g.Icon.Empty() || !g.Image.Empty() {
		t.Errorf("blocked URIs left icon %+v, image %+v", g.Icon, g.Image)
	}
	if len(app.PendingNotifications) != 1 || app.PendingNotifications[0].Icon.URI != "asset:/sender.png" || app.PendingNotifications[0].Image.URI != "asset:/later.png" {
		t.Fatalf("pending = %+v", app.PendingNotifications)
	}
	app.FastForward(time.Minute)
	if len(app.Notifications) != 6 || app.Notifications[5].ID != "sched" || app.Notifications[5].Icon.URI != "asset:/sender.png" || app.Notifications[5].Image.URI != "asset:/later.png" {
		t.Errorf("delivered scheduled = %+v", app.Notifications)
	}
}
