//go:build !ios

package main

import "crypto/rand"

func signInNonce() string { return rand.Text() }
