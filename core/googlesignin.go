package core

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// GoogleSignInError is why Google ID sign-in answered without a credential.
// A failure the platform explains wraps GoogleSignInFailed (or another sentinel)
// with its words, so test it with errors.Is.
type GoogleSignInError string

const (
	// GoogleSignInCancelled: the user dismissed the Credential Manager sheet, which is no failure.
	GoogleSignInCancelled GoogleSignInError = driver.GoogleSignInCancelled
	// GoogleSignInNoCredentials: no eligible Google credential was found on the device (for example when FilterByAuthorizedAccounts is true and no previously authorized account exists).
	GoogleSignInNoCredentials GoogleSignInError = driver.GoogleSignInNoCredentials
	// GoogleSignInFailed: Credential Manager, the host bridge, or the options failed; the error may wrap GoogleSignInFailed with what failed.
	GoogleSignInFailed GoogleSignInError = driver.GoogleSignInFailed
	// GoogleSignInUnavailable: this platform or build has no native Google ID sign-in (Env.CanSignInWithGoogle), such as standalone Android APKs without an embedded Credential Manager host.
	GoogleSignInUnavailable GoogleSignInError = driver.GoogleSignInUnavailable
)

func (e GoogleSignInError) Error() string { return "nsgo: sign in with Google: " + string(e) }

// GoogleSignInOptions are what SignInWithGoogle asks Credential Manager for.
type GoogleSignInOptions struct {
	// ServerClientID is the OAuth 2.0 Web client ID of the app's backend server (required). It becomes the aud claim of the returned Google ID token.
	ServerClientID string
	// Nonce goes into the request as its SHA-256, in lowercase hex, which the ID token's nonce claim then holds, so the app's server, which knows Nonce, can tell the token was made for this sign-in. "" sends none.
	Nonce string
	// FilterByAuthorizedAccounts restricts the prompt to Google accounts that have already authorized the app. When true and none exist, SignInWithGoogle answers GoogleSignInNoCredentials so the app can retry with false.
	FilterByAuthorizedAccounts bool
	// AutoSelectEnabled lets Credential Manager sign in automatically when a single eligible account is available.
	AutoSelectEnabled bool
	// HostedDomainFilter restricts sign-in to accounts in a Google Workspace domain (such as "example.com"). "" allows any Google account.
	HostedDomainFilter string
}

// GoogleCredential is what SignInWithGoogle answers on success.
type GoogleCredential struct {
	// ID is the Google account identifier (typically the user's email address).
	ID string
	// IDToken is a signed Google ID token (JWT) for the app's backend server to verify.
	IDToken string
	// DisplayName, GivenName, FamilyName, ProfilePictureURI and PhoneNumber are optional profile fields returned by Credential Manager when available; empty when omitted.
	DisplayName       string
	GivenName         string
	FamilyName        string
	ProfilePictureURI string
	PhoneNumber       string
}

// SignInWithGoogle requests a Google ID token through Android's Credential Manager (GetGoogleIdOption) in an embedded Gradle host supplying androidx.credentials and com.google.android.libraries.identity.googleid:googleid (or an NsgoGoogleSignInBridge), and answers done once with the credential or a GoogleSignInError. Standalone Android APKs and other targets report Env.CanSignInWithGoogle false and answer GoogleSignInUnavailable without asking the platform; use AuthSession for cross-platform OAuth 2.0 + PKCE sign-in. Code whose Access does not grant AccessSignInWithGoogle gets AccessDenied.
func (cx *Scope) SignInWithGoogle(opts GoogleSignInOptions, done func(GoogleCredential, error)) {
	answer := func(c GoogleCredential, err error) {
		if done != nil {
			done(c, err)
		}
	}
	if err := cx.gate(serviceSignInWithGoogle, ""); err != nil {
		answer(GoogleCredential{}, err)
		return
	}
	t := cx.tree()
	if t == nil || !Untracked(cx, cx.Env().CanSignInWithGoogle) {
		answer(GoogleCredential{}, GoogleSignInUnavailable)
		return
	}
	clientID := strings.TrimSpace(opts.ServerClientID)
	if clientID == "" {
		answer(GoogleCredential{}, fmt.Errorf("%w: missing server client ID", GoogleSignInFailed))
		return
	}
	r := driver.GoogleSignInRequest{
		ServerClientID:             clientID,
		FilterByAuthorizedAccounts: opts.FilterByAuthorizedAccounts,
		AutoSelectEnabled:          opts.AutoSelectEnabled,
		HostedDomainFilter:         strings.TrimSpace(opts.HostedDomainFilter),
	}
	if opts.Nonce != "" {
		sum := driver.Sum256([]byte(opts.Nonce))
		r.Nonce = hex.EncodeToString(sum[:])
	}
	enableService(t, driver.GoogleSignInEnabler.EnableGoogleSignIn)
	t.request(cx, driver.MountItem{Kind: driver.ItemSignInWithGoogle, Payload: &r}, func(ev driver.Event) {
		c, err := googleSignInAnswer(ev)
		answer(c, err)
	})
}

func googleSignInAnswer(ev driver.Event) (GoogleCredential, error) {
	a, _ := ev.Data.(*driver.GoogleSignInAnswer)
	if a == nil {
		return GoogleCredential{}, GoogleSignInFailed
	}
	if a.Error == "" {
		if a.Credential == nil || a.Credential.IDToken == "" {
			return GoogleCredential{}, fmt.Errorf("%w: missing ID token", GoogleSignInFailed)
		}
		return GoogleCredential(*a.Credential), nil
	}
	var code GoogleSignInError
	switch e := GoogleSignInError(a.Error); e {
	case GoogleSignInCancelled, GoogleSignInNoCredentials, GoogleSignInUnavailable:
		code = e
	default:
		code = GoogleSignInFailed
	}
	if a.Message != "" {
		return GoogleCredential{}, fmt.Errorf("%w: %s", code, a.Message)
	}
	return GoogleCredential{}, code
}
