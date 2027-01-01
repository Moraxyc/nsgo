//go:build windows

package windows

import (
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// A player's Media Engine has no mono output of its own, so a player
// inserts a monoTransform once mono output is on, a Media Foundation
// transform that gives every channel of a frame their average, as XAudio2's
// output matrix does for sounds. It processes in place and then stays
// inserted for the engine's life, passing PCM through while mono is off. A
// player that never plays in mono has no transform, as a source does not
// open where the engine rejects one, optional or not.

var (
	iidMFTransform    = parseGUID("bf94c121-5b05-4e6f-8000-ba598961414d")
	mfPCMFormat       = parseGUID("00000001-0000-0010-8000-00aa00389b71")
	mfAudioBits       = parseGUID("f2deb57f-40fa-4764-aa33-ed4f2d1ff669")
	monoTransformsMu  sync.Mutex
	monoTransforms    = map[*monoTransform]struct{}{}
	monoTransformVtbl [26]uintptr
)

const (
	meInsertAudioEffect = 61 // IMFMediaEngineEx::InsertAudioEffect

	mfGetGUID                    = 10
	mftSetTypeTestOnly           = 1
	mftMessageFlush              = 0
	mftStreamWholeSamples        = 0x1
	mftStreamSingleSample        = 0x2
	mftOutputProvidesSamples     = 0x100
	mftInputAcceptData           = 1
	mftOutputSampleReady         = 1
	mfInvalidMediaType           = 0xc00d36b4
	mfInvalidStreamNumber        = 0xc00d36b3
	mfNotAccepting               = 0xc00d36b5
	mfNoMoreTypes                = 0xc00d36b9
	mfNoPlaybackDevice           = 0xc00d36fa
	mfTransformTypeNotSet        = 0xc00d6d60
	mfTransformNeedMoreInput     = 0xc00d6d72
	mfTransformCannotChangeTypes = 0xc00d6d74
)

// monoTransform is an IMFTransform of one input and one output stream.
// Media Foundation calls it on its own threads, so mu guards its state.
type monoTransform struct {
	vtbl *[26]uintptr
	refs int32
	mono atomic.Bool
	mu   sync.Mutex
	// in and out are the stream types the engine set, each a reference.
	in, out *comObject
	// channels and float describe in's samples: 32-bit floats, or 16-bit integers.
	channels uint32
	float    bool
	// pending is the sample ProcessInput took and ProcessOutput hands on, a reference.
	pending *comObject
}

// mftInputInfo is MFT_INPUT_STREAM_INFO.
type mftInputInfo struct {
	latency                       int64
	flags, size, lookahead, align uint32
}

// mftOutputInfo is MFT_OUTPUT_STREAM_INFO.
type mftOutputInfo struct{ flags, size, align uint32 }

// mftOutputBuffer is MFT_OUTPUT_DATA_BUFFER.
type mftOutputBuffer struct {
	id     uint32
	sample *comObject
	status uint32
	events uintptr
}

func init() {
	monoTransformVtbl = [26]uintptr{
		syscall.NewCallback(func(t *monoTransform, iid *guid, out *unsafe.Pointer) uintptr {
			if *iid == iidUnknown || *iid == iidMFTransform {
				*out = unsafe.Pointer(t)
				t.addRef()
				return sOK
			}
			*out = nil
			return eNoInterface
		}),
		syscall.NewCallback(func(t *monoTransform) uintptr { return uintptr(t.addRef()) }),
		syscall.NewCallback(func(t *monoTransform) uintptr { return uintptr(t.release()) }),
		// GetStreamLimits and GetStreamCount: one stream each way.
		syscall.NewCallback(func(_ *monoTransform, inMin, inMax, outMin, outMax *uint32) uintptr {
			*inMin, *inMax, *outMin, *outMax = 1, 1, 1, 1
			return sOK
		}),
		syscall.NewCallback(func(_ *monoTransform, in, out *uint32) uintptr {
			*in, *out = 1, 1
			return sOK
		}),
		// GetStreamIDs: the streams are numbered from zero.
		syscall.NewCallback(func(_ *monoTransform, _, _, _, _ uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(_ *monoTransform, id uint32, info *mftInputInfo) uintptr {
			if id != 0 {
				return mfInvalidStreamNumber
			}
			*info = mftInputInfo{flags: mftStreamWholeSamples | mftStreamSingleSample}
			return sOK
		}),
		syscall.NewCallback(func(_ *monoTransform, id uint32, info *mftOutputInfo) uintptr {
			if id != 0 {
				return mfInvalidStreamNumber
			}
			*info = mftOutputInfo{flags: mftStreamWholeSamples | mftStreamSingleSample | mftOutputProvidesSamples}
			return sOK
		}),
		// GetAttributes, GetInputStreamAttributes, GetOutputStreamAttributes, DeleteInputStream and AddInputStreams.
		syscall.NewCallback(func(_ *monoTransform, _ uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(_ *monoTransform, _, _ uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(_ *monoTransform, _, _ uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(_ *monoTransform, _ uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(_ *monoTransform, _, _ uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(t *monoTransform, id, index uint32, out **comObject) uintptr {
			return t.availableType(id, index, out, false)
		}),
		syscall.NewCallback(func(t *monoTransform, id, index uint32, out **comObject) uintptr {
			return t.availableType(id, index, out, true)
		}),
		syscall.NewCallback(func(t *monoTransform, id uint32, mt *comObject, flags uint32) uintptr {
			return t.setType(id, mt, flags, false)
		}),
		syscall.NewCallback(func(t *monoTransform, id uint32, mt *comObject, flags uint32) uintptr {
			return t.setType(id, mt, flags, true)
		}),
		syscall.NewCallback(func(t *monoTransform, id uint32, out **comObject) uintptr { return t.currentType(id, out, false) }),
		syscall.NewCallback(func(t *monoTransform, id uint32, out **comObject) uintptr { return t.currentType(id, out, true) }),
		syscall.NewCallback(func(t *monoTransform, id uint32, status *uint32) uintptr {
			if id != 0 {
				return mfInvalidStreamNumber
			}
			t.mu.Lock()
			defer t.mu.Unlock()
			*status = 0
			if t.pending == nil {
				*status = mftInputAcceptData
			}
			return sOK
		}),
		syscall.NewCallback(func(t *monoTransform, status *uint32) uintptr {
			t.mu.Lock()
			defer t.mu.Unlock()
			*status = 0
			if t.pending != nil {
				*status = mftOutputSampleReady
			}
			return sOK
		}),
		monoTransformBoundsSlot(),
		// ProcessEvent.
		syscall.NewCallback(func(_ *monoTransform, _, _ uintptr) uintptr { return eNotImpl }),
		syscall.NewCallback(func(t *monoTransform, message, _ uintptr) uintptr {
			if message == mftMessageFlush {
				t.mu.Lock()
				t.dropPending()
				t.mu.Unlock()
			}
			return sOK
		}),
		syscall.NewCallback(func(t *monoTransform, id uint32, sample *comObject, _ uint32) uintptr {
			return t.processInput(id, sample)
		}),
		syscall.NewCallback(func(t *monoTransform, _, count uint32, buffers *mftOutputBuffer, status *uint32) uintptr {
			return t.processOutput(count, buffers, status)
		}),
	}
}

// newMonoTransform returns a transform holding one reference, the caller's.
func newMonoTransform(mono bool) *monoTransform {
	t := &monoTransform{vtbl: &monoTransformVtbl, refs: 1}
	t.mono.Store(mono)
	monoTransformsMu.Lock()
	monoTransforms[t] = struct{}{}
	monoTransformsMu.Unlock()
	return t
}

func (t *monoTransform) ptr() uintptr { return uintptr(unsafe.Pointer(t)) }

func (t *monoTransform) addRef() int32 {
	monoTransformsMu.Lock()
	defer monoTransformsMu.Unlock()
	t.refs++
	return t.refs
}

// release gives up a reference; the last lets the types and any pending sample go.
func (t *monoTransform) release() int32 {
	monoTransformsMu.Lock()
	t.refs--
	refs := t.refs
	if refs == 0 {
		delete(monoTransforms, t)
	}
	monoTransformsMu.Unlock()
	if refs == 0 {
		t.mu.Lock()
		t.dropPending()
		t.setIn(nil)
		t.setOut(nil)
		t.mu.Unlock()
	}
	return refs
}

func (t *monoTransform) dropPending() {
	if t.pending != nil {
		t.pending.release()
		t.pending = nil
	}
}

func (t *monoTransform) setIn(mt *comObject) {
	if mt != nil {
		mt.addRef()
	}
	if t.in != nil {
		t.in.release()
	}
	t.in = mt
}

func (t *monoTransform) setOut(mt *comObject) {
	if mt != nil {
		mt.addRef()
	}
	if t.out != nil {
		t.out.release()
	}
	t.out = mt
}

// pcmFormat reads the channels of an uncompressed audio type of 32-bit
// floats or 16-bit integers, the formats the transform passes.
func pcmFormat(mt *comObject) (channels uint32, float, ok bool) {
	var major, sub guid
	var bits uint32
	if failed(mt.call(mfGetGUID, uintptr(unsafe.Pointer(&mfMajorType)), uintptr(unsafe.Pointer(&major)))) || major != mfAudioType ||
		failed(mt.call(mfGetGUID, uintptr(unsafe.Pointer(&mfSubtype)), uintptr(unsafe.Pointer(&sub)))) ||
		failed(mt.call(mfGetUINT32, uintptr(unsafe.Pointer(&mfAudioChannels)), uintptr(unsafe.Pointer(&channels)))) ||
		failed(mt.call(mfGetUINT32, uintptr(unsafe.Pointer(&mfAudioBits)), uintptr(unsafe.Pointer(&bits)))) || channels == 0 {
		return 0, false, false
	}
	switch {
	case sub == mfFloatFormat && bits == 32:
		return channels, true, true
	case sub == mfPCMFormat && bits == 16:
		return channels, false, true
	}
	return 0, false, false
}

// sameFormat says whether two types carry the same samples, so one can pass through as the other.
func sameFormat(a, b *comObject) bool {
	ac, af, aok := pcmFormat(a)
	bc, bf, bok := pcmFormat(b)
	var ar, br uint32
	a.call(mfGetUINT32, uintptr(unsafe.Pointer(&mfAudioRate)), uintptr(unsafe.Pointer(&ar)))
	b.call(mfGetUINT32, uintptr(unsafe.Pointer(&mfAudioRate)), uintptr(unsafe.Pointer(&br)))
	return aok && bok && ac == bc && af == bf && ar == br
}

// availableType offers the other side's type, as a pass-through can only output what it takes.
func (t *monoTransform) availableType(id, index uint32, out **comObject, output bool) uintptr {
	if id != 0 {
		return mfInvalidStreamNumber
	}
	if out == nil {
		return ePointer
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	other := t.out
	if output {
		other = t.in
	}
	if other == nil {
		if output {
			return mfTransformTypeNotSet
		}
		return offeredPCM(index, out)
	}
	if index > 0 {
		return mfNoMoreTypes
	}
	other.addRef()
	*out = other
	return sOK
}

// offeredPCM creates the type at index of those the transform takes before either side is set: floats, then 16-bit integers, of any rate and channels. IMFTransform lets a transform answer E_NOTIMPL here instead, but the Media Engine then fails the source with that error.
func offeredPCM(index uint32, out **comObject) uintptr {
	formats := [...]struct {
		sub  *guid
		bits uintptr
	}{{&mfFloatFormat, 32}, {&mfPCMFormat, 16}}
	if index >= uint32(len(formats)) {
		return mfNoMoreTypes
	}
	var mt *comObject
	if hr, _, _ := mfCreateMediaType.Call(uintptr(unsafe.Pointer(&mt))); failed(hr) {
		return hr
	}
	for _, hr := range []uintptr{
		mt.call(mfSetGUID, uintptr(unsafe.Pointer(&mfMajorType)), uintptr(unsafe.Pointer(&mfAudioType))),
		mt.call(mfSetGUID, uintptr(unsafe.Pointer(&mfSubtype)), uintptr(unsafe.Pointer(formats[index].sub))),
		mt.call(mfSetUINT32, uintptr(unsafe.Pointer(&mfAudioBits)), formats[index].bits),
	} {
		if failed(hr) {
			mt.release()
			return hr
		}
	}
	*out = mt
	return sOK
}

func (t *monoTransform) setType(id uint32, mt *comObject, flags uint32, output bool) uintptr {
	if id != 0 {
		return mfInvalidStreamNumber
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pending != nil {
		return mfTransformCannotChangeTypes
	}
	if mt == nil {
		if flags&mftSetTypeTestOnly == 0 {
			if output {
				t.setOut(nil)
			} else {
				t.setIn(nil)
			}
		}
		return sOK
	}
	channels, float, ok := pcmFormat(mt)
	if !ok {
		return mfInvalidMediaType
	}
	if output && t.in != nil && !sameFormat(t.in, mt) {
		return mfInvalidMediaType
	}
	if flags&mftSetTypeTestOnly != 0 {
		return sOK
	}
	if output {
		t.setOut(mt)
		return sOK
	}
	t.setIn(mt)
	t.channels, t.float = channels, float
	// A new input format the output no longer matches unsets the output.
	if t.out != nil && !sameFormat(t.out, mt) {
		t.setOut(nil)
	}
	return sOK
}

func (t *monoTransform) currentType(id uint32, out **comObject, output bool) uintptr {
	if id != 0 {
		return mfInvalidStreamNumber
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	mt := t.in
	if output {
		mt = t.out
	}
	if mt == nil {
		return mfTransformTypeNotSet
	}
	mt.addRef()
	*out = mt
	return sOK
}

func (t *monoTransform) processInput(id uint32, sample *comObject) uintptr {
	if id != 0 {
		return mfInvalidStreamNumber
	}
	if sample == nil {
		return ePointer
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.in == nil || t.out == nil {
		return mfTransformTypeNotSet
	}
	if t.pending != nil {
		return mfNotAccepting
	}
	sample.addRef()
	t.pending = sample
	return sOK
}

func (t *monoTransform) processOutput(count uint32, buffers *mftOutputBuffer, status *uint32) uintptr {
	if count != 1 || buffers == nil || status == nil {
		return ePointer
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	*status = 0
	if t.pending == nil {
		return mfTransformNeedMoreInput
	}
	sample := t.pending
	t.pending = nil
	if t.mono.Load() && t.channels > 1 {
		mixSampleToMono(sample, t.channels, t.float)
	}
	// The sample's reference goes to the caller.
	buffers.sample, buffers.status = sample, 0
	return sOK
}

// mixSampleToMono gives every channel of each of sample's frames their average, in place.
func mixSampleToMono(sample *comObject, channels uint32, float bool) {
	var buffer *comObject
	if failed(sample.call(mfSampleBuffer, uintptr(unsafe.Pointer(&buffer)))) || buffer == nil {
		return
	}
	defer buffer.release()
	var data *byte
	var size uint32
	if failed(buffer.call(mfBufferLock, uintptr(unsafe.Pointer(&data)), 0, uintptr(unsafe.Pointer(&size)))) || data == nil {
		return
	}
	defer buffer.call(mfBufferUnlock)
	if float {
		mixToMono(unsafe.Slice((*float32)(unsafe.Pointer(data)), size/4), int(channels))
	} else {
		mixToMono(unsafe.Slice((*int16)(unsafe.Pointer(data)), size/2), int(channels))
	}
}

// mixToMono gives every channel of each interleaved frame of samples their average.
func mixToMono[T float32 | int16](samples []T, channels int) {
	for f := 0; f+channels <= len(samples); f += channels {
		var sum float32
		for _, s := range samples[f : f+channels] {
			sum += float32(s)
		}
		avg := T(sum / float32(channels))
		for c := range channels {
			samples[f+c] = avg
		}
	}
}
