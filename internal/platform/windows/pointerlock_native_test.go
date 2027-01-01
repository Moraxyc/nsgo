//go:build windows

package windows

import "testing"

func TestPointerLockKeepsRawMouseRegistration(t *testing.T) {
	previous, ok := rawInputRegistration(rawMouseUsage)
	if !ok {
		t.Fatal("could not read the process's initial Raw Input registration")
	}
	registered := rawInputDevice{UsagePage: rawInputPage, Usage: rawMouseUsage}
	if !setRawInput(registered) {
		t.Fatal("could not register a raw mouse in the test process")
	}
	t.Cleanup(func() {
		if !setRawInput(previous) {
			t.Error("could not restore the initial Raw Input registration")
		}
	})
	if got, ok := rawInputRegistration(rawMouseUsage); !ok || got != registered {
		t.Fatalf("read registration (%+v, %t), want %+v", got, ok, registered)
	}
}
