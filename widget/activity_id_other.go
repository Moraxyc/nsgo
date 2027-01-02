//go:build !ios

package widget

import "crypto/rand"

func fillActivityID(id *[8]byte) { rand.Read(id[:]) }
