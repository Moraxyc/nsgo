package core

import "github.com/nsgo-dev/nsgo/internal/driver"

// HoldBackgroundTime asks the system to let the app keep running after it leaves the screen, so work already under way can finish, until release is called or the current scope is disposed. While it is held, the app's goroutines, timers, connections, signals and notifications go on. The reason names the hold in the system's logs. Releasing more than once is safe, from any goroutine.
//
// iOS, tvOS and watchOS, which otherwise suspend an app within about a second, grant roughly 30 seconds in all for each stay in the background, however many holds the app takes, and may grant less. Take the hold as the work starts, or at the latest in an effect that sees Env.Lifecycle turn LifecycleBackground: one taken later, such as from a goroutine, may come after the system suspended the app. Release it as soon as the work ends.
//
// expired, which may be nil, runs once if the system takes the time back or refuses it, under the scope that took the hold: the hold is over and needs no release, and the app has about a second to save state or show a notification before the system may suspend it. Take a new hold the next time the app leaves the screen.
//
// Elsewhere the call does nothing and expired never runs: desktops keep apps running, and Android, HarmonyOS, browsers and mini programs, which may freeze an app in the background, grant no time through it. For work the system starts later on its own, use OnBackgroundRefresh and OnBackgroundProcessing; to keep the display on or the computer from sleeping, use KeepAwake.
func (cx *Scope) HoldBackgroundTime(reason string, expired func()) (release func()) {
	owner := cx.current()
	t := owner.tree()
	if t == nil {
		return func() {}
	}
	enableService(t, driver.BackgroundTimeEnabler.EnableBackgroundTime)
	t.alertID++
	id := t.alertID
	t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemHoldBackgroundTime, Count: id, Value: reason})
	t.changed = true
	var cl *cleanup
	// end ends the hold for whichever of release, disposal and expiry comes first, all on the engine.
	end := func() bool {
		if _, held := t.backgroundTime[id]; !held {
			return false
		}
		delete(t.backgroundTime, id)
		cl.remove()
		cl = nil
		t.commands = append(t.commands, driver.MountItem{Kind: driver.ItemReleaseBackgroundTime, Count: id})
		t.changed = true
		return true
	}
	if t.backgroundTime == nil {
		t.backgroundTime = map[uint32]func(){}
	}
	t.backgroundTime[id] = func() {
		if end() && expired != nil {
			t.within(owner, expired)
		}
	}
	cl = owner.addCleanup(func() { end() })
	return func() { owner.Post(func() { end() }) }
}
