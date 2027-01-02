package audiosession

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// move is one call of apply.
type move struct{ from, to Level }

// recordMoves has apply record its moves and the deactivation wait after, restoring both when the test ends, which waits for the session to be back at none.
func recordMoves(t *testing.T, after time.Duration, block func(move)) func() []move {
	t.Helper()
	var mu sync.Mutex
	var moves []move
	oldApply, oldAfter := apply, deactivateAfter
	apply = func(from, to Level, _ OutputRoute) error {
		if block != nil {
			block(move{from, to})
		}
		mu.Lock()
		moves = append(moves, move{from, to})
		mu.Unlock()
		return nil
	}
	deactivateAfter = after
	t.Cleanup(func() {
		waitFor(t, func() bool { return holders.applied == 0 && holders.deactivation == nil })
		apply, deactivateAfter = oldApply, oldAfter
	})
	return func() []move {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(moves)
	}
}

func level() Level {
	holders.Lock()
	defer holders.Unlock()
	return holders.applied
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	for range 500 {
		holders.Lock()
		ok := done()
		holders.Unlock()
		if ok {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("the session did not settle")
}

// The highest level held sets the session, and releasing the last goes back to none once the deactivation runs.
func TestHighestHolderWins(t *testing.T) {
	moves := recordMoves(t, time.Millisecond, nil)
	var applied []Level
	video, err := Hold(Playback)
	if err != nil {
		t.Fatal(err)
	}
	applied = append(applied, level())
	record, _ := Hold(Recording)
	applied = append(applied, level())
	sound, _ := Hold(Ambient)
	applied = append(applied, level())
	record()
	record()
	applied = append(applied, level())
	video()
	applied = append(applied, level())
	kept, _ := Hold(Kept)
	sound()
	applied = append(applied, level())
	kept()
	waitFor(t, func() bool { return holders.applied == 0 })
	want := []Level{Playback, Recording, Recording, Playback, Ambient, Kept}
	if !slices.Equal(applied, want) {
		t.Fatalf("applied %v, want %v", applied, want)
	}
	if got, want := moves(), []move{{0, Playback}, {Playback, Recording}, {Recording, Playback}, {Playback, Ambient}, {Ambient, Kept}, {Kept, 0}}; !slices.Equal(got, want) {
		t.Fatalf("moves %v, want %v", got, want)
	}
}

// The last release does not deactivate the session on its caller's thread, and a hold of the same level before the deactivation runs keeps the session as it is, with no move at all.
func TestReleaseDefersDeactivation(t *testing.T) {
	moves := recordMoves(t, time.Hour, nil)
	release, _ := Hold(Playback)
	release()
	if level() != Playback {
		t.Fatalf("the session went to %v at the release, want it kept at Playback", level())
	}
	again, _ := Hold(Playback)
	holders.Lock()
	arranged := holders.deactivation != nil
	holders.Unlock()
	if arranged {
		t.Fatal("a hold left the deactivation arranged")
	}
	if got, want := moves(), []move{{0, Playback}}; !slices.Equal(got, want) {
		t.Fatalf("moves %v, want %v", got, want)
	}
	deactivateAfter = time.Millisecond
	again()
	waitFor(t, func() bool { return holders.applied == 0 })
	if got, want := moves(), []move{{0, Playback}, {Playback, 0}}; !slices.Equal(got, want) {
		t.Fatalf("moves %v, want %v", got, want)
	}
}

// recordRoutes has apply record the routes VoiceChat is set with.
func recordRoutes(t *testing.T, fail func(OutputRoute) error) func() []OutputRoute {
	t.Helper()
	recordMoves(t, time.Millisecond, nil)
	recorded := apply
	var mu sync.Mutex
	var routes []OutputRoute
	apply = func(from, to Level, route OutputRoute) error {
		if to == VoiceChat {
			if fail != nil {
				if err := fail(route); err != nil {
					return err
				}
			}
			mu.Lock()
			routes = append(routes, route)
			mu.Unlock()
		}
		return recorded(from, to, route)
	}
	t.Cleanup(func() {
		holders.Lock()
		defer holders.Unlock()
		holders.route, holders.calls = RouteDefault, nil
	})
	return func() []OutputRoute {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(routes)
	}
}

func hold(t *testing.T, level Level) func() {
	t.Helper()
	release, err := Hold(level)
	if err != nil {
		t.Fatal(err)
	}
	return release
}

// The loudspeaker replaces the receiver alone: DefaultToSpeaker leaves the sound to a connected headset, and Bluetooth ones stay allowed.
func TestVoiceOptions(t *testing.T) {
	for route, want := range map[OutputRoute]uint{
		RouteDefault:   optionBluetooth,
		RouteSpeaker:   optionBluetooth | optionSpeaker,
		RouteEarpiece:  0,
		RouteBluetooth: optionBluetooth,
	} {
		if got := voiceOptions(route); got != want {
			t.Errorf("voiceOptions(%v) = %#x, want %#x", route, got, want)
		}
	}
}

func TestVoiceChatArbitrationAndRoute(t *testing.T) {
	routes := recordRoutes(t, nil)
	// A route set while no session is active applies with the next VoiceChat, and other levels do not take it.
	if err := SetOutputRoute(RouteSpeaker); err != nil {
		t.Fatal(err)
	}
	rec := hold(t, Recording)
	if got := routes(); len(got) != 0 {
		t.Fatalf("routes without a call = %v", got)
	}
	// VoiceChat beats Recording, so that opening the microphone in a call keeps its echo cancellation.
	vc := hold(t, VoiceChat)
	if got := level(); got != VoiceChat {
		t.Fatalf("level with Recording+VoiceChat = %v, want VoiceChat", got)
	}
	for _, route := range []OutputRoute{RouteEarpiece, RouteEarpiece, RouteBluetooth} {
		if err := SetOutputRoute(route); err != nil {
			t.Fatal(err)
		}
	}
	// Dictation beats VoiceChat, which has its route again afterwards.
	dict := hold(t, Dictation)
	if got := level(); got != Dictation {
		t.Fatalf("level with Dictation+VoiceChat = %v, want Dictation", got)
	}
	dict()
	vc()
	rec()
	if got, want := routes(), []OutputRoute{RouteSpeaker, RouteEarpiece, RouteBluetooth, RouteBluetooth}; !slices.Equal(got, want) {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

// A call's route ends with the call, also for one that starts before the session is deactivated.
func TestRouteEndsWithItsCall(t *testing.T) {
	routes := recordRoutes(t, nil)
	deactivateAfter = 50 * time.Millisecond
	first := NewCall(RouteSpeaker)
	release := hold(t, VoiceChat)
	release()
	first.End()
	second := NewCall(RouteDefault)
	release = hold(t, VoiceChat)
	if got, want := routes(), []OutputRoute{RouteSpeaker, RouteDefault}; !slices.Equal(got, want) {
		t.Fatalf("routes = %v, want %v", got, want)
	}
	release()
	second.End()
}

// The newest call has its route, and gives it back to the one before. A call that names none takes the app's preferred route.
func TestRouteOfTheNewestCall(t *testing.T) {
	routes := recordRoutes(t, nil)
	if err := SetOutputRoute(RouteBluetooth); err != nil {
		t.Fatal(err)
	}
	release := hold(t, VoiceChat)
	defer release()
	plain := NewCall(RouteDefault)
	loud := NewCall(RouteSpeaker)
	if err := loud.SetRoute(RouteEarpiece); err != nil {
		t.Fatal(err)
	}
	loud.End()
	if err := loud.SetRoute(RouteSpeaker); err != nil {
		t.Fatal(err)
	}
	// Default chosen during a call is the system's own choice, not the preferred route.
	if err := plain.SetRoute(RouteDefault); err != nil {
		t.Fatal(err)
	}
	plain.End()
	if got, want := routes(), []OutputRoute{RouteBluetooth, RouteSpeaker, RouteEarpiece, RouteBluetooth, RouteDefault, RouteBluetooth}; !slices.Equal(got, want) {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

// A route that the system refuses leaves the one before.
func TestRefusedRouteKeepsTheOneBefore(t *testing.T) {
	refused := errors.New("refused")
	routes := recordRoutes(t, func(r OutputRoute) error {
		if r == RouteEarpiece {
			return refused
		}
		return nil
	})
	call := NewCall(RouteSpeaker)
	release := hold(t, VoiceChat)
	if err := call.SetRoute(RouteEarpiece); !errors.Is(err, refused) {
		t.Fatalf("SetRoute = %v, want the refusal", err)
	}
	if err := SetOutputRoute(RouteEarpiece); !errors.Is(err, refused) {
		t.Fatalf("SetOutputRoute = %v, want the refusal", err)
	}
	// The next activation asks for the loudspeaker again.
	MarkInterrupted()
	hold(t, VoiceChat)()
	if got, want := routes(), []OutputRoute{RouteSpeaker, RouteSpeaker}; !slices.Equal(got, want) || CurrentOutputRoute() != RouteDefault {
		t.Fatalf("routes = %v, want %v, preferred %v", got, want, CurrentOutputRoute())
	}
	release()
	call.End()
}

// A hold of another level before the deactivation runs moves the session from the level it still has.
func TestHoldBeforeDeactivationMovesAcross(t *testing.T) {
	moves := recordMoves(t, time.Hour, nil)
	release, _ := Hold(Playback)
	release()
	mixing, _ := Hold(Mixing)
	deactivateAfter = time.Millisecond
	mixing()
	waitFor(t, func() bool { return holders.applied == 0 })
	if got, want := moves(), []move{{0, Playback}, {Playback, Mixing}, {Mixing, 0}}; !slices.Equal(got, want) {
		t.Fatalf("moves %v, want %v", got, want)
	}
}

// A hold that comes while the deactivation runs waits for it, then activates the session again, so the two never overlap.
func TestHoldWaitsForDeactivation(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	var first sync.Once
	moves := recordMoves(t, time.Millisecond, func(m move) {
		if m.to == 0 {
			first.Do(func() {
				close(started)
				<-finish
			})
		}
	})
	release, _ := Hold(Ambient)
	release()
	<-started
	held := make(chan func())
	go func() {
		again, _ := Hold(Ambient)
		held <- again
	}()
	select {
	case <-held:
		t.Fatal("a hold went ahead of the deactivation running")
	case <-time.After(20 * time.Millisecond):
	}
	close(finish)
	again := <-held
	if level() != Ambient {
		t.Fatalf("the session is at %v after the hold, want Ambient", level())
	}
	again()
	waitFor(t, func() bool { return holders.applied == 0 })
	if got, want := moves(), []move{{0, Ambient}, {Ambient, 0}, {0, Ambient}, {Ambient, 0}}; !slices.Equal(got, want) {
		t.Fatalf("moves %v, want %v", got, want)
	}
}

// MarkInterrupted forces the next Hold to re-apply and reactivate AVAudioSession
// even when want == applied within the deferred-deactivation grace window.
func TestMarkInterruptedForcesReactivation(t *testing.T) {
	moves := recordMoves(t, time.Hour, nil)
	release, err := Hold(Dictation)
	if err != nil {
		t.Fatal(err)
	}
	MarkInterrupted()
	release()
	// Within the deferred deactivation window, applied is still Dictation, but
	// interrupted is set so a new recording must re-apply and reactivate.
	again, err := Hold(Dictation)
	if err != nil {
		t.Fatal(err)
	}
	// Once reactivated, a nested Hold at the same level does not re-apply again.
	extra, err := Hold(Dictation)
	if err != nil {
		t.Fatal(err)
	}
	extra()
	deactivateAfter = time.Millisecond
	again()
	waitFor(t, func() bool { return holders.applied == 0 })
	want := []move{{0, Dictation}, {Dictation, Dictation}, {Dictation, 0}}
	if got := moves(); !slices.Equal(got, want) {
		t.Fatalf("moves = %v, want %v", got, want)
	}
}
