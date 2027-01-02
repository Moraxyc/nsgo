//go:build windows

package windows

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/engine"
)

// deliveryWait bounds how long a handoff may take. The owner's goroutine reads the message as soon as it is in the pipe, so this is far longer than delivery needs on a loaded runner, yet a lost message still fails the test in seconds rather than at the binary's timeout.
const deliveryWait = 30 * time.Second

// TestInstanceHandsOffByKey keeps the default instance and two keyed ones running together; a later launch must send its files and links to the owner of its own key, even while the other owners run.
func TestInstanceHandsOffByKey(t *testing.T) {
	id := "dev.nsgo.instance-test-" + t.TempDir()
	owners := map[string]chan []string{}
	for _, key := range []string{"", "one", "two"} {
		owner, already, err := claimInstance(id, key, launch{})
		if err != nil || already || owner == nil {
			t.Fatalf("key %q claim = (%v, %v, %v), want an independent owner", key, owner, already, err)
		}
		t.Cleanup(owner.close)
		got := make(chan []string, 1)
		owners[key] = got
		owner.setDelivery(func(l launch) { got <- append(l.Files, l.Links...) })
	}
	for key, got := range owners {
		path, link := `C:\Documents\`+key+".txt", "umapp://open/"+key
		other, already, err := claimInstance(id, key, launch{Files: []string{path}, Links: []string{link}})
		if err != nil || !already || other != nil {
			other.close()
			t.Fatalf("same key %q claim = (%v, %v, %v), want handoff", key, other, already, err)
		}
		select {
		case paths := <-got:
			if len(paths) != 2 || paths[0] != path || paths[1] != link {
				t.Fatalf("key %q received %v; want %q and %q", key, paths, path, link)
			}
		case <-time.After(deliveryWait):
			t.Fatalf("key %q did not receive its files within %v", key, deliveryWait)
		}
	}
}

// TestInstanceReceivesAClosedSender sends a launch that connects, writes and closes before the owner calls ConnectNamedPipe, which then fails with ERROR_NO_DATA; the message must still be read rather than dropped.
func TestInstanceReceivesAClosedSender(t *testing.T) {
	_, name := instanceNames("dev.nsgo.instance-test-"+t.TempDir(), "closed")
	pipe, err := createInstancePipe(name)
	if pipe == instanceInvalidHandle {
		t.Fatalf("create pipe: %v", err)
	}
	defer closeHandle.Call(pipe)
	path, link := `C:\Documents\closed.txt`, "umapp://open/closed"
	payload := []byte(`{"mode":"tab","dir":"C:\\用户\\my folder"}`)
	if err := sendInstance(name, launch{Files: []string{path}, Links: []string{link}, Data: payload, Task: "Open"}); err != nil {
		t.Fatalf("sendInstance failed: %v", err)
	}
	got, ok := receiveInstance(pipe)
	if !ok {
		t.Fatal("receiveInstance dropped the message of a sender that had already closed")
	}
	if len(got.Files) != 1 || got.Files[0] != path || len(got.Links) != 1 || got.Links[0] != link || !bytes.Equal(got.Data, payload) || got.Task != "Open" {
		t.Fatalf("received %+v; want %q, %q, data %q and task Open", got, path, link, payload)
	}
}

// TestInstanceHandsOffLargeLaunch verifies a second launch whose JSON exceeds the pipe's 64 KiB buffer (for example many long CJK paths) is delivered intact.
func TestInstanceHandsOffLargeLaunch(t *testing.T) {
	id := "dev.nsgo.instance-large-" + t.TempDir()
	owner, already, err := claimInstance(id, "", launch{})
	if err != nil || already || owner == nil {
		t.Fatalf("first claim = (%v, %v, %v), want owner", owner, already, err)
	}
	defer owner.close()

	got := make(chan launch, 1)
	owner.setDelivery(func(l launch) { got <- l })

	files := make([]string, 0, 1200)
	for i := range 1200 {
		files = append(files, fmt.Sprintf(`C:\用户\文档\项目资料\第%04d份文件_测试长路径名称.txt`, i))
	}
	want := launch{
		Files: files,
		Links: []string{"nsgo://open/中文链接"},
		Data:  []byte(`{"mode":"window","dir":"C:\\用户\\文档\\日本 語"}`),
		Task:  "Open Batch",
	}
	if raw := engine.MarshalLaunchJSON(want.Launch, want.Task); len(raw) <= 64<<10 || len(raw) > engine.MaxLaunchPayload {
		t.Fatalf("test payload size = %d bytes, want in (64 KiB, %d]", len(raw), engine.MaxLaunchPayload)
	}

	other, already, err := claimInstance(id, "", want)
	if err != nil || !already || other != nil {
		other.close()
		t.Fatalf("second claim = (%v, %v, %v), want handoff", other, already, err)
	}

	select {
	case received := <-got:
		if !slices.Equal(received.Files, want.Files) || !slices.Equal(received.Links, want.Links) || !bytes.Equal(received.Data, want.Data) || received.Task != want.Task {
			t.Fatalf("received mismatch: files=%d (want %d) links=%v data=%q task=%q",
				len(received.Files), len(want.Files), received.Links, received.Data, received.Task)
		}
	case <-time.After(deliveryWait):
		t.Fatalf("owner did not receive large launch within %v", deliveryWait)
	}
}

// TestInstanceRejectsOversizedLaunch verifies payloads over engine.MaxLaunchPayload are rejected with a clear error on the sender and a logged reason on the receiver.
func TestInstanceRejectsOversizedLaunch(t *testing.T) {
	_, name := instanceNames("dev.nsgo.instance-oversized-"+t.TempDir(), "cap")
	huge := launch{Files: []string{strings.Repeat("x", engine.MaxLaunchPayload)}}
	if err := sendInstance(name, huge); !errors.Is(err, errInstancePayloadTooLarge) {
		t.Fatalf("sendInstance(oversized) = %v, want errInstancePayloadTooLarge", err)
	}

	pipe, err := createInstancePipe(name)
	if pipe == instanceInvalidHandle {
		t.Fatalf("create pipe: %v", err)
	}
	defer closeHandle.Call(pipe)

	var logged bytes.Buffer
	prevLog := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(prevLog)

	raw := bytes.Repeat([]byte("a"), engine.MaxLaunchPayload+16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h, _, _ := createFileW.Call(uintptr(unsafe.Pointer(name)), instanceGenericWrite, 0, 0, instanceOpenExisting, 0, 0)
		if h == instanceInvalidHandle {
			return
		}
		var written uint32
		writeFile.Call(h, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)), uintptr(unsafe.Pointer(&written)), 0)
		closeHandle.Call(h)
	}()

	if _, ok := receiveInstance(pipe); ok {
		t.Fatal("receiveInstance accepted a payload exceeding engine.MaxLaunchPayload")
	}
	<-done
	if !strings.Contains(logged.String(), errInstancePayloadTooLarge.Error()) {
		t.Fatalf("receiveInstance log = %q, want reason containing %q", logged.String(), errInstancePayloadTooLarge.Error())
	}
}

// TestInstancePipeDACLOwnerOnly reads the created pipe's security descriptor
// back from Windows and verifies its DACL grants access exclusively to the
// current user's SID.
func TestInstancePipeDACLOwnerOnly(t *testing.T) {
	_, name := instanceNames("dev.nsgo.instance-dacl-"+t.TempDir(), "dacl")
	pipe, err := createInstancePipe(name)
	if pipe == instanceInvalidHandle {
		t.Fatalf("createInstancePipe: %v", err)
	}
	defer closeHandle.Call(pipe)

	wantSID, err := currentUserSID()
	if err != nil {
		t.Fatalf("currentUserSID: %v", err)
	}
	sddl, err := readPipeDACLSDDL(pipe)
	if err != nil {
		t.Fatalf("readPipeDACLSDDL: %v", err)
	}
	if err := verifyOwnerOnlyDACL(sddl, wantSID); err != nil {
		t.Fatalf("pipe DACL %q not restricted to owner %s: %v", sddl, wantSID, err)
	}
}

// TestInstanceClaimFailsWhenPipeAlreadyExists verifies that if another process
// already created the predictable pipe name before the app starts, claimInstance
// surfaces errInstancePipeUnavailable and does not hold the mutex as a broken owner.
func TestInstanceClaimFailsWhenPipeAlreadyExists(t *testing.T) {
	id := "dev.nsgo.instance-squat-" + t.TempDir()
	_, pipeName := instanceNames(id, "")
	squatter, err := createInstancePipe(pipeName)
	if squatter == instanceInvalidHandle {
		t.Fatalf("create squatter pipe: %v", err)
	}

	owner, already, claimErr := claimInstance(id, "", launch{})
	if owner != nil || already || !errors.Is(claimErr, errInstancePipeUnavailable) {
		owner.close()
		closeHandle.Call(squatter)
		t.Fatalf("claimInstance over existing pipe = (%v, %v, %v), want (nil, false, errInstancePipeUnavailable)", owner, already, claimErr)
	}

	// Closing the squatter pipe lets a clean claim succeed, proving the failed
	// claim did not leak or retain the mutex.
	closeHandle.Call(squatter)
	owner, already, claimErr = claimInstance(id, "", launch{})
	if claimErr != nil || already || owner == nil {
		t.Fatalf("claimInstance after squatter closed = (%v, %v, %v), want owner", owner, already, claimErr)
	}
	owner.close()
}

// TestSendInstanceRejectsUntrustedServerIdentity verifies that sendInstanceWith
// refuses to allow foreground focus or write the launch payload when the pipe
// server fails the session or user SID check.
func TestSendInstanceRejectsUntrustedServerIdentity(t *testing.T) {
	selfSession, err := currentSessionID()
	if err != nil {
		t.Fatalf("currentSessionID: %v", err)
	}
	selfSID, err := currentUserSID()
	if err != nil {
		t.Fatalf("currentUserSID: %v", err)
	}

	cases := []struct {
		name   string
		server instancePeerIdentity
	}{
		{"other_session", instancePeerIdentity{session: selfSession + 1, userSID: selfSID}},
		{"other_user", instancePeerIdentity{session: selfSession, userSID: "S-1-5-21-999-999-999-9999"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, pipeName := instanceNames("dev.nsgo.instance-untrusted-"+t.TempDir(), tc.name)
			pipe, err := createInstancePipe(pipeName)
			if pipe == instanceInvalidHandle {
				t.Fatalf("createInstancePipe: %v", err)
			}
			defer closeHandle.Call(pipe)

			received := make(chan bool, 1)
			go func() {
				_, ok := receiveInstance(pipe)
				received <- ok
			}()

			fgCalled := false
			secret := launch{Links: []string{"myapp://oauth/callback?code=secret"}}
			sendErr := sendInstanceWith(
				pipeName,
				secret,
				func(uintptr) (uint32, error) {
					return 1234, verifyInstancePeerIdentity(
						instancePeerIdentity{session: selfSession, userSID: selfSID},
						tc.server,
					)
				},
				func(uint32) { fgCalled = true },
			)
			if !errors.Is(sendErr, errInstancePeerUntrusted) {
				t.Fatalf("sendInstanceWith err = %v, want errInstancePeerUntrusted", sendErr)
			}
			if fgCalled {
				t.Fatal("AllowSetForegroundWindow was called for an untrusted pipe server")
			}
			select {
			case ok := <-received:
				if ok {
					t.Fatal("untrusted pipe server received launch payload")
				}
			case <-time.After(deliveryWait):
				t.Fatal("timed out waiting for pipe server to observe closed sender")
			}
		})
	}
}

func TestLoginHandoffDoesNotReopen(t *testing.T) {
	var owner instance
	var got []launch
	owner.setDelivery(func(l launch) { got = append(got, l) })
	for _, raw := range []string{`{"atLogin":true}`, `{"atLogin":true,"task":"Open"}`, `{}`} {
		l, task, err := engine.UnmarshalLaunchJSON([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		owner.enqueue(launch{Launch: l, Task: task})
	}
	if len(got) != 2 || got[0].Task != "Open" || got[1].Task != "" {
		t.Fatalf("delivered %+v, want just the Jump List task and the user reopen", got)
	}
}
