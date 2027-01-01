package pcmoutput

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/syswait"
)

// lateOutput counts how often it is closed.
type lateOutput struct {
	driver.AudioOutput
	closed int
}

func (o *lateOutput) Close() { o.closed++ }

func TestAudioOutputThatOpensLateIsClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := &lateOutput{}
		got, err := Open(OpenWait, nil, func() (driver.AudioOutput, error) {
			time.Sleep(OpenWait - time.Millisecond)
			return slow, nil
		})
		if got != slow || err != nil {
			t.Fatalf("an output within the limit = %v, %v", got, err)
		}

		start := time.Now()
		late := &lateOutput{}
		got, err = Open(OpenWait, nil, func() (driver.AudioOutput, error) {
			time.Sleep(OpenWait + time.Second)
			return late, nil
		})
		if got != nil || !errors.Is(err, syswait.ErrNoAnswer) || time.Since(start) != OpenWait {
			t.Fatalf("an output past the limit = %v, %v after %v", got, err, time.Since(start))
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if late.closed != 1 || slow.closed != 0 {
			t.Fatalf("closed the late output %d times and the one returned %d times, want 1 and 0", late.closed, slow.closed)
		}

		// One that fails late has nothing to close.
		Open(time.Second, nil, func() (driver.AudioOutput, error) {
			time.Sleep(2 * time.Second)
			return nil, errors.New("refused")
		})
		time.Sleep(2 * time.Second)
	})
}
