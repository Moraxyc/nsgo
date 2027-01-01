package widget

import (
	"sync"

	"github.com/ebitengine/purego"
)

var activityRandom = sync.OnceValue(func() func(*byte, uintptr) {
	var fill func(*byte, uintptr)
	purego.RegisterLibFunc(&fill, purego.RTLD_DEFAULT, "arc4random_buf")
	return fill
})

func fillActivityID(id *[8]byte) { activityRandom()(&id[0], uintptr(len(id))) }
