package core_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

var signsInWithGoogle = nsgotest.Environment(core.Environment{SignInWithGoogle: true})

func TestSignInWithGoogleAnswersTheCredential(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, signsInWithGoogle)
	if !scope.Env().CanSignInWithGoogle() {
		t.Fatal("CanSignInWithGoogle = false, want true")
	}
	want := core.GoogleCredential{
		ID:                "ada@example.com",
		IDToken:           "eyJhbGciOiJSUzI1NiJ9.payload.sig",
		DisplayName:       "Ada Lovelace",
		GivenName:         "Ada",
		FamilyName:        "Lovelace",
		ProfilePictureURI: "https://lh3.googleusercontent.com/a/ada",
		PhoneNumber:       "+15550100",
	}
	app.GoogleSignIn = func(nsgotest.GoogleSignInRequest) (core.GoogleCredential, error) { return want, nil }
	var got core.GoogleCredential
	var gotErr error
	calls := 0
	scope.SignInWithGoogle(core.GoogleSignInOptions{
		ServerClientID:             " 12345.apps.googleusercontent.com ",
		Nonce:                      "raw-google-nonce",
		FilterByAuthorizedAccounts: true,
		AutoSelectEnabled:          true,
		HostedDomainFilter:         " example.com ",
	}, func(c core.GoogleCredential, err error) {
		got, gotErr = c, err
		calls++
	})
	app.Settle()
	if calls != 1 || gotErr != nil || got != want {
		t.Fatalf("answered %d times: %+v, %v", calls, got, gotErr)
	}
	sum := sha256.Sum256([]byte("raw-google-nonce"))
	wantReq := nsgotest.GoogleSignInRequest{
		ServerClientID:             "12345.apps.googleusercontent.com",
		Nonce:                      hex.EncodeToString(sum[:]),
		FilterByAuthorizedAccounts: true,
		AutoSelectEnabled:          true,
		HostedDomainFilter:         "example.com",
	}
	if len(app.GoogleSignIns) != 1 || app.GoogleSignIns[0] != wantReq {
		t.Fatalf("requests = %+v, want [%+v]", app.GoogleSignIns, wantReq)
	}
}

func TestSignInWithGoogleRequiresServerClientID(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, signsInWithGoogle)
	var gotErr error
	scope.SignInWithGoogle(core.GoogleSignInOptions{ServerClientID: "   "}, func(_ core.GoogleCredential, err error) {
		gotErr = err
	})
	app.Settle()
	if !errors.Is(gotErr, core.GoogleSignInFailed) || !strings.Contains(gotErr.Error(), "server client ID") {
		t.Fatalf("err = %v, want wrapped GoogleSignInFailed mentioning server client ID", gotErr)
	}
	if len(app.GoogleSignIns) != 0 {
		t.Fatalf("unexpected platform requests: %+v", app.GoogleSignIns)
	}
}

func TestSignInWithGoogleMapsErrors(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	}, signsInWithGoogle)
	var errs []error
	record := func(c core.GoogleCredential, err error) {
		if c != (core.GoogleCredential{}) {
			t.Errorf("credential returned alongside %v: %+v", err, c)
		}
		errs = append(errs, err)
	}
	opts := core.GoogleSignInOptions{ServerClientID: "client-id.apps.googleusercontent.com"}

	// Default model handler answers GoogleSignInCancelled.
	scope.SignInWithGoogle(opts, record)
	app.Settle()

	app.GoogleSignIn = func(nsgotest.GoogleSignInRequest) (core.GoogleCredential, error) {
		return core.GoogleCredential{}, core.GoogleSignInNoCredentials
	}
	scope.SignInWithGoogle(opts, record)
	app.Settle()

	app.GoogleSignIn = func(nsgotest.GoogleSignInRequest) (core.GoogleCredential, error) {
		return core.GoogleCredential{}, fmt.Errorf("%w: provider missing", core.GoogleSignInUnavailable)
	}
	scope.SignInWithGoogle(opts, record)
	app.Settle()

	app.GoogleSignIn = func(nsgotest.GoogleSignInRequest) (core.GoogleCredential, error) {
		return core.GoogleCredential{}, errors.New("network interrupted")
	}
	scope.SignInWithGoogle(opts, record)
	app.Settle()

	// Empty IDToken returned without error is rejected as GoogleSignInFailed.
	app.GoogleSignIn = func(nsgotest.GoogleSignInRequest) (core.GoogleCredential, error) {
		return core.GoogleCredential{ID: "ada@example.com"}, nil
	}
	scope.SignInWithGoogle(opts, record)
	app.Settle()

	want := []error{
		core.GoogleSignInCancelled,
		core.GoogleSignInNoCredentials,
		core.GoogleSignInUnavailable,
		core.GoogleSignInFailed,
		core.GoogleSignInFailed,
	}
	if len(errs) != len(want) {
		t.Fatalf("answers = %v", errs)
	}
	for i, err := range errs {
		if !errors.Is(err, want[i]) {
			t.Errorf("answer %d: %v, want %v", i, err, want[i])
		}
	}
	if !strings.Contains(errs[2].Error(), "provider missing") {
		t.Errorf("unavailable detail lost: %v", errs[2])
	}
	if !strings.Contains(errs[3].Error(), "network interrupted") {
		t.Errorf("failure detail lost: %v", errs[3])
	}
	if app.GoogleSignIns[0].Nonce != "" {
		t.Errorf("request without nonce sent %q", app.GoogleSignIns[0].Nonce)
	}
}

func TestSignInWithGoogleUnavailableWithoutThePlatform(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		return core.View{}
	})
	if scope.Env().CanSignInWithGoogle() {
		t.Fatal("default environment reports CanSignInWithGoogle = true")
	}
	app.GoogleSignIn = func(nsgotest.GoogleSignInRequest) (core.GoogleCredential, error) {
		return core.GoogleCredential{ID: "ada@example.com", IDToken: "tok"}, nil
	}
	var gotErr error
	scope.SignInWithGoogle(core.GoogleSignInOptions{ServerClientID: "client-id"}, func(_ core.GoogleCredential, err error) {
		gotErr = err
	})
	app.Settle()
	if gotErr != core.GoogleSignInUnavailable || len(app.GoogleSignIns) != 0 {
		t.Fatalf("answer = %v, requests = %+v", gotErr, app.GoogleSignIns)
	}
}

func TestSignInWithGoogleHeldToAccess(t *testing.T) {
	var scope *core.Scope
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		scope = cx
		cx.ProvideAccess(denyAll{})
		return core.View{}
	}, signsInWithGoogle)
	app.GoogleSignIn = func(nsgotest.GoogleSignInRequest) (core.GoogleCredential, error) {
		return core.GoogleCredential{ID: "ada@example.com", IDToken: "tok"}, nil
	}
	var gotErr error
	scope.SignInWithGoogle(core.GoogleSignInOptions{ServerClientID: "client-id"}, func(_ core.GoogleCredential, err error) {
		gotErr = err
	})
	app.Settle()
	if core.ErrorCode(gotErr) != core.CodeAccessDenied || len(app.GoogleSignIns) != 0 {
		t.Fatalf("refused answer = %v, requests = %+v", gotErr, app.GoogleSignIns)
	}
}
