package apk

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

// TestAppManifestBytes holds an NSGo app's manifest, in its APK and its App Bundle, to the bytes it had before templates without NSGo's runtime could be packed. When a change to the runtime's manifest or to its encoding is meant, record the new sums.
func TestAppManifestBytes(t *testing.T) {
	for _, tt := range []struct {
		name           string
		manifest       Manifest
		apk, appBundle string
	}{
		{"plain", Manifest{Package: "dev.oneo.nsgo.test", Label: "Test", VersionName: "1.2.3", VersionCode: 10203}, "09cf8aae51edcb272c7df068f6a93374ea06fee395738e29536c9f8c24e0b9b3", "f00fe74ac9c9cdb55d28b3aa55402152af487d2fc9139223ffbb9cad4033fd6d"},
		{"services", Manifest{
			Package: "dev.oneo.nsgo.test", Label: "Test", VersionName: "1.2.3", VersionCode: 10203,
			URLSchemes: []string{"test"}, Motion: true, BackgroundRefresh: true, Overlay: true,
			Libraries: []string{"androidx.window.extensions"},
		}, "5646625acf3d428dd5cf58bce7d9de87cf39d2ae77f9336c89cada2ae22d098b", "cff68984187060124fabb14ef182969d90784888d4eac27cfd164d3ba61e34df"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			binary, err := EncodeManifest(androidruntime.Manifest, tt.manifest)
			if err != nil {
				t.Fatal(err)
			}
			root, err := appManifest(androidruntime.Manifest, tt.manifest)
			if err != nil {
				t.Fatal(err)
			}
			proto, err := protoElement(root, true, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range []struct {
				kind string
				data []byte
				want string
			}{{"APK", binary, tt.apk}, {"App Bundle", proto, tt.appBundle}} {
				sum := sha256.Sum256(f.data)
				if got := hex.EncodeToString(sum[:]); got != f.want {
					t.Errorf("the %s's manifest changed: sha256 %s, want %s", f.kind, got, f.want)
				}
			}
		})
	}
}

// handWritten is the manifest of an app of its own Java, without NSGo's runtime, whose alias offers it as the home screen once switched on.
const handWritten = `<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="dev.example.plain">
    <uses-sdk android:minSdkVersion="28" android:targetSdkVersion="35" />
    <application android:label="Plain">
        <activity android:name=".Main" android:exported="true">
            <intent-filter>
                <action android:name="android.intent.action.MAIN" />
                <category android:name="android.intent.category.LAUNCHER" />
            </intent-filter>
        </activity>
        <activity-alias android:name=".Home" android:targetActivity=".Main" android:enabled="false" android:exported="true">
            <intent-filter>
                <action android:name="android.intent.action.MAIN" />
                <category android:name="android.intent.category.HOME" />
                <category android:name="android.intent.category.DEFAULT" />
            </intent-filter>
        </activity-alias>
        <provider android:name=".Files" android:authorities="dev.example.files" android:exported="false" />
        <provider android:name=".More" android:exported="false" />
    </application>
</manifest>`

// TestManifestWithoutRuntime packs a manifest that names none of NSGo's classes: its alias is encoded, no receiver of NSGo's joins it, and the authority it sets stays.
func TestManifestWithoutRuntime(t *testing.T) {
	m := Manifest{Package: "dev.example.plain", Label: "Plain", VersionName: "1.0", VersionCode: 1}
	data, err := EncodeManifest([]byte(handWritten), m)
	if err != nil {
		t.Fatal(err)
	}
	app := decodeXML(t, data).root.child(t, "application")
	alias := app.child(t, "activity-alias")
	if attr := alias.attr(t, "targetActivity"); attr.id != 0x01010202 || alias.string(t, "targetActivity") != ".Main" {
		t.Errorf("targetActivity = %#x %q, want 0x01010202 .Main", attr.id, alias.string(t, "targetActivity"))
	}
	if alias.value(t, "enabled") != 0 {
		t.Error("the alias is not switched off")
	}
	authorities := map[string]string{}
	for _, kid := range app.kids {
		switch kid.name {
		case "receiver":
			t.Errorf("an app without NSGo's runtime declares %s", kid.string(t, "name"))
		case "provider":
			authorities[kid.string(t, "name")] = kid.string(t, "authorities")
		}
	}
	if authorities[".Files"] != "dev.example.files" || authorities[".More"] != "dev.example.plain.nsgo.files" {
		t.Errorf("authorities = %q, want the one set and the package's where none is", authorities)
	}

	root, err := appManifest([]byte(handWritten), m)
	if err != nil {
		t.Fatal(err)
	}
	proto, err := protoElement(root, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(proto); !strings.Contains(text, "targetActivity") || strings.Contains(text, "dev.oneo.nsgo.") {
		t.Error("the App Bundle's manifest lacks targetActivity or names a class of NSGo's")
	}
}
