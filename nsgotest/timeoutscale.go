package nsgotest

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"time"
)

// timeoutScaleEnv names the variable that multiplies every real-time limit of a test, for a machine too slow for the limits its tests pass. The clock's budgets stay, so animations and timers behave the same.
const timeoutScaleEnv = "NSGO_TEST_TIMEOUT_SCALE"

// readTimeoutScale returns timeoutScaleEnv's value, 1 when it is unset or empty.
func readTimeoutScale() (float64, error) {
	value := os.Getenv(timeoutScaleEnv)
	if value == "" {
		return 1, nil
	}
	scale, err := strconv.ParseFloat(value, 64)
	if err != nil || !(scale > 0) || math.IsInf(scale, 0) {
		return 0, fmt.Errorf("nsgotest: %s is %q, not a positive number", timeoutScaleEnv, value)
	}
	return scale, nil
}

// realTime is the real time a limit of d gives, scaled by timeoutScaleEnv. An app no test started, as the automation's agent follows, has no scale.
func (a *App) realTime(d time.Duration) time.Duration {
	for a.owner != nil {
		a = a.owner
	}
	if a.timeoutScale == 0 || a.timeoutScale == 1 {
		return d
	}
	return time.Duration(min(float64(d)*a.timeoutScale, float64(math.MaxInt64/2)))
}

// waited says how long a wait of timeout took in a failure's message, with the scale when there is one.
func (a *App) waited(timeout time.Duration) string {
	limit := a.realTime(timeout)
	if limit == timeout {
		return timeout.String()
	}
	return fmt.Sprintf("%v (%v of real time, as %s is %s)", timeout, limit, timeoutScaleEnv, os.Getenv(timeoutScaleEnv))
}
