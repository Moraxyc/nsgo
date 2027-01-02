package android

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

func TestSaveVideoJavaWiring(t *testing.T) {
	testhost.RequireSource(t)

	proto, err := os.ReadFile("java/dev/oneo/nsgo/Protocol.java")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`static final int ITEM_SAVE_VIDEO = (\d+);`).FindStringSubmatch(string(proto))
	if m == nil || m[1] != strconv.Itoa(int(driver.ItemSaveVideo)) {
		t.Fatalf("Protocol.java ITEM_SAVE_VIDEO = %v, want %d", m, driver.ItemSaveVideo)
	}

	view, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"case Protocol.ITEM_SAVE_VIDEO:",
		"Services.saveVideo(appContext, from, name, mime)",
		`"video library access denied"`,
	} {
		if !strings.Contains(string(view), want) {
			t.Errorf("NsgoView.java missing %s", want)
		}
	}

	services, err := os.ReadFile("java/dev/oneo/nsgo/Services.java")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"static Uri saveVideo(Context context, String from, String name, String mime)",
		"MediaStore.Video.Media.EXTERNAL_CONTENT_URI",
		"Environment.DIRECTORY_MOVIES",
		"MediaStore.Video.Media.IS_PENDING",
		"openSaveInput(resolver, from)",
		`from.startsWith("content://")`,
		"resolver.openInputStream(source)",
	} {
		if !strings.Contains(string(services), want) {
			t.Errorf("Services.java missing %s", want)
		}
	}
}
