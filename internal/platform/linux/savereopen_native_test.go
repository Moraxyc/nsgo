//go:build linux && !android

package linux

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/core"
)

// The portal's save dialog closes as it answers, so a destination the app
// refuses opens it again, and cancelling that answers with the refusal (#5666).
func TestPortalSaveAsksAgainAfterARefusal(t *testing.T) {
	if testing.Short() {
		t.Skip("opens a GTK window")
	}
	// Without GTK's schemas the save asks the portal itself, as in an app's own GTK.
	if !onPrivateBus(t, "XDG_DATA_DIRS="+t.TempDir()) {
		return
	}
	const xml = `<node><interface name="org.freedesktop.portal.FileChooser">
		<method name="SaveFile"><arg type="s" direction="in"/><arg type="s" direction="in"/><arg type="a{sv}" direction="in"/><arg type="o" direction="out"/></method>
	</interface></node>`
	type request struct{ title, name, client, path string }
	requests := make(chan request, 4)
	scopes := make(chan *core.Scope, 1)
	w := startTestWindow(t, func(cx *core.Scope) core.Node {
		scopes <- cx
		return core.Text{Content: "Save"}
	}, Options{Title: "Save", Width: 200, Height: 100})
	cx := <-scopes
	var bus uintptr
	owned := make(chan struct{}, 1)
	w.onLoop(t, func() {
		trayBind()
		bindFileChoicePortal()
		bus = sessionBus()
		info := gDBusNodeInfoNewForXML(cstr(xml), nil)
		vtable := &gDBusInterfaceVTable{MethodCall: purego.NewCallback(func(conn, sender, path, iface, method, params, invocation, data uintptr) {
			options := gVariantGetChildValue(params, 2)
			defer gVariantUnref(options)
			r := request{title: portalTupleText(params, 1), name: portalLookupText(options, "current_name"), client: goString(sender)}
			r.path = portalRequestPathForSender(r.client, portalLookupText(options, "handle_token"))
			reply := gVariantNewObjectPath(cstr(r.path))
			gDBusMethodInvocationReturnValue(invocation, gVariantNewTuple(&reply, 1))
			requests <- r
		})}
		if gDBusConnectionRegisterObject(bus, cstr(globalShortcutPath), gDBusNodeInfoLookupInterface(info, cstr(fileChooserPortalIface)), vtable, 0, 0, nil) == 0 {
			t.Error("could not register the test portal")
		}
		gBusOwnNameOnConnection(bus, cstr(globalShortcutName), 0, purego.NewCallback(func(conn, name, data uintptr) { owned <- struct{}{} }), 0, 0, 0)
	})
	<-owned
	next := func() request {
		t.Helper()
		select {
		case r := <-requests:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("no save dialog opened")
			return request{}
		}
	}
	respond := func(r request, answer string) {
		w.onLoop(t, func() {
			if gDBusConnectionEmitSignal(bus, cstr(r.client), cstr(r.path), cstr(globalRequestIface), cstr("Response"), portalVariant("(ua{sv})", answer), nil) == 0 {
				t.Error("could not answer the save dialog")
			}
		})
	}
	choose := func(r request, path string) {
		respond(r, "(uint32 0, {'uris': <['file://"+path+"']>})")
	}
	dir := t.TempDir()
	refused, allowed := filepath.Join(dir, "reserved.txt"), filepath.Join(dir, "copy.txt")
	refusal := errors.New("The app reserves this destination.")
	status := make(chan string, 1)
	save := func() {
		cx.Post(func() {
			cx.SaveFile(core.SaveOptions{Title: "Export", Name: "first.txt", Data: []byte("x"), Accept: func(path string) error {
				if path == refused {
					return refusal
				}
				return nil
			}}, func(saved bool, path string, err error) {
				status <- fmt.Sprintf("%v %q %v %v", saved, path, err, errors.Is(err, refusal))
			})
		})
	}
	result := func() string {
		t.Helper()
		select {
		case s := <-status:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("the save did not answer")
			return ""
		}
	}
	save()
	first := next()
	if first.title != "Export" || first.name != "first.txt" {
		t.Fatalf("the first dialog shows %+v", first)
	}
	choose(first, refused)
	second := next()
	if second.title != refusal.Error() || second.name != "reserved.txt" {
		t.Fatalf("the dialog after the refusal shows %+v", second)
	}
	choose(second, allowed)
	if got, want := result(), fmt.Sprintf("true %q <nil> false", allowed); got != want {
		t.Fatalf("the save answered %s, want %s", got, want)
	}
	if _, err := os.Stat(refused); !os.IsNotExist(err) {
		t.Fatalf("the refused destination was touched: %v", err)
	}

	save()
	choose(next(), refused)
	respond(next(), "(uint32 1, @a{sv} {})")
	if got, want := result(), fmt.Sprintf("false %q %v true", refused, refusal); got != want {
		t.Fatalf("cancelling after the refusal answered %s, want %s", got, want)
	}
}
