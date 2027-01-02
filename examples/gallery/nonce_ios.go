package main

import (
	"encoding/base32"
	"sync"

	"github.com/ebitengine/purego"
)

var nonceRandom = sync.OnceValue(func() func(*byte, uintptr) {
	var fill func(*byte, uintptr)
	purego.RegisterLibFunc(&fill, purego.RTLD_DEFAULT, "arc4random_buf")
	return fill
})

func signInNonce() string {
	// Keep the first 130 bits, matching rand.Text's 26 base32 characters.
	var b [17]byte
	nonceRandom()(&b[0], uintptr(len(b)))
	return base32.StdEncoding.EncodeToString(b[:])[:26]
}
