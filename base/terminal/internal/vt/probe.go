package vt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strconv"
	"unsafe"
)

// Kitty graphics a=q queries:
//
//   - Storeability probes (a=q without e=): the library validates a probe by
//     loading its image whole, then discarding it, so a probe with a dummy
//     payload -- the form programs use to ask whether graphics work at all --
//     always fails, though the image it declares could be stored and a real
//     transmission would succeed. The terminal therefore answers for the
//     declared image: OK when it could be stored (its payload aside), a
//     failure when it could not. The library's own reply is rewritten only
//     while feeding the byte that ends that probe; suppressed replies (q=1,
//     q=2), chunked probes (m=), image numbers (I=) and non-probe commands
//     stay the library's.
//   - Feature queries (a=q with e=): the pinned library predates e= and would
//     execute one as a storeability probe. At the sequence's terminator the
//     observer cancels the APC in the library -- leaving images, temp files,
//     shared memory and any chunked upload untouched -- and replies with the
//     queried action and non-default keys this terminal supports.

// probeDecision is what the observer promises for one a=q probe or feature
// query.
type probeDecision struct {
	id     uint32
	ok     bool
	reason probeReason
	reply  []byte
}

type probeReason int

const (
	probeStoreable probeReason = iota
	probeTooLarge              // dimensions beyond the library's or the limit's
	probeMedium                // a transmission medium not enabled
)

func (r probeReason) message() string {
	if r == probeTooLarge {
		return "EINVAL: dimensions too large"
	}
	return "EINVAL: unsupported medium"
}

// The observer's states across Writes: PTY reads split sequences at
// arbitrary bytes and carry several at once, so the state lives on the
// Terminal and only the escape structure is tracked.
const (
	scanGround = iota
	scanEsc
	scanEscIntermediate
	scanCSI
	scanOSC
	scanString // a DCS, SOS, PM or non-graphics APC string, to its ST
	scanAPC    // after ESC _, before the G that starts a graphics sequence
	scanCtrl   // a graphics sequence's control data, to ';' or ST
	scanPayload
)

const maxProbeControl = 4096

// maxFilePayload bounds the base64 of a file's path, which Windows limits to
// 32,767 UTF-16 units.
const maxFilePayload = 128 << 10

const (
	csiStart uint8 = iota
	csiPrivate
	csiIgnore
	csiNumber    // the digits of a first number
	csiNumberEnd // the semicolon after them
)

const (
	oscStart uint8 = iota
	osc2
	osc22
	osc22Payload
	osc22Overflow
	osc1 // then the other digits of 1337
	osc13
	osc133
	osc1337
	oscPicture
	oscIgnore
)

type scanEvent uint8

const (
	scanNone scanEvent = iota
	scanProbeEnd
	scanFeatureQuery
	scanMouseMode
	scanReset
	scanOSC22
	scanPicture  // a Sixel or iTerm2 picture is complete
	scanGraphics // XTSMGRAPHICS
	scanMoveRows // the final byte of IL, DL, SU, SD or RI
	scanScroll   // what else may scroll besides plain output: IND, NEL, REP, a graphics command, or a line feed within a sequence
	scanFile     // a graphics command ends whose file Effects.AllowFile allows
)

func (t *Terminal) resetScan() {
	t.scan, t.scanCtrl, t.scanAbandoned, t.activeProbe = scanGround, nil, false, nil
	t.pendingProbe = probeDecision{}
	t.csiState, t.csiParam, t.csiHasParam, t.csiMouseMode = csiStart, 0, false, false
	t.oscState, t.oscLen = oscStart, 0
	t.pic = picture{next: t.pic.next}
	t.checkMargins = false
}

// writeVT feeds p to libghostty-vt while observing Kitty graphics a=q probes,
// output that moves rows of the screen (see rowmove.go), mouse tracking mode transitions, RIS resets, OSC 22 pointer shapes, and the
// pictures the library does not know (see pictures.go).
// When a handled probe ends (at the ESC or 8-bit ST byte that triggers
// Ghostty's apc_end), bytes before it are fed with activeProbe nil, then that
// single byte is fed with activeProbe set so only that probe's reply can be
// rewritten. It never modifies p.
func (t *Terminal) writeVT(p []byte) {
	flushed := 0
	for i := 0; i < len(p); {
		if t.scan == scanGround {
			j := bytes.IndexByte(p[i:], 0x1b)
			end := i + j
			if j < 0 {
				end = len(p)
			}
			if end > i && t.losesRows() {
				if i > flushed {
					t.vtWrite(p[flushed:i])
				}
				chunk := p[i:end]
				t.scroll(chunk, func() { t.vtWrite(chunk) })
				flushed = end
			}
			if j < 0 {
				break
			}
			i = end + 1
			t.scan = scanEsc
			continue
		}
		t.scanFinal = t.scan
		ev := t.observe(p[i])
		switch ev {
		case scanProbeEnd:
			if t.effects.WritePTY != nil {
				if i > flushed {
					t.vtWrite(p[flushed:i])
				}
				t.writeProbeEnd(p[i : i+1])
				flushed = i + 1
			} else {
				t.pendingProbe = probeDecision{}
			}
		case scanFeatureQuery:
			if i > flushed {
				t.vtWrite(p[flushed:i])
			}
			// Cancel the partial APC in libghostty-vt so it neither runs a
			// storeability load nor disturbs a chunked upload in progress,
			// then leave its parser in the state the terminator enters.
			if p[i] == 0x1b {
				t.vtWrite([]byte{0x18, 0x1b})
			} else {
				t.vtWrite([]byte{0x18})
			}
			flushed = i + 1
			reply := t.pendingProbe.reply
			t.pendingProbe = probeDecision{}
			if t.effects.WritePTY != nil && len(reply) > 0 {
				t.effects.WritePTY(reply)
			}
		case scanFile:
			if i > flushed {
				t.vtWrite(p[flushed:i])
			}
			one := p[i : i+1]
			t.scroll(nil, func() {
				t.setFileMediums(true)
				t.vtWrite(one)
				t.setFileMediums(false)
			})
			flushed = i + 1
		case scanMouseMode:
			t.vtWrite(p[flushed : i+1])
			flushed = i + 1
			t.syncMouseTracking()
		case scanReset:
			t.vtWrite(p[flushed : i+1])
			flushed = i + 1
			t.resetMouseShape()
			t.pic = picture{next: t.pic.next}
			t.resetMargins()
		case scanPicture:
			t.vtWrite(p[flushed : i+1])
			flushed = i + 1
			t.scroll(nil, t.showPicture)
		case scanGraphics:
			t.vtWrite(p[flushed : i+1])
			flushed = i + 1
			t.answerGraphics(t.csiParams[0])
		case scanMoveRows:
			if t.tracked == 0 || t.effects.MoveRows == nil {
				break
			}
			if i > flushed {
				t.vtWrite(p[flushed:i])
				flushed = i
			}
			if m, moves := t.rowMove(p[i]); moves && !t.AltScreen() {
				one := p[i : i+1]
				t.effects.MoveRows(m, func() { t.vtWrite(one) })
				flushed = i + 1
			}
		case scanScroll:
			if t.losesRows() {
				if i > flushed {
					t.vtWrite(p[flushed:i])
				}
				one := p[i : i+1]
				t.scroll(nil, func() { t.vtWrite(one) })
				flushed = i + 1
			}
		case scanOSC22:
			before := t.rawMouseShape()
			t.vtWrite(p[flushed : i+1])
			flushed = i + 1
			t.applyOSC22(before)
		}
		i++
		if t.checkMargins && t.scan == scanGround {
			t.checkMargins = false
			if i > flushed {
				t.vtWrite(p[flushed:i])
				flushed = i
			}
			// They are read once the primary screen, whose rows are tracked,
			// shows, and not each time a program sets them on the other.
			if t.marginsStale && !t.AltScreen() {
				t.readMargins()
			}
		}
	}
	if flushed < len(p) {
		t.vtWrite(p[flushed:])
	}
}

func (t *Terminal) vtWrite(p []byte) {
	call(fnTerminalVTWrite, t.h, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)))
}

func (t *Terminal) writeProbeEnd(b []byte) {
	t.activeProbe = &t.pendingProbe
	defer func() {
		t.activeProbe = nil
		t.pendingProbe = probeDecision{}
	}()
	t.vtWrite(b)
}

func (t *Terminal) observe(b byte) scanEvent {
	abort := b == 0x18 || b == 0x1a // CAN, SUB end a sequence
	if b >= '\n' && b <= '\f' && (t.scan == scanEsc || t.scan == scanEscIntermediate || t.scan == scanCSI) {
		return scanScroll // it takes effect, and the sequence goes on
	}
	switch t.scan {
	case scanGround:
		if b == 0x1b {
			t.scan = scanEsc
		}
	case scanEsc:
		if t.pic.ending {
			if b == '\\' {
				t.scan = scanGround
				return scanPicture
			}
			t.pic.drop()
		}
		if b == 'c' {
			t.scan = scanGround
			return scanReset
		}
		if b == 'M' {
			t.scan = scanGround
			return scanMoveRows
		}
		if b == 'D' || b == 'E' {
			t.scan = scanGround
			return scanScroll
		}
		t.enterEsc(b)
	case scanEscIntermediate:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x1b:
			t.scan = scanEsc
		case b >= 0x30 && b <= 0x7e:
			t.scan = scanGround
			if b == '8' { // DECALN resets the margins
				t.marginsStale, t.checkMargins = true, true
			}
		}
	case scanCSI:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x1b:
			t.scan = scanEsc
		case b >= 0x40 && b <= 0x7e:
			t.scan = scanGround
			if t.csiState == csiPrivate && (b == 'h' || b == 'l' || b == 'r') {
				if t.csiHasParam && isMouseTrackingParam(t.csiParam) {
					t.csiMouseMode = true
				}
				if b == 'r' && !t.csiHasParam {
					t.csiMouseMode = true
				}
				t.observeCSIParam()
				t.checkMargins = t.marginsStale // it may have left the alternate screen
				if t.csiSixel&sixelDisplay != 0 {
					t.pic.display = b == 'h'
				}
				if t.csiSixel&sixelRight != 0 {
					t.pic.right = b == 'h'
				}
				if t.csiMouseMode {
					return scanMouseMode
				}
			}
			if t.csiState == csiPrivate && b == 'S' {
				t.observeCSIParam()
				return scanGraphics
			}
			switch b {
			case 'L', 'M', 'S', 'T':
				return scanMoveRows
			case 'b':
				return scanScroll
			case 'p', 'r', 's': // DECSTR, DECSTBM and DECSLRM, among others
				if t.csiState != csiPrivate {
					t.marginsStale, t.checkMargins = true, true
				}
			}
		default:
			t.observeCSIByte(b)
		}
	case scanOSC:
		switch {
		case abort:
			t.scan = scanGround
			t.pic.drop()
		case b == 0x07:
			t.scan = scanGround
			if t.oscState == osc22Payload {
				return scanOSC22
			}
			if t.pic.kind == pictureFile {
				return scanPicture
			}
		case b == 0x1b:
			t.scan = scanEsc
			t.pic.ending = t.pic.kind == pictureFile
			if t.oscState == osc22Payload {
				return scanOSC22
			}
		default:
			t.observeOSCByte(b)
		}
	case scanString:
		switch {
		case b == 0x9c && t.pic.kind == pictureSixel:
			t.scan = scanGround
			return scanPicture
		case abort, b == 0x9c:
			t.scan = scanGround
			t.pic.drop()
		case b == 0x1b:
			t.scan = scanEsc
			if t.pic.ending = t.pic.kind == pictureSixel; !t.pic.ending {
				t.pic.drop()
			}
		default:
			t.collectPicture(b)
		}
	case scanAPC:
		switch {
		case abort, b == 0x9c:
			t.scan = scanGround
		case b >= 0x80 && b <= 0x9f:
			t.enterC1(b)
		case b >= 0xa0:
			// Ignored inside an APC string by the VT parser.
		case b == 'G':
			t.scan, t.scanCtrl, t.scanAbandoned, t.scanFile = scanCtrl, t.scanCtrl[:0], false, false
		case b == 0x1b:
			t.scan = scanEsc
		default:
			t.scan = scanString
		}
	case scanCtrl:
		switch {
		case abort:
			t.scan = scanGround
		case b == ';':
			t.scan = scanPayload
			t.scanFile = t.effects.AllowFile != nil && namesFile(t.scanCtrl)
			t.scanPath = t.scanPath[:0]
		case b == 0x1b, b == 0x9c:
			if b == 0x1b {
				t.scan = scanEsc
			} else {
				t.scan = scanGround
			}
			return t.endKittyAPC()
		case b >= 0x80 && b <= 0x9f:
			t.enterC1(b)
		case b >= 0xa0:
			// Ignored inside an APC string by the VT parser.
		case t.scanAbandoned:
			// Beyond the cap: tracked no further, but the sequence
			// still has to be consumed to its ST.
		case len(t.scanCtrl) >= maxProbeControl:
			t.scanAbandoned, t.scanCtrl = true, nil
		default:
			t.scanCtrl = append(t.scanCtrl, b)
		}
	case scanPayload:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x1b, b == 0x9c:
			if b == 0x1b {
				t.scan = scanEsc
			} else {
				t.scan = scanGround
			}
			return t.endKittyAPC()
		case b >= 0x80 && b <= 0x9f:
			t.enterC1(b)
		case t.scanFile && b < 0x80 && len(t.scanPath) <= maxFilePayload:
			t.scanPath = append(t.scanPath, b)
		}
	}
	return scanNone
}

// enterC1 updates the scanner when a C1 control byte (0x80..0x9f other than
// 0x9c ST) aborts an APC string in libghostty-vt's VT parser.
func (t *Terminal) enterC1(b byte) {
	switch b {
	case 0x90:
		t.scan = scanString
		t.beginPicture(pictureHeader)
	case 0x98, 0x9e:
		t.scan = scanString
	case 0x9b:
		t.scan = scanCSI
		t.csiState, t.csiParam, t.csiHasParam, t.csiMouseMode = csiStart, 0, false, false
		t.csiParams, t.csiCount, t.csiSixel = [3]int{}, 0, 0
	case 0x9d:
		t.scan = scanOSC
		t.oscState, t.oscLen = oscStart, 0
	case 0x9f:
		t.scan = scanAPC
	default:
		t.scan = scanGround
	}
}

// namesFile reports whether a graphics command's payload is a file's path (t=f
// and t=t). The library reads the file by the path in the one command, also with
// more chunks to come (m=1).
func namesFile(ctrl []byte) bool {
	medium := controlValues(ctrl)['t']
	return medium == "f" || medium == "t"
}

// allowsFile asks Effects.AllowFile about the path of the command that ends.
func (t *Terminal) allowsFile() bool {
	if len(t.scanPath) > maxFilePayload {
		return false
	}
	path, err := base64.StdEncoding.DecodeString(string(t.scanPath))
	if err != nil {
		if path, err = base64.RawStdEncoding.DecodeString(string(t.scanPath)); err != nil {
			return false
		}
	}
	return t.effects.AllowFile(string(path))
}

func (t *Terminal) endKittyAPC() scanEvent {
	if t.scanAbandoned {
		return scanScroll
	}
	if reply, ok := t.decideFeatureQuery(t.scanCtrl); ok {
		t.pendingProbe = probeDecision{reply: reply}
		return scanFeatureQuery
	}
	if d, ok := t.decideProbe(t.scanCtrl); ok {
		t.pendingProbe = d
		return scanProbeEnd
	}
	if t.scanFile && t.allowsFile() {
		return scanFile
	}
	return scanScroll
}

// enterEsc updates the scanner for the byte after an ESC in ground state.
func (t *Terminal) enterEsc(b byte) {
	switch {
	case b == '[':
		t.scan = scanCSI
		t.csiState, t.csiParam, t.csiHasParam, t.csiMouseMode = csiStart, 0, false, false
		t.csiParams, t.csiCount, t.csiSixel = [3]int{}, 0, 0
	case b == ']':
		t.scan = scanOSC
		t.oscState, t.oscLen = oscStart, 0
	case b == 'P':
		t.scan = scanString
		t.beginPicture(pictureHeader)
	case b == 'X', b == '^':
		t.scan = scanString
	case b == '_':
		t.scan = scanAPC
	case b == 0x1b:
		t.scan = scanEsc
	case b >= 0x20 && b <= 0x2f:
		t.scan = scanEscIntermediate
	default:
		t.scan = scanGround
	}
}

func (t *Terminal) observeCSIByte(b byte) {
	if b < 0x20 {
		return
	}
	digit := b >= '0' && b <= '9'
	switch t.csiState {
	case csiStart, csiNumber:
		switch {
		case digit:
			t.csiState = csiNumber
			if t.csiParam < 10000 {
				t.csiParam = t.csiParam*10 + int(b-'0')
			}
		case b == ';':
			t.csiState = csiNumberEnd
		case b == '?' && t.csiState == csiStart:
			t.csiState = csiPrivate
		default:
			t.csiState = csiIgnore
		}
	case csiNumberEnd:
		t.csiState = csiIgnore
	case csiPrivate:
		switch {
		case digit:
			t.csiHasParam = true
			if t.csiParam < 10000 {
				t.csiParam = t.csiParam*10 + int(b-'0')
			}
		case b == ';':
			if t.csiHasParam && isMouseTrackingParam(t.csiParam) {
				t.csiMouseMode = true
			}
			t.observeCSIParam()
			t.csiParam, t.csiHasParam = 0, false
		default:
			t.csiState = csiIgnore
		}
	}
}

// The modes of Sixel in csiSixel: display mode (80), in which a picture neither scrolls nor moves the cursor, and the one that leaves the cursor to the right of a picture (8452).
const (
	sixelDisplay uint8 = 1 << iota
	sixelRight
)

// observeCSIParam takes the number a private CSI sequence just ended.
func (t *Terminal) observeCSIParam() {
	switch t.csiParam {
	case 3, 69: // DECCOLM and the mode of DECSLRM reset margins
		t.marginsStale = true
	case 80:
		t.csiSixel |= sixelDisplay
	case 8452:
		t.csiSixel |= sixelRight
	}
	if t.csiCount < len(t.csiParams) {
		t.csiParams[t.csiCount] = t.csiParam
		t.csiCount++
	}
}

func (t *Terminal) observeOSCByte(b byte) {
	switch t.oscState {
	case oscStart:
		switch b {
		case '1':
			t.oscState = osc1
		case '2':
			t.oscState = osc2
		default:
			t.oscState = oscIgnore
		}
	case osc1, osc13, osc133, osc1337:
		if b != "337;"[t.oscState-osc1] {
			t.oscState = oscIgnore
			break
		}
		if t.oscState++; t.oscState == oscPicture {
			t.beginPicture(pictureFile)
		}
	case oscPicture:
		t.collectPicture(b)
	case osc2:
		if b == '2' {
			t.oscState = osc22
		} else {
			t.oscState = oscIgnore
		}
	case osc22:
		if b == ';' {
			t.oscState = osc22Payload
			t.oscLen = 0
		} else {
			t.oscState = oscIgnore
		}
	case osc22Payload:
		if int(t.oscLen) < len(t.oscBuf) {
			t.oscBuf[t.oscLen] = b
			t.oscLen++
		} else {
			t.oscState = osc22Overflow
		}
	}
}

// controlValues splits graphics control data into its key=value pairs.
func controlValues(ctrl []byte) map[byte]string {
	values := map[byte]string{}
	for pair := range bytes.SplitSeq(ctrl, []byte(",")) {
		k, v, found := bytes.Cut(pair, []byte("="))
		if len(k) != 1 || !found {
			continue
		}
		values[k[0]] = string(v)
	}
	return values
}

func controlUint(values map[byte]string, key byte) (n uint64, present, parsed bool) {
	v, present := values[key]
	if !present {
		return 0, false, false
	}
	n, err := strconv.ParseUint(v, 10, 64)
	return n, true, err == nil
}

// decideProbe returns the answer a probe's declared image earns, when the
// probe is one this layer answers at all.
func (t *Terminal) decideProbe(ctrl []byte) (probeDecision, bool) {
	values := controlValues(ctrl)
	if values['a'] != "q" {
		return probeDecision{}, false
	}
	if _, has := values['e']; has {
		return probeDecision{}, false // a feature query: not a storeability probe
	}
	// Suppression (q), chunking (m), and image number (I, mutually
	// exclusive with i) stay the library's.
	for _, key := range []byte{'q', 'm', 'I'} {
		if n, present, parsed := controlUint(values, key); present && (!parsed || n != 0) {
			return probeDecision{}, false
		}
	}
	if o, has := values['o']; has && o != "z" {
		return probeDecision{}, false
	}
	id, present, parsed := controlUint(values, 'i')
	if !present || !parsed || id == 0 || id > 0xffffffff {
		return probeDecision{}, false
	}
	// Bytes per pixel of the declared format. A format the library
	// lacks (indexed 8 and 16, or anything else) keeps the library's
	// own refusal rather than a promise it could not keep.
	bpp := uint64(4)
	var format uint64
	if f, present, parsed := controlUint(values, 'f'); present {
		if !parsed {
			return probeDecision{}, false
		}
		format = f
		switch f {
		case 0, 32, 100: // RGBA, RGBA, PNG (decoded to RGBA)
		case 24:
			bpp = 3
		default:
			return probeDecision{}, false
		}
	}
	medium := true
	switch values['t'] {
	case "", "d":
	case "f":
		medium = t.mediumFile
	case "t":
		medium = t.mediumTemp
	case "s":
		medium = t.mediumShared
	default:
		return probeDecision{}, false
	}
	if t.imageLimit == 0 {
		// With storage disabled the library answers no probe at all,
		// which already refuses it.
		return probeDecision{}, false
	}
	d := probeDecision{id: uint32(id), ok: true, reason: probeStoreable}
	switch {
	case !medium:
		d.ok, d.reason = false, probeMedium
	default:
		// Only dimensions declared together bound the pixel size, though
		// either axis past maxImageSide is always unstoreable. With one
		// absent, a PNG's dimensions come from its payload, which a
		// probe's is not validated; a bare probe asks only whether
		// storage exists.
		s, sPresent, sParsed := controlUint(values, 's')
		v, vPresent, vParsed := controlUint(values, 'v')
		if (sPresent && !sParsed) || (vPresent && !vParsed) {
			return probeDecision{}, false
		}
		if (sPresent && s > maxImageSide) || (vPresent && v > maxImageSide) {
			d.ok, d.reason = false, probeTooLarge
		} else if sPresent && vPresent {
			if s == 0 || v == 0 {
				if format != 100 {
					d.ok, d.reason = false, probeTooLarge
				}
			} else if size := s * v * bpp; size > t.imageLimit || size > maxImageBytes {
				d.ok, d.reason = false, probeTooLarge
			}
		}
	}
	return d, true
}

// rewriteProbeReply answers the active probe instead of the library, when
// the library's answer disagrees with what the declared image earns.
// p is a reply the library wrote, valid only for this call; a rewritten
// reply is a fresh slice. Anything but exactly one graphics reply
// matching the active probe passes unchanged.
func (t *Terminal) rewriteProbeReply(p []byte) []byte {
	d := t.activeProbe
	if d == nil || len(p) < 6 ||
		!bytes.HasPrefix(p, []byte("\x1b_G")) || !bytes.HasSuffix(p, []byte("\x1b\\")) ||
		bytes.Count(p, []byte("\x1b_G")) != 1 {
		return p
	}
	semi := bytes.IndexByte(p, ';')
	if semi < 0 {
		return p
	}
	msg := p[semi+1 : len(p)-2]
	if bytes.IndexByte(msg, 0x1b) >= 0 {
		return p
	}
	values := controlValues(p[3:semi])
	id, present, parsed := controlUint(values, 'i')
	if !present || !parsed || id != uint64(d.id) {
		return p
	}
	t.activeProbe = nil
	switch {
	case d.ok && string(msg) != "OK":
		return concatReply(p[:semi+1], "OK")
	case !d.ok && string(msg) == "OK":
		return concatReply(p[:semi+1], d.reason.message())
	default:
		return p
	}
}

func concatReply(prefix []byte, msg string) []byte {
	out := make([]byte, 0, len(prefix)+len(msg)+2)
	out = append(out, prefix...)
	out = append(out, msg...)
	return append(out, "\x1b\\"...)
}

type kittyVal struct {
	u      uint32 // an unsigned key's value
	s      int32  // a signed key's value (z, H, V)
	ch     byte
	isChar bool
}

type kittyKV struct {
	vals    [52]kittyVal
	present uint64
}

func kittyKeyIndex(b byte) (uint, bool) {
	switch {
	case b >= 'a' && b <= 'z':
		return uint(b - 'a'), true
	case b >= 'A' && b <= 'Z':
		return uint(26 + b - 'A'), true
	default:
		return 0, false
	}
}

func (kv *kittyKV) has(key byte) bool {
	idx, ok := kittyKeyIndex(key)
	return ok && kv.present&(1<<idx) != 0
}

func (kv *kittyKV) get(key byte) kittyVal {
	idx, _ := kittyKeyIndex(key)
	return kv.vals[idx]
}

func (kv *kittyKV) char(key byte) (byte, bool) {
	idx, ok := kittyKeyIndex(key)
	if !ok || kv.present&(1<<idx) == 0 || !kv.vals[idx].isChar {
		return 0, false
	}
	return kv.vals[idx].ch, true
}

func (kv *kittyKV) uint(key byte) (uint32, bool) {
	idx, ok := kittyKeyIndex(key)
	if !ok || kv.present&(1<<idx) == 0 || kv.vals[idx].isChar {
		return 0, false
	}
	return kv.vals[idx].u, true
}

func (kv *kittyKV) sint(key byte) (int32, bool) {
	idx, ok := kittyKeyIndex(key)
	if !ok || kv.present&(1<<idx) == 0 || kv.vals[idx].isChar {
		return 0, false
	}
	return kv.vals[idx].s, true
}

func (kv *kittyKV) setChar(key, ch byte) {
	if idx, ok := kittyKeyIndex(key); ok {
		kv.vals[idx] = kittyVal{ch: ch, isChar: true}
		kv.present |= 1 << idx
	}
}

func (kv *kittyKV) setUint(key byte, v uint32) {
	if idx, ok := kittyKeyIndex(key); ok {
		kv.vals[idx] = kittyVal{u: v}
		kv.present |= 1 << idx
	}
}

func (kv *kittyKV) setSint(key byte, v int32) {
	if idx, ok := kittyKeyIndex(key); ok {
		kv.vals[idx] = kittyVal{s: v}
		kv.present |= 1 << idx
	}
}

func isASCIILetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func parseKittyVal(key byte, v []byte) (kittyVal, bool) {
	if len(v) == 1 && isASCIILetter(v[0]) {
		return kittyVal{ch: v[0], isChar: true}, true
	}
	switch key {
	case 'z', 'H', 'V':
		n, ok := parseDecimalInt32(v)
		if !ok {
			return kittyVal{}, false
		}
		return kittyVal{s: n}, true
	default:
		n, ok := parseDecimalUint32(v)
		if !ok {
			return kittyVal{}, false
		}
		return kittyVal{u: n}, true
	}
}

func parseDecimalUint32(v []byte) (uint32, bool) {
	if len(v) == 0 {
		return 0, false
	}
	for _, b := range v {
		if b < '0' || b > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(string(v), 10, 32)
	return uint32(n), err == nil
}

func parseDecimalInt32(v []byte) (int32, bool) {
	digits := v
	if len(digits) > 0 && digits[0] == '-' {
		digits = digits[1:]
	}
	if len(digits) == 0 {
		return 0, false
	}
	for _, b := range digits {
		if b < '0' || b > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(string(v), 10, 32)
	return int32(n), err == nil
}

func isDeleteAction(b byte) bool {
	switch b {
	case 'a', 'A', 'i', 'I', 'n', 'N', 'c', 'C', 'f', 'F', 'p', 'P', 'q', 'Q', 'r', 'R', 'x', 'X', 'y', 'Y', 'z', 'Z':
		return true
	default:
		return false
	}
}

// decideFeatureQuery handles Kitty graphics feature queries (a=q with e=),
// returning ok=true whenever ctrl is an a=q command carrying an e= key so
// libghostty-vt never runs it as a storeability probe. A nil reply means the
// query produces no output (storage disabled, malformed control block, missing
// image ID, or suppressed by q=).
func (t *Terminal) decideFeatureQuery(ctrl []byte) (reply []byte, ok bool) {
	if len(ctrl) == 0 {
		return nil, false
	}
	var kv kittyKV
	var lastA []byte
	hasA, hasE, malformed := false, false, false
	for pair := range bytes.SplitSeq(ctrl, []byte(",")) {
		k, v, found := bytes.Cut(pair, []byte("="))
		if !found || len(k) == 0 {
			malformed = true
			continue
		}
		if len(k) == 1 {
			switch k[0] {
			case 'a':
				hasA, lastA = true, v
			case 'e':
				hasE = true
			}
		}
		if len(v) == 0 {
			malformed = true
			continue
		}
		if len(k) != 1 {
			continue
		}
		idx, isLetter := kittyKeyIndex(k[0])
		if !isLetter {
			continue
		}
		parsed, valid := parseKittyVal(k[0], v)
		if !valid {
			malformed = true
			continue
		}
		kv.vals[idx] = parsed
		kv.present |= 1 << idx
	}
	if !hasA || string(lastA) != "q" || !hasE {
		return nil, false
	}
	if malformed || t.imageLimit == 0 {
		return nil, true
	}
	action, validAction := kv.char('e')
	if !validAction {
		return nil, true
	}
	var id, num, quiet uint32
	for _, hdr := range []struct {
		key byte
		dst *uint32
	}{
		{'i', &id},
		{'I', &num},
		{'q', &quiet},
		{'m', nil},
	} {
		if kv.has(hdr.key) {
			v, valid := kv.uint(hdr.key)
			if !valid {
				return nil, true
			}
			if hdr.dst != nil {
				*hdr.dst = v
			}
		}
	}
	if id > 0 && num > 0 {
		if quiet >= 2 {
			return nil, true
		}
		return fmt.Appendf(nil, "\x1b_Gi=%d,I=%d;EINVAL: image ID and number are mutually exclusive\x1b\\", id, num), true
	}
	if id == 0 || quiet >= 1 {
		return nil, true
	}

	var out kittyKV
	addNonZeroUint := func(keys string) {
		for i := range len(keys) {
			k := keys[i]
			if v, ok := kv.uint(k); ok && v != 0 {
				out.setUint(k, v)
			}
		}
	}
	addNonZeroSint := func(keys string) {
		for i := range len(keys) {
			k := keys[i]
			if v, ok := kv.sint(k); ok && v != 0 {
				out.setSint(k, v)
			}
		}
	}
	addExactUint := func(key byte, want uint32) {
		if v, ok := kv.uint(key); ok && v == want {
			out.setUint(key, v)
		}
	}
	addDisplay := func() {
		addNonZeroUint("pxywhXYcrPQ")
		addNonZeroSint("zHV")
		addExactUint('C', 1)
		addExactUint('U', 1)
	}

	switch action {
	case 't', 'T', 'q', 'f':
		if m, ok := kv.char('t'); ok {
			enabled := false
			switch m {
			case 'd':
				enabled = true
			case 'f':
				enabled = t.mediumFile
			case 't':
				enabled = t.mediumTemp
			case 's':
				enabled = t.mediumShared
			}
			if enabled {
				out.setChar('t', m)
			}
		}
		if o, ok := kv.char('o'); ok && o == 'z' {
			out.setChar('o', o)
		}
		if f, ok := kv.uint('f'); ok && (f == 24 || f == 32 || f == 100) {
			out.setUint('f', f)
		}
		for _, k := range []byte{'s', 'v'} {
			if v, ok := kv.uint(k); ok && v > 0 && v <= maxImageSide {
				out.setUint(k, v)
			}
		}
		addNonZeroUint("SO")
		addExactUint('N', 1)
		switch action {
		case 'f':
			addNonZeroUint("xycrY")
			addNonZeroSint("z")
			addExactUint('X', 1)
		case 'T':
			addDisplay()
		}
	case 'p':
		addDisplay()
	case 'd':
		dChar, hasD := kv.char('d')
		if kv.has('d') && (!hasD || !isDeleteAction(dChar)) {
			break
		}
		if hasD {
			out.setChar('d', dChar)
		}
		addNonZeroUint("pxy")
		addNonZeroSint("z")
		if hasD && (dChar == 'f' || dChar == 'F') {
			addNonZeroUint("r")
		}
	case 'a':
		if s, ok := kv.uint('s'); ok && s >= 1 && s <= 3 {
			out.setUint('s', s)
		}
		addNonZeroUint("vrc")
		addNonZeroSint("z")
	case 'c':
		addNonZeroUint("rcxywhXY")
		addExactUint('C', 1)
	default:
		return fmt.Appendf(nil, "\x1b_Gi=%d;OK\x1b\\", id), true
	}

	buf := fmt.Appendf(nil, "\x1b_Gi=%d,e=%c", id, action)
	const keyOrder = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	for i := range len(keyOrder) {
		k := keyOrder[i]
		if !out.has(k) {
			continue
		}
		v := out.get(k)
		buf = append(buf, ',', k, '=')
		switch {
		case v.isChar:
			buf = append(buf, v.ch)
		case k == 'z' || k == 'H' || k == 'V':
			buf = strconv.AppendInt(buf, int64(v.s), 10)
		default:
			buf = strconv.AppendUint(buf, uint64(v.u), 10)
		}
	}
	return append(buf, ";OK\x1b\\"...), true
}
