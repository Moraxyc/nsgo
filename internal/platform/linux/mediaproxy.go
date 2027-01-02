//go:build linux && !android

package linux

import (
	"net/url"
	"sync"

	"github.com/ebitengine/purego"
	"golang.org/x/net/http/httpproxy"
)

var mediaProxy struct {
	once      sync.Once
	added     uintptr
	typeName  func(instance uintptr) uintptr
	setString func(object uintptr, name, value *byte, end uintptr)
	sourceURI func(handler uintptr) uintptr
	free      func(p uintptr)
}

// honorNoProxy has every HTTP source pipeline adds reach directly what the environment's no_proxy leaves out. souphttpsrc takes http_proxy by itself and knows no exceptions, so a machine behind a proxy could not play what the app serves on a loopback address, as audio/stream does. Without a proxy of its own the source goes by the system's proxy resolver, which knows no_proxy and may still send a loopback address that is not in it to the proxy. GStreamer is loaded by then.
func honorNoProxy(pipeline uintptr) {
	m := &mediaProxy
	m.once.Do(func() {
		gst, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&m.sourceURI, gst, "gst_uri_handler_get_uri")
		// From GLib and GObject, which GStreamer links.
		purego.RegisterLibFunc(&m.free, gst, "g_free")
		purego.RegisterLibFunc(&m.typeName, gst, "g_type_name_from_instance")
		purego.RegisterLibFunc(&m.setString, gst, "g_object_set")
		m.added = newCallback(mediaSourceAdded)
	})
	if m.added != 0 {
		gSignalConnect(pipeline, "deep-element-added", m.added, 0)
	}
}

// mediaSourceAdded runs on whichever thread adds element, before it connects.
func mediaSourceAdded(_, _, element, _ uintptr) {
	m := &mediaProxy
	if goString(m.typeName(element)) != "GstSoupHTTPSrc" {
		return
	}
	location := m.sourceURI(element)
	uri := goString(location)
	m.free(location)
	if skipsProxy(httpproxy.FromEnvironment(), uri) {
		m.setString(element, cstr("proxy"), cstr(""), 0)
	}
}

// skipsProxy reports whether env's exceptions, or its lack of a proxy for http, have uri reached directly. souphttpsrc uses http_proxy for https as well, so both go by it.
func skipsProxy(env *httpproxy.Config, uri string) bool {
	u, err := url.Parse(uri)
	if err != nil {
		return false
	}
	u.Scheme = "http"
	proxy, err := env.ProxyFunc()(u)
	return err == nil && proxy == nil
}
