// Package appcast shares Sparkle's feed format and build ordering between
// the release tool and the app without linking a platform backend.
package appcast

import (
	"strconv"
	"strings"
	"time"
)

// Item is a release before channel selection or a phased rollout. The
// client reads one enclosure as before. Preflight collects all of them
// separately so a second download cannot overwrite the first.
type Item struct {
	Link         string `xml:"link"`
	Description  string `xml:"description"`
	PubDate      string `xml:"pubDate"`
	Version      string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle version"`
	ShortVersion string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString"`
	Channel      string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle channel"`
	Rollout      string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle phasedRolloutInterval"`
}

// Enclosure describes an installer. Older readers take both versions from
// its attributes, newer ones from the item's elements.
type Enclosure struct {
	OS           string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle os,attr"`
	URL          string `xml:"url,attr"`
	Length       int64  `xml:"length,attr"`
	Signature    string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle edSignature,attr"`
	SHA256       string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle sha256,attr"`
	Version      string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle version,attr"`
	ShortVersion string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString,attr"`
}

// RolloutSeconds reads a positive interval between rollout groups.
func RolloutSeconds(interval string) (int64, bool) {
	seconds, err := strconv.ParseInt(strings.TrimSpace(interval), 10, 64)
	return seconds, err == nil && seconds > 0
}

// pubDateLayouts are the RFC 822 forms an appcast's pubDate takes, nsgo build's first. net/mail would parse them too, but it links package net into every app with an updater.
var pubDateLayouts = []string{time.RFC1123Z, time.RFC1123, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", "2 Jan 2006 15:04:05 -0700", "2 Jan 2006 15:04:05 MST"}

// PubDate reads an appcast item's pubDate.
func PubDate(date string) (time.Time, bool) {
	date = strings.TrimSpace(date)
	for _, layout := range pubDateLayouts {
		if t, err := time.Parse(layout, date); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// stripBuildMetadata removes SemVer 2.0.0 §10 build metadata ("+...") so it
// does not affect version precedence while keeping pre-release identifiers.
func stripBuildMetadata(v string) string {
	if i := strings.IndexByte(v, '+'); i > 0 {
		return v[:i]
	}
	return v
}

// Compare orders versions a and b: -1, 0 or 1.
// SemVer build metadata ("+...") is ignored per SemVer 2.0.0 §10.
func Compare(a, b string) int {
	a, b = stripBuildMetadata(a), stripBuildMetadata(b)
	for {
		x, restA, okA := nextRun(a)
		y, restB, okB := nextRun(b)
		if !okA && !okB {
			return 0
		}
		if !okA {
			if y.kind == runText {
				return 1
			}
			return -1
		}
		if !okB {
			if x.kind == runText {
				return -1
			}
			return 1
		}
		a, b = restA, restB
		if x.kind == y.kind {
			var c int
			if x.kind == runNumber {
				c = compareNumbers(x.text, y.text)
			} else {
				c = strings.Compare(x.text, y.text)
			}
			if c != 0 {
				return c
			}
			continue
		}
		switch {
		case y.kind == runText:
			return 1
		case x.kind == runText:
			return -1
		case x.kind == runNumber:
			return 1
		default:
			return -1
		}
	}
}

// compareNumbers orders runs of digits by their values, however long.
func compareNumbers(a, b string) int {
	for len(a) > 0 && a[0] == '0' {
		a = a[1:]
	}
	for len(b) > 0 && b[0] == '0' {
		b = b[1:]
	}
	if len(a) != len(b) {
		if len(a) > len(b) {
			return 1
		}
		return -1
	}
	return strings.Compare(a, b)
}

type runKind uint8

const (
	runNumber runKind = iota
	runPeriod
	runText
)

type run struct {
	kind runKind
	text string
}

func isRunSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// nextRun returns the next run from v and the remaining suffix; spaces
// separate runs and are dropped.
func nextRun(v string) (run, string, bool) {
	i := 0
	for i < len(v) && isRunSpace(v[i]) {
		i++
	}
	if i >= len(v) {
		return run{}, "", false
	}
	c := v[i]
	if c == '.' {
		return run{runPeriod, v[i : i+1]}, v[i+1:], true
	}
	if c >= '0' && c <= '9' {
		start := i
		i++
		for i < len(v) && v[i] >= '0' && v[i] <= '9' {
			i++
		}
		return run{runNumber, v[start:i]}, v[i:], true
	}
	start := i
	i++
	for i < len(v) {
		b := v[i]
		if (b >= '0' && b <= '9') || b == '.' || isRunSpace(b) {
			break
		}
		i++
	}
	return run{runText, v[start:i]}, v[i:], true
}
