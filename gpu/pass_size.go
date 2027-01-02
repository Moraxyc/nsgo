package gpu

import (
	"sync"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// maxPassSizes bounds how many passes a device remembers. An app that keeps making new targets starts over once it is reached.
const maxPassSizes = 256

// passKey tells a render pass from the others of a frame: its place in the encoder and what it draws to.
type passKey struct {
	index, layer, mip uint32
	color, depth      driver.GPUID
}

func passKeyOf(e *Encoder, colors []driver.GPUColorAttachment, depth *driver.GPUDepthStencilAttachment) passKey {
	var k passKey
	if e != nil {
		k.index = uint32(len(e.passes))
	}
	if len(colors) > 0 {
		k.color, k.layer, k.mip = colors[0].Texture, colors[0].ArrayLayer, colors[0].MipLevel
	}
	if depth != nil {
		k.depth = depth.Texture
	}
	return k
}

type passSizeHint struct {
	cmds    int
	dynOffs int
}

type passSizeEntry struct {
	key  passKey
	hint passSizeHint
}

// passSizes remembers how many commands and dynamic bind-group offsets each render pass recorded last. A frame mostly records what the frame before did, and a command list that grows by appending leaves several times its size behind as garbage, every frame. The lists cannot be used again themselves, as the backend reads them after the frame. The zero value is ready to use.
type passSizes struct {
	mu     sync.Mutex
	inline [4]passSizeEntry
	nInl   int
	last   map[passKey]passSizeHint
}

func (s *passSizes) hint(k passKey) passSizeHint {
	s.mu.Lock()
	var h passSizeHint
	if s.last == nil {
		for i := range s.nInl {
			if s.inline[i].key == k {
				h = s.inline[i].hint
				break
			}
		}
	} else {
		h = s.last[k]
	}
	s.mu.Unlock()
	return h
}

// commands returns an empty command list with room for what the pass recorded last and a few more, and nil for a pass that is new or was empty.
func (s *passSizes) commands(k passKey) []driver.GPUCommand {
	n := s.hint(k).cmds
	if n == 0 {
		return nil
	}
	return make([]driver.GPUCommand, 0, n+n/8)
}

// alloc returns pre-sized empty command and dynamic-offset slices for k.
func (s *passSizes) alloc(k passKey) ([]driver.GPUCommand, []uint32) {
	h := s.hint(k)
	var cmds []driver.GPUCommand
	if h.cmds > 0 {
		cmds = make([]driver.GPUCommand, 0, h.cmds+h.cmds/8)
	}
	var dynOffs []uint32
	if h.dynOffs > 0 {
		dynOffs = make([]uint32, 0, h.dynOffs+h.dynOffs/8)
	}
	return cmds, dynOffs
}

func (s *passSizes) note(k passKey, n int) {
	s.notePass(k, n, 0)
}

func (s *passSizes) notePass(k passKey, cmds, dynOffs int) {
	h := passSizeHint{cmds: cmds, dynOffs: dynOffs}
	s.mu.Lock()
	if s.last == nil {
		for i := range s.nInl {
			if s.inline[i].key == k {
				s.inline[i].hint = h
				s.mu.Unlock()
				return
			}
		}
		if s.nInl < len(s.inline) {
			s.inline[s.nInl] = passSizeEntry{key: k, hint: h}
			s.nInl++
			s.mu.Unlock()
			return
		}
		s.last = make(map[passKey]passSizeHint, len(s.inline)+4)
		for i := range s.nInl {
			s.last[s.inline[i].key] = s.inline[i].hint
		}
		s.nInl = 0
	} else if _, known := s.last[k]; !known && len(s.last) >= maxPassSizes {
		s.last = make(map[passKey]passSizeHint, 8)
	}
	s.last[k] = h
	s.mu.Unlock()
}
