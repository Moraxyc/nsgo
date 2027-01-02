package widget

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/internal/sysdigest"
)

// Option is a value the user can pick for a parameter of a kind of widgets.
type Option struct {
	// ID is what Configuration holds for the option once the user picks it.
	ID string
	// Title is what the system's editor shows for the option; the ID when empty.
	Title string
}

// Configuration is what the user picked for the parameters of a widget, which nsgo.yaml lists for its kind: the ID of an Option by the parameter's name. A parameter the user has not picked is absent, as is one whose ID is empty.
type Configuration map[string]string

var parameterPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,31}$`)

func checkParameter(name string) error {
	if !parameterPattern.MatchString(name) {
		return fmt.Errorf("widget: %q is not a parameter of widgets: a letter, then letters, digits and '_', up to 32", name)
	}
	return nil
}

// checkDeclared reports a parameter that nsgo.yaml does not list for the kind, where the platform tells the app its kinds' parameters.
func checkDeclared(kind, name string) error {
	declared, ok := declaredParameters(kind)
	if ok && !slices.Contains(declared, name) {
		return fmt.Errorf("widget: %q is not a parameter of the kind %q in nsgo.yaml", name, kind)
	}
	return nil
}

// parseParameters reads the kinds' parameters as Android's runtime lists them: each kind with parameters, '=' and their names joined by ',', the kinds joined by ';'. A kind not listed has none.
func parseParameters(s string) map[string][]string {
	out := map[string][]string{}
	for item := range strings.SplitSeq(s, ";") {
		kind, names, ok := strings.Cut(item, "=")
		if ok && kind != "" && names != "" {
			out[kind] = strings.Split(names, ",")
		}
	}
	return out
}

// The extensions read a kind's options for a parameter from <kind>/options-<parameter>.json, and the timeline of a configuration from <kind>/c-<hash>/timeline.json, falling back to the kind's own.
const (
	optionsPrefix  = "options-"
	optionsVersion = 1
	configPrefix   = "c-"
	// configStamp is rewritten in the kind's directory after a configuration's timeline changes, as Android's runtime observes that directory alone.
	configStamp = "configured"
)

// SetOptions sets what the user picks from for a parameter of a kind's widgets as they add or edit one, in the order given; a new widget shows the first. The kind is one of nsgo.yaml's widgets and the parameter one of its parameters, which Android checks; Apple platforms do not, and the editor never lists options of a parameter the kind lacks.
//
// The system's editor reads the options the app set last, without the app running, so set them whenever they change, such as when an account is added; a widget keeps the option the user picked until they pick another, so remove an option only once its widgets need not show it. Elsewhere than macOS, iOS and Android, it reports why it cannot set them.
func SetOptions(kind, parameter string, options ...Option) error {
	if err := checkKind(kind); err != nil {
		return err
	}
	if err := checkParameter(parameter); err != nil {
		return err
	}
	if err := checkDeclared(kind, parameter); err != nil {
		return err
	}
	seen := make(map[string]bool, len(options))
	for _, o := range options {
		if o.ID == "" {
			return fmt.Errorf("widget: an option of %s's %s has no ID", kind, parameter)
		}
		if seen[o.ID] {
			return fmt.Errorf("widget: %s's %s lists the option %q twice", kind, parameter, o.ID)
		}
		seen[o.ID] = true
	}
	if host := testHost(); host != nil && host.SetOptions != nil {
		return host.SetOptions(kind, parameter, slices.Clone(options))
	}
	return publishOptions(kind, parameter, options)
}

// UpdateConfigured makes the widgets of a kind whose user picked config show a timeline of entries, as Update does for the kind. A widget shows the timeline of its whole configuration, and the kind's, which Update sets, when its configuration has none, such as before the app publishes one for an option the user just picked: publish a timeline for each configuration a widget may show, such as one for each option of a kind's single parameter, or those Placements reports. Without entries, the configuration's timeline is removed, and its widgets show the kind's. An empty config is Update's. Android reports a parameter nsgo.yaml does not list for the kind; on Apple platforms no widget shows such a configuration's timeline.
//
// The system has no configured widgets on HarmonyOS, where it reports why.
func UpdateConfigured(kind string, config Configuration, entries ...Entry) error {
	if err := checkKind(kind); err != nil {
		return err
	}
	sub, err := config.dir()
	if err != nil {
		return err
	}
	for name := range config.picked() {
		if err := checkDeclared(kind, name); err != nil {
			return err
		}
	}
	if host := testHost(); host != nil && host.Update != nil {
		return host.Update(kind, config.picked(), entries)
	}
	return publish(kind, sub, entries, time.Now())
}

// picked returns the parameters the user picked, nil for none.
func (c Configuration) picked() map[string]string {
	var out map[string]string
	for name, id := range c {
		if id != "" {
			if out == nil {
				out = map[string]string{}
			}
			out[name] = id
		}
	}
	return out
}

// dir names the directory of the configuration's timeline in its kind's, "" for an empty configuration: c- and the first half of the SHA-256 of each picked parameter by name, in byte order, as its name and ID, each its length in UTF-8 bytes in decimal, ':' and its bytes. Widgets.swift and AppWidgets.java name it the same.
func (c Configuration) dir() (string, error) {
	picked := c.picked()
	if len(picked) == 0 {
		return "", nil
	}
	sum := sysdigest.New()
	for _, name := range slices.Sorted(maps.Keys(picked)) {
		if err := checkParameter(name); err != nil {
			return "", err
		}
		for _, s := range []string{name, picked[name]} {
			sum.Write(strconv.AppendInt(nil, int64(len(s)), 10))
			sum.Write([]byte{':'})
			sum.Write([]byte(s))
		}
	}
	return configPrefix + hex.EncodeToString(sum.Sum(nil)[:16]), nil
}

// writeKindTimeline writes a timeline into a kind's directory: the kind's, or the configuration's of sub, which an empty timeline removes.
func writeKindTimeline(kindDir, sub string, entries []Entry, now time.Time) error {
	if sub == "" {
		return writeTimeline(kindDir, entries, now)
	}
	dir := filepath.Join(kindDir, sub)
	if len(entries) > 0 {
		return writeTimeline(dir, entries, now)
	}
	unlock := lockDir(dir)
	defer unlock()
	return os.RemoveAll(dir)
}

type optionsFile struct {
	V       int            `json:"v"`
	Options []optionRecord `json:"options"`
}

type optionRecord struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// writeOptions writes the options of a kind's parameter into its directory.
func writeOptions(kindDir, parameter string, options []Option) error {
	f := optionsFile{V: optionsVersion, Options: make([]optionRecord, 0, len(options))}
	for _, o := range options {
		title := o.Title
		if title == "" {
			title = o.ID
		}
		f.Options = append(f.Options, optionRecord{ID: o.ID, Title: title})
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(kindDir, 0o755); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(kindDir, optionsPrefix+parameter+".json"), data)
}
