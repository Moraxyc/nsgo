package main

import (
	"strings"
	"testing"
)

func TestSignInNonce(t *testing.T) {
	a, b := signInNonce(), signInNonce()
	if a == b {
		t.Fatal("sign-in reused a nonce")
	}
	for _, v := range []string{a, b} {
		if len(v) < 26 || strings.Trim(v, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
			t.Fatal("expected at least 26 base32 characters")
		}
	}
}
