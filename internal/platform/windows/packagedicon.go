//go:build windows && !nsgo_steam && !nsgo_noupdates

package windows

import (
	"encoding/binary"
	"strings"
	"unsafe"
)

var (
	findResourceW  = kernel32.NewProc("FindResourceW")
	loadResource   = kernel32.NewProc("LoadResource")
	lockResource   = kernel32.NewProc("LockResource")
	sizeofResource = kernel32.NewProc("SizeofResource")
)

const (
	rtIcon      = 3  // RT_ICON
	rtGroupIcon = 14 // RT_GROUP_ICON
	// appIconGroup is the icon group of an app nsgo builds, which its windows show too.
	appIconGroup = 1
)

// moduleIcon is the largest image of module's icon, 0 for the running executable, as a PNG, the format nsgo build writes them in. It is nil without one.
func moduleIcon(module uintptr) []byte {
	icon := moduleResource(module, rtIcon, largestIcon(moduleResource(module, rtGroupIcon, appIconGroup)))
	if !strings.HasPrefix(string(icon), "\x89PNG\r\n\x1a\n") {
		return nil
	}
	return icon
}

// largestIcon is the ID of the icon with the widest image that group, an RT_GROUP_ICON resource, lists, 0 for none: after a header of 6 bytes each has 14, its width in the first, 0 for 256, and its ID in the last two.
func largestIcon(group []byte) (id uintptr) {
	const header, entry = 6, 14
	widest := 0
	for len(group) >= header+entry {
		e := group[header : header+entry]
		width := int(e[0])
		if width == 0 {
			width = 256
		}
		if width > widest {
			widest, id = width, uintptr(binary.LittleEndian.Uint16(e[12:]))
		}
		group = group[entry:]
	}
	return id
}

// moduleResource is a copy of module's resource of type kind named id, nil without one.
func moduleResource(module, kind, id uintptr) []byte {
	if id == 0 {
		return nil
	}
	info, _, _ := findResourceW.Call(module, id, kind)
	if info == 0 {
		return nil
	}
	size, _, _ := sizeofResource.Call(module, info)
	handle, _, _ := loadResource.Call(module, info)
	if size == 0 || handle == 0 {
		return nil
	}
	data, _, _ := lockResource.Call(handle)
	if data == 0 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&data))), size)...)
}
