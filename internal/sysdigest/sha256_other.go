//go:build !ios

package sysdigest

import (
	"crypto/sha256"
	"hash"
)

func New() hash.Hash           { return sha256.New() }
func Sum256(p []byte) [32]byte { return sha256.Sum256(p) }
