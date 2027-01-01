// Package sysdigest keeps SHA-256 cache keys on iOS in CommonCrypto without linking Go's encryption implementations.
package sysdigest

import (
	"hash"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// CC_SHA256_CTX in CommonCrypto/CommonDigest.h consists of 2 count, 8 hash and 16 buffer words, all CC_LONG (uint32).
type digest [26]uint32

type commonCrypto struct {
	init   func(*digest) int32
	update func(*digest, *byte, uint32) int32
	final  func(*byte, *digest) int32
}

var common = sync.OnceValue(func() *commonCrypto {
	var api commonCrypto
	purego.RegisterLibFunc(&api.init, purego.RTLD_DEFAULT, "CC_SHA256_Init")
	purego.RegisterLibFunc(&api.update, purego.RTLD_DEFAULT, "CC_SHA256_Update")
	purego.RegisterLibFunc(&api.final, purego.RTLD_DEFAULT, "CC_SHA256_Final")
	return &api
})

func newDigest() hash.Hash {
	d := new(digest)
	d.Reset()
	return d
}

func (d *digest) Size() int      { return 32 }
func (d *digest) BlockSize() int { return 64 }
func (d *digest) Reset()         { common().init(d) }

func (d *digest) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) != 0 {
		// CC_LONG cannot represent an arbitrary Go slice length.
		k := min(len(p), 1<<30)
		common().update(d, unsafe.SliceData(p), uint32(k))
		p = p[k:]
	}
	return n, nil
}

func (d *digest) Sum(prefix []byte) []byte {
	var out [32]byte
	// Final consumes the context. hash.Hash.Sum must leave it writable.
	tmp := *d
	common().final(&out[0], &tmp)
	return append(prefix, out[:]...)
}
