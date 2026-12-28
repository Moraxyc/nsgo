package android

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestNotificationConversationWire(t *testing.T) {
	n := driver.Notification{Actions: []driver.NotificationAction{{ID: "read", Title: "Read"}}}
	if got := notificationOptionsJSON(&n); got != notificationActionsJSON(n.Actions) {
		t.Fatalf("plain options = %s", got)
	}
	n.Conversation = &driver.NotificationConversation{User: "Me", GroupID: "inbox", GroupTitle: "Account", Title: "Chat"}
	for i := range 26 {
		n.Conversation.Messages = append(n.Conversation.Messages, driver.NotificationMessage{ID: strconv.Itoa(i), Sender: "Alice", Text: "Hello 世界", UnixMilli: int64(i)})
	}
	var got struct {
		Conversation driver.NotificationConversation
		Actions      []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(notificationOptionsJSON(&n)), &got); err != nil {
		t.Fatal(err)
	}
	m := got.Conversation.Messages
	if got.Conversation.GroupID != "inbox" || len(m) != 25 || m[0].ID != "1" || m[24] != n.Conversation.Messages[25] || len(got.Actions) != 1 || got.Actions[0].ID != "read" {
		t.Fatalf("options = %+v", got)
	}

	n.Channel = driver.NotificationChannel{ID: "mention", Name: "Mentions", High: true}
	var withChan struct {
		Conversation *driver.NotificationConversation
		Channel      driver.NotificationChannel
		Actions      []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(notificationOptionsJSON(&n)), &withChan); err != nil {
		t.Fatal(err)
	}
	if withChan.Conversation == nil || withChan.Channel != n.Channel || len(withChan.Actions) != 1 {
		t.Fatalf("conversation+channel options = %+v", withChan)
	}

	chanOnly := driver.Notification{Channel: driver.NotificationChannel{ID: "dm", Name: "Direct Messages", High: true}}
	var only struct {
		Conversation *driver.NotificationConversation
		Channel      driver.NotificationChannel
		Actions      []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(notificationOptionsJSON(&chanOnly)), &only); err != nil {
		t.Fatal(err)
	}
	if only.Conversation != nil || only.Channel != chanOnly.Channel || len(only.Actions) != 0 {
		t.Fatalf("channel-only options = %+v", only)
	}
}

func TestNotificationImageCapabilityAndProtocolSync(t *testing.T) {
	if notificationImageSupported(0, capNotificationImage) {
		t.Error("notificationImageSupported without capExtendedMessages = true, want false")
	}
	if notificationImageSupported(capExtendedMessages, 0) {
		t.Error("notificationImageSupported without capNotificationImage = true, want false")
	}
	if notificationImageSupported(capExtendedMessages, capFolderWrite) {
		t.Error("notificationImageSupported with only capFolderWrite = true, want false")
	}
	if !notificationImageSupported(capExtendedMessages, capFolderWrite|capNotificationImage) {
		t.Error("notificationImageSupported with capExtendedMessages and capNotificationImage = false, want true")
	}

	testhost.RequireSource(t)
	protoSrc, err := os.ReadFile("java/dev/oneo/nsgo/Protocol.java")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"static final int EXT_NOTIFICATION = 27;",
		"case EXT_NOTIFICATION:",
		"static final int CAP_NOTIFICATION_IMAGE = 2;",
	} {
		if !strings.Contains(string(protoSrc), want) {
			t.Errorf("Protocol.java missing %q", want)
		}
	}

	viewSrc, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Protocol.CAP_NOTIFICATION_IMAGE",
		"case Protocol.EXT_NOTIFICATION:",
	} {
		if !strings.Contains(string(viewSrc), want) {
			t.Errorf("NsgoView.java missing %q", want)
		}
	}

	notifSrc, err := os.ReadFile("java/dev/oneo/nsgo/Notifications.java")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"b.setLargeIcon(largeIcon)", "new Notification.BigPictureStyle()"} {
		if !strings.Contains(string(notifSrc), want) {
			t.Errorf("Notifications.java missing %q", want)
		}
	}
}

func TestWriteNotificationExtendedAndEncodeImage(t *testing.T) {
	pix := image.NewRGBA(image.Rect(0, 0, 2, 2))
	pix.SetRGBA(0, 0, color.RGBA{R: 255, G: 128, B: 64, A: 255})
	imgBytes := encodeNotificationImage(context.Background(), driver.ImageSource{Pixels: pix})
	if len(imgBytes) == 0 || driver.SniffImage(imgBytes) != "image/png" {
		t.Fatalf("encodeNotificationImage(Pixels) = %d bytes (%q), want PNG", len(imgBytes), driver.SniffImage(imgBytes))
	}

	at := time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)
	n := driver.Notification{
		ID:     "chat:7",
		Title:  "Ada",
		Body:   "Hi there",
		Silent: true,
		At:     at,
		Repeat: driver.NotificationDaily,
		Sound:  driver.NotificationSound{File: "sounds/ping.ogg"},
		Actions: []driver.NotificationAction{
			{ID: "reply", Title: "Reply", Reply: true, ReplyPlaceholder: "Message"},
		},
	}
	var w writer
	picture := []byte{0xff, 0xd8, 0xff, 1, 2, 3}
	writeNotificationExtended(&w, 42, 9, n, imgBytes, picture)

	r := reader{buf: w.buf}
	if got := r.u32(); got != 42 {
		t.Errorf("surfaceID = %d, want 42", got)
	}
	if got := r.u32(); got != 9 {
		t.Errorf("count = %d, want 9", got)
	}
	if got := r.str(); got != "chat:7" {
		t.Errorf("id = %q, want chat:7", got)
	}
	if got := r.str(); got != "Ada" {
		t.Errorf("title = %q, want Ada", got)
	}
	if got := r.str(); got != "Hi there" {
		t.Errorf("body = %q, want Hi there", got)
	}
	if got := r.byte(); got != 1 {
		t.Errorf("silent = %d, want 1", got)
	}
	if got := int64(r.u64()); got != at.UnixMilli() {
		t.Errorf("at = %d, want %d", got, at.UnixMilli())
	}
	if got := r.byte(); got != byte(driver.NotificationDaily) {
		t.Errorf("repeat = %d, want %d", got, driver.NotificationDaily)
	}
	if got := r.str(); !strings.Contains(got, `"reply"`) {
		t.Errorf("actions = %q, want reply action JSON", got)
	}
	if got := r.str(); got != "sounds/ping.ogg" {
		t.Errorf("sound = %q, want sounds/ping.ogg", got)
	}
	for _, want := range [][]byte{imgBytes, picture} {
		n := int(r.u32())
		if n != len(want) || n > len(r.buf) || !bytes.Equal(r.buf[:n], want) {
			t.Fatalf("payload len=%d, want %d bytes %x", n, len(want), want[:min(len(want), 4)])
		}
		r.buf = r.buf[n:]
	}
	if len(r.buf) != 0 {
		t.Errorf("trailing bytes = %d, want 0", len(r.buf))
	}
}
