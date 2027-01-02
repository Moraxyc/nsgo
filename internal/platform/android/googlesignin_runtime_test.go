//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
)

func TestAndroidGoogleSignInRuntimeBridgeAndLegacyFallback(t *testing.T) {
	out, err := os.CreateTemp(t.TempDir(), "pipe")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()

	s := &surface{
		out:     out,
		started: make(chan struct{}),
		env:     driver.Environment{OS: driver.OSAndroid, PixelRatio: 2, SignInWithGoogle: true},
	}

	type result struct {
		cred core.GoogleCredential
		err  error
	}
	resCh := make(chan result, 4)
	var rootScope *core.Scope
	mounted := make(chan struct{}, 1)

	eng := engine.Start(s, func(cx *core.Scope) core.Node {
		rootScope = cx
		select {
		case mounted <- struct{}{}:
		default:
		}
		return core.View{}
	}, engine.Options{
		Size:        driver.Size{Width: 400, Height: 600},
		Environment: s.env,
	})
	s.engine = eng
	close(s.started)
	defer eng.Close()

	<-mounted

	// 1. Legacy/standalone runtime without googleSignInCap: answers GoogleSignInUnavailable without writing extGoogleSignIn.
	rootScope.Post(func() {
		rootScope.SignInWithGoogle(core.GoogleSignInOptions{ServerClientID: "123.apps.googleusercontent.com"}, func(c core.GoogleCredential, err error) {
			resCh <- result{c, err}
		})
	})
	select {
	case res := <-resCh:
		if !errors.Is(res.err, core.GoogleSignInUnavailable) {
			t.Fatalf("legacy sign-in err = %v, want GoogleSignInUnavailable", res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for legacy GoogleSignInUnavailable")
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(out)
	for {
		kind, payload, err := readMessage(r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("readMessage: %v", err)
		}
		if kind == msgExtended && len(payload) > 0 && payload[0] == extGoogleSignIn {
			t.Fatalf("legacy runtime must not write extGoogleSignIn frame, got %q", payload[1:])
		}
	}

	// 2. Embedded runtime with extendedMessages + googleSignInCap: writes extGoogleSignIn and resolves callback.
	pos, err := out.Seek(0, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	s.extendedMessages.Store(true)
	s.googleSignInCap.Store(true)

	rootScope.Post(func() {
		rootScope.SignInWithGoogle(core.GoogleSignInOptions{
			ServerClientID:             "123.apps.googleusercontent.com",
			Nonce:                      "runtime-nonce",
			FilterByAuthorizedAccounts: true,
			AutoSelectEnabled:          true,
			HostedDomainFilter:         "example.com",
		}, func(c core.GoogleCredential, err error) {
			resCh <- result{c, err}
		})
	})
	eng.Sync()

	if _, err := out.Seek(pos, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	r = bufio.NewReader(out)
	var wire googleSignInWireRequest
	found := false
	for {
		kind, payload, err := readMessage(r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("readMessage: %v", err)
		}
		if kind == msgExtended && len(payload) > 1 && payload[0] == extGoogleSignIn {
			if err := json.Unmarshal(payload[1:], &wire); err != nil {
				t.Fatalf("unmarshal extGoogleSignIn: %v", err)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected extGoogleSignIn frame on wire")
	}
	sum := sha256.Sum256([]byte("runtime-nonce"))
	wantHash := hex.EncodeToString(sum[:])
	if wire.ServerClientID != "123.apps.googleusercontent.com" ||
		wire.Nonce != wantHash ||
		!wire.FilterByAuthorizedAccounts ||
		!wire.AutoSelectEnabled ||
		wire.HostedDomainFilter != "example.com" {
		t.Fatalf("unexpected extGoogleSignIn wire request: %+v", wire)
	}

	replyJSON, err := json.Marshal(googleSignInWireReply{
		Surface:           wire.Surface,
		Count:             wire.Count,
		ID:                "ada@example.com",
		IDToken:           "eyJhbGciOiJSUzI1NiJ9.live.sig",
		DisplayName:       "Ada Lovelace",
		GivenName:         "Ada",
		FamilyName:        "Lovelace",
		ProfilePictureURI: "https://lh3.googleusercontent.com/ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	s.googleSignInReply(replyJSON)

	select {
	case res := <-resCh:
		if res.err != nil {
			t.Fatalf("embedded sign-in err = %v", res.err)
		}
		if res.cred.ID != "ada@example.com" ||
			res.cred.IDToken != "eyJhbGciOiJSUzI1NiJ9.live.sig" ||
			res.cred.DisplayName != "Ada Lovelace" ||
			res.cred.ProfilePictureURI != "https://lh3.googleusercontent.com/ada" {
			t.Fatalf("embedded sign-in cred = %+v", res.cred)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SignInWithGoogle callback")
	}

	// 3. Cancellation reply resolves to core.GoogleSignInCancelled.
	pos, err = out.Seek(0, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	rootScope.Post(func() {
		rootScope.SignInWithGoogle(core.GoogleSignInOptions{ServerClientID: "123.apps.googleusercontent.com"}, func(c core.GoogleCredential, err error) {
			resCh <- result{c, err}
		})
	})
	eng.Sync()
	if _, err := out.Seek(pos, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	r = bufio.NewReader(out)
	found = false
	for {
		kind, payload, err := readMessage(r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("readMessage: %v", err)
		}
		if kind == msgExtended && len(payload) > 1 && payload[0] == extGoogleSignIn {
			if err := json.Unmarshal(payload[1:], &wire); err != nil {
				t.Fatalf("unmarshal extGoogleSignIn cancel: %v", err)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected second extGoogleSignIn frame on wire")
	}
	cancelJSON, err := json.Marshal(googleSignInWireReply{
		Surface: wire.Surface,
		Count:   wire.Count,
		Error:   driver.GoogleSignInCancelled,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.googleSignInReply(cancelJSON)

	select {
	case res := <-resCh:
		if !errors.Is(res.err, core.GoogleSignInCancelled) {
			t.Fatalf("cancel reply err = %v, want GoogleSignInCancelled", res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelled SignInWithGoogle callback")
	}
}
