//go:build darwin

package apple

import (
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
	"github.com/nsgo-dev/nsgo/internal/syslocale"
)

var (
	machTime             func() uint64
	poolPushAddr         uintptr
	poolPopAddr          uintptr
	mainQueue            uintptr
	mainRunLoop          uintptr
	cfCommonModes        uintptr
	symCFRunLoopPerform  uintptr
	symCFRunLoopWakeUp   uintptr
	observerCreate       func(allocator uintptr, activities uint, repeats bool, order int, handler objc.Block) uintptr
	observerAdd          func(loop, observer uintptr, mode objc.ID)
	observerInvalidate   func(observer uintptr)
	observerRelease      func(observer uintptr)
	mainWork             objc.Block
	msgSend              uintptr
	setQOS               func(class uint32, priority int32) int32
	mainMu               sync.Mutex
	mainFuncs            []func()
	mainScheduled        bool
	selAddObserver       = sel("addObserverForName:object:queue:usingBlock:")
	selMainQueue         = sel("mainQueue")
	selCount             = sel("count")
	selObjectAtIndex     = sel("objectAtIndex:")
	selObjectForKey      = sel("objectForKey:")
	selBegin             = sel("begin")
	selSetDisableActions = sel("setDisableActions:")
	selCommit            = sel("commit")
	classCATransaction   objc.ID
)

func loadSystem(cf uintptr) {
	lib := load("/usr/lib/libSystem.B.dylib")
	purego.RegisterLibFunc(&machTime, lib, "mach_absolute_time")
	mainQueue = symbol(lib, "_dispatch_main_q")
	var cfRunLoopGetMain func() uintptr
	purego.RegisterLibFunc(&cfRunLoopGetMain, cf, "CFRunLoopGetMain")
	mainRunLoop = cfRunLoopGetMain()
	cfCommonModes = constant(cf, "kCFRunLoopCommonModes")
	symCFRunLoopPerform = symbol(cf, "CFRunLoopPerformBlock")
	symCFRunLoopWakeUp = symbol(cf, "CFRunLoopWakeUp")
	purego.RegisterLibFunc(&observerCreate, cf, "CFRunLoopObserverCreateWithHandler")
	purego.RegisterLibFunc(&observerAdd, cf, "CFRunLoopAddObserver")
	purego.RegisterLibFunc(&observerInvalidate, cf, "CFRunLoopObserverInvalidate")
	purego.RegisterLibFunc(&observerRelease, cf, "CFRelease")
	mainWork = objcblock.New(func(objc.Block) { runMainStep() })
	runtimeLib := load("/usr/lib/libobjc.A.dylib")
	poolPushAddr = symbol(runtimeLib, "objc_autoreleasePoolPush")
	poolPopAddr = symbol(runtimeLib, "objc_autoreleasePoolPop")
	msgSend = symbol(runtimeLib, "objc_msgSend")
	objectGetClass = symbol(runtimeLib, "object_getClass")
	purego.RegisterLibFunc(&setQOS, lib, "pthread_set_qos_class_self_np")
}

// qosUserInteractive is QOS_CLASS_USER_INTERACTIVE, the main thread's.
const qosUserInteractive = 0x21

// RaiseThread gives the calling OS thread the main thread's quality of
// service, as NSH gives its engine thread. The engine's thread turns input
// into frames; at the default class the system may run it on efficiency
// cores, and the quotes benchmark's commits took about 15% longer and
// varied with the machine's load.
func RaiseThread() { setQOS(qosUserInteractive, 0) }

// Msg sends sel to id with up to six arguments and a result that are
// objects, selectors, pointers, integers or booleans, through
// purego.SyscallN. objc.Send and ID.Send work each call out with
// reflection, which costs several times the message itself; what runs for
// every changed view of every frame sends with Msg.
func Msg(id objc.ID, sel objc.SEL, args ...uintptr) uintptr {
	switch len(args) {
	case 0:
		r, _, _ := purego.SyscallN(msgSend, uintptr(id), uintptr(sel))
		return r
	case 1:
		r, _, _ := purego.SyscallN(msgSend, uintptr(id), uintptr(sel), args[0])
		return r
	case 2:
		r, _, _ := purego.SyscallN(msgSend, uintptr(id), uintptr(sel), args[0], args[1])
		return r
	case 3:
		r, _, _ := purego.SyscallN(msgSend, uintptr(id), uintptr(sel), args[0], args[1], args[2])
		return r
	case 4:
		r, _, _ := purego.SyscallN(msgSend, uintptr(id), uintptr(sel), args[0], args[1], args[2], args[3])
		return r
	}
	var all [12]uintptr
	if len(args) > len(all)-2 {
		panic("apple: too many arguments to Msg")
	}
	all[0], all[1] = uintptr(id), uintptr(sel)
	n := 2 + copy(all[2:], args)
	r, _, _ := purego.SyscallN(msgSend, all[:n]...)
	return r
}

// MsgBool is Msg for a BOOL result.
func MsgBool(id objc.ID, sel objc.SEL, args ...uintptr) bool {
	return byte(Msg(id, sel, args...)) != 0
}

func scheduleMain() {
	purego.SyscallN(symCFRunLoopPerform, mainRunLoop, cfCommonModes, uintptr(mainWork))
	purego.SyscallN(symCFRunLoopWakeUp, mainRunLoop)
}

// OnMain runs fn on the main thread after what is queued there already.
// It never waits, so any goroutine may call it.
//
// Work is scheduled on the main CFRunLoop in kCFRunLoopCommonModes rather
// than _dispatch_main_q so a nested Cocoa modal or event-tracking run loop
// cannot stall queued peer closures or newly posted OnMain / OnMainSync work.
func OnMain(fn func()) {
	mainMu.Lock()
	mainFuncs = append(mainFuncs, fn)
	schedule := !mainScheduled
	if schedule {
		mainScheduled = true
	}
	mainMu.Unlock()
	if schedule {
		scheduleMain()
	}
}

// OnMainLoopEntry runs fn once, as the main run loop next starts to run in mode, before any work or event waiting there. stop takes fn back if it has not run. Both are for the main thread.
func OnMainLoopEntry(mode string, fn func()) (stop func()) {
	const entry = 1 // kCFRunLoopEntry
	block := objcblock.New(func(_ objc.Block, _, _ uintptr) { WithPool(fn) })
	observer := observerCreate(0, entry, false, 0, block)
	block.Release()
	observerAdd(mainRunLoop, observer, NSString(mode))
	return func() {
		observerInvalidate(observer)
		observerRelease(observer)
	}
}

// IsMainThread reports whether the caller is currently executing on the main thread.
func IsMainThread() bool {
	return objc.Send[bool](objc.ID(Class("NSThread")), objc.RegisterName("isMainThread"))
}

// OnMainSync runs fn on the main thread and waits until it returns. When the
// caller is already on the main thread, fn runs inline.
func OnMainSync(fn func()) {
	if IsMainThread() {
		fn()
		return
	}
	done := make(chan struct{})
	OnMain(func() {
		defer close(done)
		fn()
	})
	<-done
}

// runMainStep pops and runs a single queued main-thread closure, re-scheduling
// the run-loop wakeup beforehand when more closures remain so entering a nested
// run loop inside fn still lets subsequent closures execute.
func runMainStep() {
	mainMu.Lock()
	if len(mainFuncs) == 0 {
		mainScheduled = false
		mainMu.Unlock()
		return
	}
	fn := mainFuncs[0]
	mainFuncs[0] = nil
	mainFuncs = mainFuncs[1:]
	more := len(mainFuncs) > 0
	if !more {
		mainFuncs = nil
		mainScheduled = false
	}
	mainMu.Unlock()
	if more {
		scheduleMain()
	}
	WithPool(fn)
}

// runMain drains all currently queued main-thread closures inline. Unit tests
// that do not run the main CFRunLoop call it directly to flush OnMain work.
func runMain() {
	mainMu.Lock()
	fns := mainFuncs
	mainFuncs = nil
	mainScheduled = false
	mainMu.Unlock()
	for i, fn := range fns {
		fns[i] = nil
		fn()
	}
}

// withPool runs fn on one OS thread inside an autorelease pool, for
// Objective-C calls off the main thread.
func withPool(fn func()) {
	WithPool(fn)
}

func poolPush() uintptr {
	pool, _, _ := purego.SyscallN(poolPushAddr)
	return pool
}

func poolPop(pool uintptr) {
	purego.SyscallN(poolPopAddr, pool)
}

// WithPool runs fn on one OS thread inside an autorelease pool, for
// Objective-C calls off the main thread.
func WithPool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := poolPush()
	defer poolPop(pool)
	fn()
}

// CommitPool pairs an Objective-C autorelease pool with runtime.LockOSThread across separate Begin/End calls on the same goroutine (such as an engine surface's BeginCommit and EndCommit). Begin locks the OS thread before pushing the pool, and End pops the pool before unlocking the OS thread so push and pop always run on the same thread.
type CommitPool struct {
	depth int
	pool0 uintptr
	extra []uintptr
}

// Begin locks the calling goroutine to its OS thread and pushes an autorelease pool. Every Begin must be paired with End on the same goroutine.
func (p *CommitPool) Begin() {
	runtime.LockOSThread()
	pool := poolPush()
	if p.depth == 0 {
		p.pool0 = pool
	} else {
		p.extra = append(p.extra, pool)
	}
	p.depth++
}

// End pops the autorelease pool pushed by the matching Begin and unlocks the OS thread.
func (p *CommitPool) End() {
	if p.depth == 0 {
		return
	}
	var pool uintptr
	p.depth--
	if p.depth == 0 {
		pool = p.pool0
		p.pool0 = 0
	} else {
		last := len(p.extra) - 1
		pool = p.extra[last]
		p.extra = p.extra[:last]
	}
	poolPop(pool)
	runtime.UnlockOSThread()
}

// BeginWithoutAnimation opens a Core Animation transaction with implicit
// actions disabled; pair every call with EndTransaction.
func BeginWithoutAnimation() {
	tx := classCATransaction
	if tx == 0 {
		tx = objc.ID(Class("CATransaction"))
		classCATransaction = tx
	}
	Msg(tx, selBegin)
	Msg(tx, selSetDisableActions, 1)
}

// EndTransaction commits the transaction BeginWithoutAnimation opened.
func EndTransaction() {
	Msg(classCATransaction, selCommit)
}

// WithoutAnimation runs fn with Core Animation's implicit animations off,
// so layers a backend adds itself change at once.
func WithoutAnimation(fn func()) {
	BeginWithoutAnimation()
	fn()
	EndTransaction()
}

// Observe calls fn on the main thread each time center posts name, until
// stop is called.
func Observe(center, name objc.ID, fn func(note objc.ID)) (stop func()) {
	if center == 0 || name == 0 {
		return func() {}
	}
	block := objcblock.New(func(_ objc.Block, note objc.ID) { fn(note) })
	queue := objc.ID(Class("NSOperationQueue")).Send(selMainQueue)
	token := center.Send(selAddObserver, name, objc.ID(0), queue, block).Send(sel("retain"))
	block.Release()
	return func() {
		if token != 0 {
			center.Send(sel("removeObserver:"), token)
			token.Send(sel("release"))
			token = 0
		}
	}
}

// Global reads the global object, such as an NSString constant, that
// framework at path exports as name; 0 when it has none.
func Global(path, name string) objc.ID {
	lib, err := loadOptional(path)
	if err != nil {
		return 0
	}
	addr, err := purego.Dlsym(lib, name)
	if err != nil || addr == 0 {
		return 0
	}
	return **(**objc.ID)(unsafe.Pointer(&addr))
}

// CommonModes returns NSRunLoopCommonModes. Run loop sources compare
// modes by identity, so an equal string of another object is a mode of
// its own that never runs.
func CommonModes() objc.ID {
	commonModesOnce.Do(func() {
		commonModes = Global("/System/Library/Frameworks/Foundation.framework/Foundation", "NSRunLoopCommonModes")
	})
	return commonModes
}

var (
	commonModesOnce sync.Once
	commonModes     objc.ID
)

// Locale returns the user's locale as a BCP 47 tag, and whether their
// first preferred language is written right to left.
func Locale() (tag string, rtl bool) {
	tag, first := syslocale.Preferred()
	if first != "" {
		const rightToLeft = 2
		rtl = objc.Send[int](objc.ID(Class("NSLocale")), sel("characterDirectionForLanguage:"), NSString(first)) == rightToLeft
	}
	return tag, rtl
}

// PinLanguage keeps lang, the language the app forces, for what the
// system says in the app from its next launch: the bundle's name in the
// menu bar, the items it adds to menus, its panels and its controls'
// words, which follow the languages of the launch and not the app's.
// "" restores the user's app languages, or leaves a newer choice from
// System Settings alone. A pseudo locale has no system localization and
// pins nothing; neither does a process outside a bundle.
func PinLanguage(lang string) { syslocale.PinLanguage(lang) }

// LocaleSettings reads the user's calendar, short date, hour cycle and measurement preferences from Language & Region.
func LocaleSettings() driver.LocaleSettings {
	var s driver.LocaleSettings
	locale := objc.ID(Class("NSLocale")).Send(sel("currentLocale"))
	// NSCalendar numbers Sunday 1.
	if first := objc.Send[int](objc.ID(Class("NSCalendar")).Send(sel("currentCalendar")), sel("firstWeekday")); first >= 1 && first <= 7 {
		s.FirstDayOfWeek = (first+5)%7 + 1
	}
	s.ShortDatePattern = shortDatePattern(locale)
	format := GoString(objc.ID(Class("NSDateFormatter")).Send(sel("dateFormatFromTemplate:options:locale:"), NSString("j"), uint(0), locale))
	for _, r := range format {
		if c := map[rune]string{'H': "h23", 'h': "h12", 'K': "h11", 'k': "h24"}[r]; c != "" {
			s.HourCycle = c
			break
		}
	}
	key := Global("/System/Library/Frameworks/Foundation.framework/Foundation", "NSLocaleMeasurementSystem")
	if key != 0 {
		switch GoString(locale.Send(sel("objectForKey:"), key)) {
		case "Metric":
			s.MeasurementSystem = "metric"
		case "U.S.":
			s.MeasurementSystem = "us"
		case "U.K.":
			s.MeasurementSystem = "uk"
		}
	}
	return s
}

// shortDatePattern returns the user's short date format as an ICU / CLDR
// pattern: the one set in Language & Region (AppleICUDateFormatStrings' "1",
// where the user changed it), else locale's short date style.
func shortDatePattern(locale objc.ID) string {
	defaults := objc.ID(Class("NSUserDefaults")).Send(sel("standardUserDefaults"))
	if formats := defaults.Send(sel("dictionaryForKey:"), NSString("AppleICUDateFormatStrings")); formats != 0 {
		if one := formats.Send(sel("objectForKey:"), NSString("1")); one != 0 && objc.Send[bool](one, sel("isKindOfClass:"), objc.ID(Class("NSString"))) {
			if p := driver.CleanShortDatePattern(GoString(one)); p != "" {
				return p
			}
		}
	}
	formatter := objc.ID(Class("NSDateFormatter")).Send(sel("new"))
	if formatter == 0 {
		return ""
	}
	defer formatter.Send(sel("release"))
	formatter.Send(sel("setLocale:"), locale)
	formatter.Send(sel("setDateStyle:"), uint(1)) // NSDateFormatterShortStyle
	formatter.Send(sel("setTimeStyle:"), uint(0)) // NSDateFormatterNoStyle
	return driver.CleanShortDatePattern(GoString(formatter.Send(sel("dateFormat"))))
}

// ForEach calls fn with each object of an NSArray or NSSet.
func ForEach(collection objc.ID, fn func(objc.ID)) {
	if objc.Send[bool](collection, sel("isKindOfClass:"), Class("NSSet")) {
		collection = collection.Send(sel("allObjects"))
	}
	n := objc.Send[uint](collection, selCount)
	for i := range n {
		fn(collection.Send(selObjectAtIndex, i))
	}
}

// KeyDownWait bounds the main thread's wait for a focused view to consume an
// AppKit key event or one UIKit batch of hardware presses.
const KeyDownWait = 2 * time.Second

// KeyNames returns the names core.NormalizeKey gives a key press: the key
// named name with the modifier flags AppKit and UIKit share, first with
// Command as "mod", then as "meta".
func KeyNames(name string, flags uint) []string {
	const shift, control, option, command = 1 << 17, 1 << 18, 1 << 19, 1 << 20
	var mods []string
	for _, m := range []struct {
		flag uint
		name string
	}{{control, "ctrl"}, {option, "alt"}, {shift, "shift"}} {
		if flags&m.flag != 0 {
			mods = append(mods, m.name)
		}
	}
	if flags&command == 0 {
		return []string{strings.Join(append(mods, name), "+")}
	}
	return []string{
		strings.Join(append(append([]string{"mod"}, mods...), name), "+"),
		strings.Join(append(append([]string{}, mods...), "meta", name), "+"),
	}
}

// BundleName returns the app's name in lang as its bundle's
// InfoPlist.strings says it, in the localization that suits lang best;
// "" when the bundle names it in none. It reads the file once per
// language: every title of the menu bar asks for the name, and the bundle
// stays as it is while the app runs.
func BundleName(lang string) string {
	if lang == "" {
		return ""
	}
	if name, ok := bundleNames.Load(lang); ok {
		return name.(string)
	}
	name := readBundleName(lang)
	bundleNames.Store(lang, name)
	return name
}

// bundleNames holds BundleName's answer for each language asked.
var bundleNames sync.Map

// readBundleName reads BundleName's answer from the bundle.
var readBundleName = func(lang string) string {
	bundle := objc.ID(Class("NSBundle")).Send(sel("mainBundle"))
	prefs := objc.ID(Class("NSArray")).Send(sel("arrayWithObject:"), NSString(lang))
	locs := objc.ID(Class("NSBundle")).Send(sel("preferredLocalizationsFromArray:forPreferences:"),
		bundle.Send(sel("localizations")), prefs)
	if locs == 0 || objc.Send[uint](locs, selCount) == 0 {
		return ""
	}
	path := bundle.Send(sel("pathForResource:ofType:inDirectory:forLocalization:"), NSString("InfoPlist"), NSString("strings"),
		objc.ID(0), locs.Send(selObjectAtIndex, uint(0)))
	if path == 0 {
		return ""
	}
	strs := objc.ID(Class("NSDictionary")).Send(sel("dictionaryWithContentsOfFile:"), path)
	if strs == 0 {
		return ""
	}
	for _, key := range []string{"CFBundleDisplayName", "CFBundleName"} {
		if name := GoString(strs.Send(selObjectForKey, NSString(key))); name != "" {
			return name
		}
	}
	return ""
}

// OSVersion returns the host operating system's major and minor versions.
func OSVersion() driver.OSVersion {
	type version struct{ Major, Minor, Patch int }
	v := objc.Send[version](objc.ID(Class("NSProcessInfo")).Send(sel("processInfo")), sel("operatingSystemVersion"))
	return driver.OSVersion{Major: v.Major, Minor: v.Minor}
}
