package syslocale

import (
	"runtime"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// loadFoundation loads the framework the classes below live in, which an app's backend loads as well but a process without one does not.
var loadFoundation = sync.OnceFunc(func() {
	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		panic(err)
	}
})

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func sel(name string) objc.SEL { return objc.RegisterName(name) }

// nsString returns an autoreleased NSString holding s.
func nsString(s string) objc.ID { return class("NSString").Send(sel("stringWithUTF8String:"), s) }

func goString(ns objc.ID) string {
	if ns == 0 {
		return ""
	}
	return objc.Send[string](ns, sel("UTF8String"))
}

// withPool runs fn on one OS thread inside an autorelease pool, as Foundation needs off the main thread.
func withPool(fn func()) {
	loadFoundation()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := class("NSAutoreleasePool").Send(sel("new"))
	defer pool.Send(sel("drain"))
	fn()
}

// System returns the user's locale as a BCP 47 tag, in the language they chose for this app in System Settings when they chose one.
func System() string {
	var tag string
	withPool(func() { tag, _ = Preferred() })
	return tag
}

// Preferred returns the user's locale as a BCP 47 tag, and their first preferred language, "" when the system names none. It needs an autorelease pool.
//
// NSLocale keeps the launch language. Read the user's languages from
// defaults instead, so following them again takes effect at once, even
// if the process launched while a language was pinned.
func Preferred() (tag, language string) {
	loadFoundation()
	current := class("NSLocale").Send(sel("currentLocale"))
	if lang := userLanguage(); lang != "" {
		return localeTag(lang, goString(current.Send(sel("countryCode")))), lang
	}
	id, _, _ := strings.Cut(goString(current.Send(sel("localeIdentifier"))), "@")
	return strings.ReplaceAll(id, "_", "-"), firstLanguage(class("NSLocale").Send(sel("preferredLanguages")))
}

func userLanguage() string {
	id := bundleID()
	if id == 0 {
		return ""
	}
	return preferredLanguage(standardDefaults(), id, nsString("NSGlobalDomain"))
}

// bundleID returns the app's bundle identifier, 0 for a process outside a bundle.
func bundleID() objc.ID {
	return class("NSBundle").Send(sel("mainBundle")).Send(sel("bundleIdentifier"))
}

func standardDefaults() objc.ID {
	return class("NSUserDefaults").Send(sel("standardUserDefaults"))
}

func preferredLanguage(defaults, appID, globalID objc.ID) string {
	prefs := readLanguagePreferences(defaults, appID)
	langs := prefs.languages
	if prefs.isPinned() {
		langs = prefs.saved
	}
	if lang := firstLanguage(langs); lang != "" {
		return lang
	}
	global := defaults.Send(sel("persistentDomainForName:"), globalID)
	return firstLanguage(global.Send(sel("objectForKey:"), nsString(appleLanguagesKey)))
}

func firstLanguage(langs objc.ID) string {
	if objc.Send[uint](langs, sel("count")) == 0 {
		return ""
	}
	return goString(langs.Send(sel("objectAtIndex:"), uint(0)))
}

const (
	appleLanguagesKey = "AppleLanguages"     // the app's launch languages
	pinnedLanguageKey = "NSGoLanguage"       // the single language NSGo last wrote
	savedLanguagesKey = "NSGoSavedLanguages" // the user's app languages before the pin
)

type languagePreferences struct {
	languages, pinned, saved objc.ID
}

func readLanguagePreferences(defaults, id objc.ID) languagePreferences {
	// The defaults search list would mistake the global languages for an
	// app-specific choice when the app has none.
	domain := defaults.Send(sel("persistentDomainForName:"), id)
	return languagePreferences{
		languages: domain.Send(sel("objectForKey:"), nsString(appleLanguagesKey)),
		pinned:    domain.Send(sel("objectForKey:"), nsString(pinnedLanguageKey)),
		saved:     domain.Send(sel("objectForKey:"), nsString(savedLanguagesKey)),
	}
}

func (p languagePreferences) isPinned() bool {
	// Settings can write a list starting with the same language as the pin.
	return p.pinned != 0 && objc.Send[uint](p.languages, sel("count")) == 1 &&
		objc.Send[bool](p.languages.Send(sel("objectAtIndex:"), uint(0)), sel("isEqualToString:"), p.pinned)
}

// PinLanguage keeps lang for what the system says in the app from its next launch, or gives the user's app languages back for "" or a pseudo locale. It needs an autorelease pool, and pins nothing outside a bundle.
func PinLanguage(lang string) {
	loadFoundation()
	if id := bundleID(); id != 0 {
		pinLanguage(standardDefaults(), id, lang)
	}
}

func pinLanguage(defaults, id objc.ID, lang string) {
	if lang == "en-XA" || lang == "ar-XB" { // i18n's pseudo locales
		lang = ""
	}
	prefs := readLanguagePreferences(defaults, id)
	owned := prefs.isPinned()
	set := sel("setObject:forKey:")
	remove := sel("removeObjectForKey:")
	if lang == "" {
		if prefs.pinned == 0 {
			return
		}
		if owned {
			if prefs.saved != 0 {
				defaults.Send(set, prefs.saved, nsString(appleLanguagesKey))
			} else {
				defaults.Send(remove, nsString(appleLanguagesKey))
			}
		}
		defaults.Send(remove, nsString(pinnedLanguageKey))
		if prefs.saved != 0 {
			defaults.Send(remove, nsString(savedLanguagesKey))
		}
		return
	}
	if owned {
		if lang == goString(prefs.pinned) {
			return
		}
	} else if prefs.languages != 0 {
		defaults.Send(set, prefs.languages, nsString(savedLanguagesKey))
	} else if prefs.saved != 0 {
		defaults.Send(remove, nsString(savedLanguagesKey))
	}
	pin := nsString(lang)
	langs := class("NSArray").Send(sel("arrayWithObject:"), pin)
	defaults.Send(set, langs, nsString(appleLanguagesKey))
	defaults.Send(set, pin, nsString(pinnedLanguageKey))
}
