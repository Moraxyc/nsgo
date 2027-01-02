//go:build android

package widget

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func init() { encodeSVG = driver.EncodeWidgetSVG }

// The Java runtime sets these before it starts Go and observes each kind's
// timeline directory. Publishing therefore also works before nsgo.Run, and the
// provider can reload and advance persisted timelines without starting Go.
func publish(kind, config string, entries []Entry, now time.Time) error {
	dir, err := kindDir(kind)
	if err != nil {
		return err
	}
	if err := writeKindTimeline(dir, config, entries, now); err != nil {
		return fmt.Errorf("widget: %w", err)
	}
	if config != "" {
		// The runtime observes the kind's directory alone.
		if err := writeAtomic(filepath.Join(dir, configStamp), nil); err != nil {
			return fmt.Errorf("widget: %w", err)
		}
	}
	return nil
}

// publishOptions writes a parameter's options, which the runtime's configuration activity lists.
func publishOptions(kind, parameter string, options []Option) error {
	dir, err := kindDir(kind)
	if err != nil {
		return err
	}
	if err := writeOptions(dir, parameter, options); err != nil {
		return fmt.Errorf("widget: %w", err)
	}
	return nil
}

func kindDir(kind string) (string, error) {
	root := os.Getenv("NSGO_WIDGETS_DIR")
	kinds := strings.Split(os.Getenv("NSGO_WIDGET_KINDS"), ",")
	if root == "" || len(kinds) == 0 || kinds[0] == "" {
		return "", ErrNoWidgets
	}
	if !slices.Contains(kinds, kind) {
		return "", fmt.Errorf("widget: kind %q is not listed in nsgo.yaml", kind)
	}
	return filepath.Join(root, kind), nil
}

// declaredParameters reads the kind's parameters from NSGO_WIDGET_PARAMETERS, which runtimes before it do not set.
func declaredParameters(kind string) ([]string, bool) {
	s, ok := os.LookupEnv("NSGO_WIDGET_PARAMETERS")
	if !ok {
		return nil, false
	}
	return parseParameters(s)[kind], true
}

func available() bool {
	return os.Getenv("NSGO_WIDGETS_DIR") != "" && os.Getenv("NSGO_WIDGET_KINDS") != ""
}
