package apk

import (
	"bytes"
	"testing"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

// TestEncodeManifestFileTypes checks the filter documents open the launcher activity by, which takes content URIs alone and no links.
func TestEncodeManifestFileTypes(t *testing.T) {
	manifest := Manifest{Package: "dev.oneo.nsgo.test", FileTypes: []string{"application/pdf", "application/octet-stream"}}
	data, err := EncodeManifest(androidruntime.Manifest, manifest)
	if err != nil {
		t.Fatal(err)
	}
	activity := decodeXML(t, data).root.child(t, "application").child(t, "activity")
	if len(activity.kids) != 2 {
		t.Fatalf("activity has %d filters, want launcher and documents", len(activity.kids))
	}
	filter := activity.kids[1]
	want := []struct{ tag, attr, value string }{
		{"action", "name", "android.intent.action.VIEW"},
		{"category", "name", "android.intent.category.DEFAULT"},
		{"data", "scheme", "content"},
		{"data", "mimeType", "application/pdf"},
		{"data", "mimeType", "application/octet-stream"},
	}
	if filter.name != "intent-filter" || len(filter.kids) != len(want) {
		t.Fatalf("bad document filter: %+v", filter)
	}
	for i, w := range want {
		if kid := filter.kids[i]; kid.name != w.tag || kid.string(t, w.attr) != w.value {
			t.Errorf("document filter child %d = %+v, want %+v", i, kid, w)
		}
	}
	root, err := appManifest(androidruntime.Manifest, manifest)
	if err != nil {
		t.Fatal(err)
	}
	proto, err := protoElement(root, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(proto, []byte("application/pdf")) {
		t.Error("the App Bundle manifest lacks the document type")
	}
}
