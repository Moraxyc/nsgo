//go:build windows

package windows

// What keeps a RichEdit in rich text mode (richEditRich) to plain text where NSGo does not handle the text itself: drags into it and out of it, through the IRichEditOleCallback it asks about them.

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var iidRichEditOLECallback = parseGUID("00020d03-0000-0000-c000-000000000046")

// plainTextCallback is the IRichEditOleCallback of a richEditHost, which it is a part of and counts its references.
type plainTextCallback struct {
	vtbl *[13]uintptr
	host *richEditHost
}

var plainTextVtbl [13]uintptr

func init() {
	refuse := func(args int) uintptr {
		switch args {
		case 1:
			return syscall.NewCallback(func(_ *plainTextCallback) uintptr { return eNotImpl })
		case 2:
			return syscall.NewCallback(func(_ *plainTextCallback, _ uintptr) uintptr { return eNotImpl })
		case 4:
			return syscall.NewCallback(func(_ *plainTextCallback, _, _, _ uintptr) uintptr { return eNotImpl })
		}
		return syscall.NewCallback(func(_ *plainTextCallback, _, _, _, _ uintptr) uintptr { return eNotImpl })
	}
	plainTextVtbl = [13]uintptr{
		syscall.NewCallback(plainTextQueryInterface),
		syscall.NewCallback(func(c *plainTextCallback) uintptr { return reHostAddRef(c.host) }),
		syscall.NewCallback(func(c *plainTextCallback) uintptr { return reHostRelease(c.host) }),
		refuse(2), // GetNewStorage: it holds no objects
		refuse(4), // GetInPlaceContext
		refuse(2), // ShowContainerUI
		refuse(4), // QueryInsertObject
		refuse(2), // DeleteObject
		syscall.NewCallback(plainTextQueryAcceptData),
		refuse(2), // ContextSensitiveHelp
		syscall.NewCallback(plainTextGetClipboardData),
		refuse(4), // GetDragDropEffect: RichEdit's own
		refuse(5), // GetContextMenu
	}
}

// keepPlain has h's drags carry text alone.
func (h *richEditHost) keepPlain() {
	h.plain = plainTextCallback{vtbl: &plainTextVtbl, host: h}
	h.sendMessage(emSetOLECallback, 0, uintptr(unsafe.Pointer(&h.plain)))
}

func plainTextQueryInterface(c *plainTextCallback, iid *guid, out *unsafe.Pointer) uintptr {
	if out == nil {
		return ePointer
	}
	if iid != nil && (*iid == iidUnknown || *iid == iidRichEditOLECallback) {
		*out = unsafe.Pointer(c)
		reHostAddRef(c.host)
		return sOK
	}
	*out = nil
	return eNoInterface
}

// plainTextQueryAcceptData has RichEdit take the text of data, whatever else it holds, such as RTF.
func plainTextQueryAcceptData(_ *plainTextCallback, data *comObject, format *uint16, _, _, _ uintptr) uintptr {
	f := unicodeTextFormat()
	if data == nil || format == nil || data.call(dataQueryGetData, uintptr(unsafe.Pointer(&f))) != sOK {
		return eFail
	}
	*format = cfUnicodeText
	return sOK
}

// plainTextGetClipboardData gives RichEdit the text of a range as the data it drags, in place of its own, which holds the text's format too.
func plainTextGetClipboardData(c *plainTextCallback, chars *charRange, _ uintptr, out *unsafe.Pointer) uintptr {
	if chars == nil || out == nil {
		return ePointer
	}
	units := utf16.Encode([]rune(c.host.getText()))
	start := min(max(int(chars.cpMin), 0), len(units))
	end := min(max(int(chars.cpMax), start), len(units))
	if start == end {
		return eNotImpl
	}
	text := append(utf16.Encode([]rune(clipboardLines(string(utf16.Decode(units[start:end]))))), 0)
	f := unicodeTextFormat()
	m := stgMedium{tymed: tymedHGlobal, handle: allocHGlobalBytes(unsafe.Slice((*byte)(unsafe.Pointer(&text[0])), 2*len(text)))}
	if m.handle == 0 {
		return eOutOfMemory
	}
	d := newValueDataObject(0, 0, nil, nil)
	valueDataSetData(d, &f, &m, 1)
	*out = unsafe.Pointer(d)
	return sOK
}
