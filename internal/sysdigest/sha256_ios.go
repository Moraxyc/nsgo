package sysdigest

import "hash"

func New() hash.Hash { return newDigest() }

func Sum256(p []byte) [32]byte {
	h := New()
	h.Write(p)
	var sum [32]byte
	h.Sum(sum[:0])
	return sum
}
