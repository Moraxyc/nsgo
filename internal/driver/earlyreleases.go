package driver

// EarlyReleases remembers the mouse buttons a backend reported coming up while they were still down, as it does when the window loses the focus, so the release that comes later is not reported a second time. The zero value remembers none.
type EarlyReleases uint8

// Add records button reported up before it came up.
func (r *EarlyReleases) Add(button MouseButton) { *r |= 1 << button }

// Forget drops what Add recorded of button, which goes down again.
func (r *EarlyReleases) Forget(button MouseButton) { *r &^= 1 << button }

// Take reports whether button, which comes up now, was reported already, and forgets it.
func (r *EarlyReleases) Take(button MouseButton) bool {
	early := *r&(1<<button) != 0
	r.Forget(button)
	return early
}
