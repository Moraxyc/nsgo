package main

import "github.com/nsgo-dev/nsgo/core"

// Storage keys of the statistics: the install's ID, and statsKey "off"
// when the settings turned them off.
const (
	installKey = "installID"
	statsKey   = "stats"
)

// statsOn reports whether the settings leave the statistics on.
func statsOn(cx *core.Scope) bool {
	v, _ := cx.Storage().GetItem(statsKey)
	return v != "off"
}

// setStatsOn turns the statistics on or off.
func setStatsOn(cx *core.Scope, on bool) {
	if on {
		cx.Storage().RemoveItem(statsKey)
	} else {
		cx.Storage().SetItem(statsKey, "off")
	}
}

// statsTag is the Umami tag the gallery reports under for os.
func statsTag(os core.OS) string {
	if os == core.OSWeb {
		return "nsgo-gallery-web"
	}
	return "nsgo-gallery"
}

// statsOS is the system the gallery runs on, which its usage is reported from: the web for a web build that runs as another OS (--nsgo-os), whose visitors are no app's.
func statsOS(env *core.Env) core.OS {
	if env.Simulated() {
		return core.OSWeb
	}
	return env.OS()
}

// statsAgent is the User-Agent a native gallery sends, as a browser on
// the platform would say it, for Umami to tell the system and not take it
// for a bot as it does Go's own. The browser sends its own.
func statsAgent(os core.OS) string {
	platforms := map[core.OS]string{
		core.OSMacOS:   "Macintosh; Intel Mac OS X 10_15_7",
		core.OSWindows: "Windows NT 10.0; Win64; x64",
		core.OSLinux:   "X11; Linux x86_64",
		core.OSIOS:     "iPhone; CPU iPhone OS 18_0 like Mac OS X",
		core.OSAndroid: "Linux; Android 15",
	}
	p, ok := platforms[os]
	if !ok {
		return ""
	}
	return "Mozilla/5.0 (" + p + ") NSGoGallery/1.0"
}
