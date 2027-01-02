package syslocale

import (
	"strings"
	"syscall"
	"unsafe"
)

const (
	// localeNameMaxLength is LOCALE_NAME_MAX_LENGTH, in UTF-16 units with the terminating NUL.
	localeNameMaxLength = 85
	muiLanguageName     = 0x8
	localeSISO3166      = 0x5A // LOCALE_SISO3166CTRYNAME
	localeSParent       = 0x6D // LOCALE_SPARENT
)

var (
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	getUserDefaultLocaleName    = kernel32.NewProc("GetUserDefaultLocaleName")
	getUserPreferredUILanguages = kernel32.NewProc("GetUserPreferredUILanguages")
	getLocaleInfoEx             = kernel32.NewProc("GetLocaleInfoEx")
)

// System returns the user's locale as a BCP 47 tag, such as "en-US": the language they read Windows in, in the region whose formats they chose.
func System() string {
	var buf [localeNameMaxLength]uint16
	if n, _, _ := getUserDefaultLocaleName.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); n == 0 {
		return displayLanguage()
	}
	// An alternate sort order follows an underscore, as in "de-DE_phoneb".
	format, _, _ := strings.Cut(syscall.UTF16ToString(buf[:]), "_")
	return combine(format, displayLanguage(), localeInfo)
}

// displayLanguage returns the first language Windows shows its own words in to this user, "" when it names none.
func displayLanguage() string {
	var count, size uint32
	if ok, _, _ := getUserPreferredUILanguages.Call(muiLanguageName, uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&size))); ok == 0 || size == 0 {
		return ""
	}
	buf := make([]uint16, size)
	if ok, _, _ := getUserPreferredUILanguages.Call(muiLanguageName, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 || count == 0 {
		return ""
	}
	// The names are NUL-terminated one after the other; UTF16ToString stops at the first.
	return syscall.UTF16ToString(buf)
}

// localeInfo returns what Windows says about the locale named tag, "" when it knows none.
func localeInfo(tag string, info uint32) string {
	name, err := syscall.UTF16PtrFromString(tag)
	if err != nil {
		return ""
	}
	var buf [localeNameMaxLength]uint16
	if n, _, _ := getLocaleInfoEx.Call(uintptr(unsafe.Pointer(name)), uintptr(info), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

// combine returns the locale of display, the language Windows is shown in, in the region of format, the locale of the user's regional format. Formats of the same language and script are the locale as they are: they tell the variant apart, as en-GB does under an en-US display.
//
// The parent of a locale is its language with the script its region implies: zh-Hant of zh-TW, which zh-TW in the region US would lose.
func combine(format, display string, info func(tag string, info uint32) string) string {
	if display == "" {
		return format
	}
	language := info(display, localeSParent)
	if language == "" {
		language = display
	}
	if language == info(format, localeSParent) {
		return format
	}
	return localeTag(language, info(format, localeSISO3166))
}
