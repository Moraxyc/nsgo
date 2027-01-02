//go:build android || nsgoandroidhost

package android

import (
	"bytes"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestDefaultsCarryDragFiles checks that the props a new view starts in, which a surface's first batch carries, have the files' place for a runtime that reads it: NsgoView.props reads both alike, and no view mounts once it reads past their end.
func TestDefaultsCarryDragFiles(t *testing.T) {
	for _, dragFiles := range []bool{false, true} {
		w, props := writer{dragFiles: dragFiles}, writer{dragFiles: dragFiles}
		encode(&w, &driver.MountBatch{Root: 1}, true, nil, nil, nil, nil)
		writeViewProps(&props, &driver.ViewProps{})
		r := reader{w.buf}
		r.u32()  // root
		r.byte() // layout animation
		if r.byte() != 1 {
			t.Fatal("the first batch carries no defaults")
		}
		r.bytes() // the style
		if got := r.bytes(); !bytes.Equal(got, props.buf) {
			t.Errorf("drag files %v: the defaults' props are %d bytes, want %d", dragFiles, len(got), len(props.buf))
		}
	}
}
