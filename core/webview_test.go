package core

import (
	"context"
	"errors"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestEmptyWebSourceLoadsBlank(t *testing.T) {
	for _, restricted := range []bool{false, true} {
		name := "unrestricted"
		if restricted {
			name = "restricted"
		}
		t.Run(name, func(t *testing.T) {
			var ref Ref
			var source *Signal[WebSource]
			h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
				if restricted {
					cx.ProvideAccess(hostsAccess{})
				}
				source = NewSignal(cx, WebSource{})
				return WebView{SourceFunc: source.Get, Ref: &ref}
			})
			check := func(want WebSource) {
				t.Helper()
				var sources []WebSource
				for _, item := range h.commit().Items {
					if item.Kind == driver.ItemWeb {
						sources = append(sources, item.Web().Source)
					}
				}
				if !slices.Equal(sources, []WebSource{want}) {
					t.Fatalf("sent sources %v, want %v", sources, want)
				}
			}
			blank := WebSrc("about:blank")
			check(blank)
			page := WebHTML("<p>private</p>", "")
			source.Set(page)
			check(page)
			source.Set(WebSource{})
			check(blank)
			if kinds(h.commit())[driver.ItemWeb] != 0 {
				t.Fatal("an unchanged blank source loaded again")
			}
			// A repeated explicit blank load navigates again, and a base URL with nothing to resolve changes nothing.
			for _, src := range []WebSource{{}, {}, {BaseURL: "https://app.example/"}} {
				ref.Load(src)
				b := h.commit()
				if len(b.Items) != 1 || b.Items[0].WebCommand != driver.WebLoad {
					t.Fatalf("explicit blank load sent %v", b.Items)
				}
				if got := b.Items[0].Data().(*driver.WebSource); *got != blank {
					t.Fatalf("explicit blank load sent %+v", got)
				}
			}
		})
	}
}

func TestBlankWebNavigationHasNoSyntheticTitle(t *testing.T) {
	var got WebNavigation
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{TestID: "web", OnLoad: func(nav WebNavigation) { got = nav }}
	})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventLoad, ID: h.find("web").id,
		Navigation: &driver.WebNavigation{URL: "about:blank", Title: "about:blank"}})
	if got.URL != "about:blank" || got.Title != "" {
		t.Fatalf("blank navigation = %+v, want an empty title", got)
	}
}

func TestWebViewConfiguresLoadsAndReports(t *testing.T) {
	var ref Ref
	var src *Signal[WebSource]
	var before *Signal[string]
	var muted *Signal[bool]
	var loaded []WebNavigation
	var messages []string
	h := newHost(t, Size{Width: 300, Height: 400}, func(cx *Scope) Node {
		src = NewSignal(cx, WebSrc("https://example.com"))
		before = NewSignal(cx, "before")
		muted = NewSignal(cx, true)
		return WebView{
			SourceFunc:                          src.Get,
			InjectedJavaScriptBeforeContentFunc: before.Get,
			InjectedJavaScript:                  "1",
			Headers:                             map[string]string{"X-Test": "one"},
			Incognito:                           true,
			PinchZoom:                           true,
			NoKeyboardToolbar:                   true,
			Mobile:                              true,
			RunInBackground:                     true,
			MutedFunc:                           muted.Get,
			UserAgentSuffix:                     "TestBrowser/1.0",
			Ref:                                 &ref,
			TestID:                              "web",
			Style:                               Style{Width: Pt(300), Height: Pt(200)},
			OnLoad:                              func(n WebNavigation) { loaded = append(loaded, n) },
			OnMessage:                           func(d string) { messages = append(messages, d) },
		}
	})
	b := h.commit()
	var cfg *driver.WebConfig
	var mask driver.EventMask
	for _, it := range b.Items {
		switch it.Kind {
		case driver.ItemWeb:
			cfg = it.Web()
		case driver.ItemEvents:
			if it.ID == h.find("web").id {
				mask = it.Events
			}
		}
	}
	if n := h.find("web"); n.kind != driver.KindWeb {
		t.Fatalf("kind %v, want KindWeb", n.kind)
	}
	if cfg == nil || cfg.Source.Src != "https://example.com" || cfg.InjectedJavaScriptBeforeContent != "before" || cfg.InjectedJavaScript != "1" || cfg.Headers["X-Test"] != "one" || cfg.UserAgentSuffix != "TestBrowser/1.0" || !cfg.Incognito || !cfg.PinchZoom || !cfg.NoKeyboardToolbar || !cfg.Mobile || !cfg.RunInBackground || !cfg.Muted {
		t.Fatalf("config %+v", cfg)
	}
	if !mask.Has(driver.EventLoad) || !mask.Has(driver.EventMessage) || mask.Has(driver.EventLoadStart) {
		t.Fatalf("mask %b", mask)
	}
	if k := kinds(h.commit()); k[driver.ItemWeb] != 0 {
		t.Fatalf("resent an unchanged config: %v", k)
	}

	before.Set("changed")
	b = h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemWeb || b.Items[0].Web().InjectedJavaScriptBeforeContent != "changed" {
		t.Fatalf("script change sent %v", b.Items)
	}

	src.Set(WebHTML("<p>hi</p>", ""))
	b = h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemWeb || !b.Items[0].Web().Muted {
		t.Fatalf("source change sent %+v", b.Items)
	}

	muted.Set(false)
	b = h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemWeb || b.Items[0].ID != h.find("web").id || b.Items[0].Web().Muted {
		t.Fatalf("unmuting sent %+v", b.Items)
	}

	ref.PostMessage("ping")
	ref.GoBack()
	b = h.commit()
	var cmds []driver.WebCommand
	for _, it := range b.Items {
		if it.Kind == driver.ItemWebCommand {
			cmds = append(cmds, it.WebCommand)
			if it.WebCommand == driver.WebPostMessage && it.Value != "ping" {
				t.Fatalf("message %q", it.Value)
			}
		}
	}
	if len(cmds) != 2 || cmds[0] != driver.WebPostMessage || cmds[1] != driver.WebGoBack {
		t.Fatalf("commands %v", cmds)
	}

	ref.Load(WebSrc("https://example.com"))
	b = h.commit()
	if len(b.Items) != 1 || b.Items[0].WebCommand != driver.WebLoad {
		t.Fatalf("load command %v", b.Items)
	}
	loadedSource, ok := b.Items[0].Data().(*driver.WebSource)
	if !ok || loadedSource.Src != "https://example.com" {
		t.Fatalf("load source %#v", b.Items[0].Data())
	}

	id := h.find("web").id
	h.tree.Dispatch(driver.Event{Kind: driver.EventLoad, ID: id, Navigation: &WebNavigation{URL: "about:srcdoc", CanGoBack: true}})
	h.tree.Dispatch(driver.Event{Kind: driver.EventMessage, ID: id, Text: "pong", Origin: "null", URL: "about:srcdoc", MainFrame: true})
	if len(loaded) != 1 || !loaded[0].CanGoBack || len(messages) != 1 || messages[0] != "pong" {
		t.Fatalf("loaded %v, messages %v", loaded, messages)
	}
}

// TestWebMessagesComeFromTheSourcesOrigin posts from the loaded page, from a frame within it and from pages of other origins, as backends report them, and checks that only the page reaches the app by default, the origins MessageOrigins lists when it is set, and never a frame; of the pages without an origin of their own ("null") only the source's.
func TestWebMessagesComeFromTheSourcesOrigin(t *testing.T) {
	type post struct {
		url       string
		mainFrame bool
	}
	posts := []post{
		{"https://app.example/index.html", true},
		{"https://app.example/frame.html", false}, // a frame of the page's own origin
		{"https://ads.example/", false},           // a third party's frame
		{"https://other.example/", true},          // a page the view navigated to
		{"about:blank", true},                     // HTML without a base URL
		{"data:text/html,<p>", true},              // a data: URL a frame sent the view to
		{"", true},                                // a backend that told no origin
		{"https://app.example:8443/", true},
	}
	for _, c := range []struct {
		name    string
		source  WebSource
		origins []string
		want    []string
	}{
		{"url", WebSrc("https://APP.example:443/index.html"), nil, []string{"https://app.example/index.html"}},
		{"html with a base", WebHTML("<p>", "https://app.example/app/"), nil, []string{"https://app.example/index.html"}},
		{"html without a base", WebHTML("<p>", ""), nil, []string{"about:blank"}},
		{"html without a base, listed", WebHTML("<p>", ""), []string{"null", "https://other.example"}, []string{"https://other.example/", "about:blank"}},
		{"data: url", WebSrc("data:text/html,<p>"), nil, []string{"data:text/html,<p>"}},
		{"listed", WebSrc("https://app.example/"), []string{"https://other.example/", "example.com"}, []string{"https://other.example/"}},
		{"listed null", WebSrc("https://app.example/"), []string{"null"}, nil},
		{"listed, none an origin", WebSrc("https://app.example/"), []string{"example.com"}, []string{"https://app.example/index.html"}},
		{"any", WebSrc("https://app.example/"), []string{"*"}, []string{"https://app.example/index.html", "https://other.example/", "about:blank", "data:text/html,<p>", "https://app.example:8443/"}},
		{"empty source", WebSource{}, nil, []string{"about:blank"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var strs []string
			var got []string
			h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
				return WebView{Source: c.source, MessageOrigins: c.origins, TestID: "web",
					OnMessage: func(d string) { strs = append(strs, d) },
					OnMessageFrom: func(m WebMessage) {
						if m.Origin != driver.WebOrigin(m.Data) {
							t.Errorf("%s posted as %s", m.Data, m.Origin)
						}
						got = append(got, m.Data)
					}}
			})
			h.commit()
			id := h.find("web").id
			for _, p := range posts {
				h.tree.Dispatch(driver.Event{Kind: driver.EventMessage, ID: id, Text: p.url, Origin: driver.WebOrigin(p.url), URL: p.url, MainFrame: p.mainFrame})
			}
			if !slices.Equal(got, c.want) || !slices.Equal(strs, c.want) {
				t.Errorf("OnMessageFrom heard %q and OnMessage %q, want %q", got, strs, c.want)
			}
		})
	}
}

// TestWebLoadUsesAccessRefusal loads a source Access refuses, twice, which reaches OnError each time and sends nothing, and HTML whose base URL it refuses, which loads without the base.
func TestWebLoadUsesAccessRefusal(t *testing.T) {
	var ref Ref
	var errors []error
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.ProvideAccess(hostsAccess{hosts: []string{"ok.com"}})
		return WebView{Ref: &ref, Source: WebSrc("https://ok.com/"), OnError: func(err error) { errors = append(errors, err) }}
	})
	h.commit()
	for range 2 {
		ref.Load(WebSrc("https://evil.io/"))
		if b := h.commit(); len(b.Items) != 0 {
			t.Fatalf("a refused load sent %v", b.Items)
		}
	}
	h.drain()
	if len(errors) != 2 {
		t.Fatalf("refusal errors %v", errors)
	}
	if webErr, ok := errors[0].(*WebError); !ok || webErr.Domain != "" || webErr.Code != 0 || webErr.URL != "https://evil.io/" {
		t.Fatalf("refusal error %#v", errors[0])
	}
	ref.Load(WebHTML("<p>", "https://evil.io/"))
	b := h.commit()
	if len(b.Items) != 1 || b.Items[0].WebCommand != driver.WebLoad {
		t.Fatalf("html load %v", b.Items)
	}
	if src := b.Items[0].Data().(*driver.WebSource); *src != (driver.WebSource{HTML: "<p>"}) {
		t.Fatalf("html load sent %#v, want it without the refused base", src)
	}
	ref.Load(WebSrc("https://ok.com/next"))
	if b := h.commit(); len(b.Items) != 1 || b.Items[0].Data().(*driver.WebSource).Src != "https://ok.com/next" {
		t.Fatalf("allowed load %v", b.Items)
	}
}

// TestWebLoadLeavesTheSource loads another page, which navigates the view and leaves its source alone: nothing but the command is sent, and messages still come from the source's origin by default.
func TestWebLoadLeavesTheSource(t *testing.T) {
	var ref Ref
	var heard []string
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		return WebView{Ref: &ref, Source: WebSrc("https://app.example/"), TestID: "web",
			OnMessage: func(d string) { heard = append(heard, d) }}
	})
	h.commit()
	ref.Load(WebSrc("https://other.example/"))
	if b := h.commit(); len(b.Items) != 1 || b.Items[0].Kind != driver.ItemWebCommand {
		t.Fatalf("load sent %v", b.Items)
	}
	n := h.find("web")
	if n.web.config.Source.Src != "https://app.example/" || n.web.sent.Source.Src != "https://app.example/" {
		t.Fatalf("Load changed the source: %v, sent %v", n.web.config.Source, n.web.sent.Source)
	}
	for _, url := range []string{"https://other.example/", "https://app.example/"} {
		h.tree.Dispatch(driver.Event{Kind: driver.EventMessage, ID: n.id, Text: url, Origin: driver.WebOrigin(url), URL: url, MainFrame: true})
	}
	if !slices.Equal(heard, []string{"https://app.example/"}) {
		t.Errorf("heard %q, want only the source's origin", heard)
	}
}

func TestWebErrorCarriesFailure(t *testing.T) {
	var got *WebError
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{Ref: &Ref{}, OnError: func(err error) { got = err.(*WebError) }, TestID: "web"}
	})
	h.commit()
	id := h.find("web").id
	for _, tc := range []struct {
		url, msg, domain string
		code             int
	}{
		{"https://example.com", "failed", "test", 7},
		{"https://missing.invalid/", "net::ERR_NAME_NOT_RESOLVED", "android.webkit.WebViewClient", -2},
	} {
		got = nil
		h.tree.Dispatch(driver.Event{
			Kind:       driver.EventError,
			ID:         id,
			Text:       tc.msg,
			Navigation: &WebNavigation{URL: tc.url},
			Data:       &driver.WebFailure{Domain: tc.domain, Code: tc.code},
		})
		if got == nil || got.Domain != tc.domain || got.Code != tc.code || got.URL != tc.url || got.Message != tc.msg {
			t.Fatalf("error %#v, want domain=%q code=%d url=%q msg=%q", got, tc.domain, tc.code, tc.url, tc.msg)
		}
	}
}

func TestTrustCertificateSendsWhatTheErrorCarried(t *testing.T) {
	var ref Ref
	var got *WebError
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{Ref: &ref, OnError: func(err error) { got = err.(*WebError) }, TestID: "web"}
	})
	h.commit()
	h.tree.Dispatch(driver.Event{Kind: driver.EventError, ID: h.find("web").id, Text: "not trusted",
		Data: &driver.WebFailure{Certificate: []byte{1, 2}}})
	if got == nil || !slices.Equal(got.Certificate, []byte{1, 2}) {
		t.Fatalf("error %#v, want the refused certificate", got)
	}
	ref.TrustCertificate("", got.Certificate)
	ref.TrustCertificate("localhost", nil)
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("trusting nothing sent %v", b.Items)
	}
	ref.TrustCertificate("[FE80::1]", got.Certificate)
	b := h.commit()
	if len(b.Items) != 1 || b.Items[0].WebCommand != driver.WebTrustCertificate {
		t.Fatalf("sent %v, want one certificate to trust", b.Items)
	}
	var trusted driver.WebTrusted
	trusted.Add(*b.Items[0].Payload.(*driver.WebTrust))
	if !trusted.Accepts("fe80::1", []byte{1, 2}) || trusted.Accepts("fe80::1", []byte{1, 3}) || trusted.Accepts("fe80::2", []byte{1, 2}) || trusted.Accepts("fe80::2", nil) {
		t.Fatalf("%v accepts more or less than the certificate of its host", trusted)
	}
}

func TestSendInputUsesEnvironmentCapability(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{Ref: &ref, Source: WebHTML("<button>go</button>", "")}
	})
	h.commit()
	ref.SendInput(WebClick(10, 10))
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("unsupported input sent %v", b.Items)
	}
	h.tree.SetEnvironment(Environment{CanSendInput: true})
	ref.SendInput(WebClick(10, 10))
	b := h.commit()
	if len(b.Items) != 1 || b.Items[0].Kind != driver.ItemWebCommand || b.Items[0].WebCommand != driver.WebSendInput {
		t.Fatalf("supported input sent %v", b.Items)
	}
}

func TestSendInputHoldsFeaturesAndDrags(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{Ref: &ref, Source: WebHTML("<button>go</button>", "")}
	})
	h.commit()
	sent := func() []WebInput {
		var out []WebInput
		for _, it := range h.commit().Items {
			if in, ok := it.Data().(*WebInput); ok && it.WebCommand == driver.WebSendInput {
				out = append(out, *in)
			}
		}
		return out
	}
	right := WebClick(5, 5)
	right.Button = MouseButtonRight
	command := WebKey("a")
	command.Modifiers.Platform = true
	h.tree.SetEnvironment(Environment{CanSendInput: true, WebInputFeatures: driver.WebInputFeatureKeyModifiers | driver.WebInputFeatureDrag})
	for _, in := range []WebInput{right, WebMove(5, 5), WebWheel(5, 5, 0, 40)} {
		if h.root.Env().CanSendWebInput(in) {
			t.Errorf("CanSendWebInput(%+v) = true without its feature", in)
		}
		ref.SendInput(in)
	}
	if got := sent(); len(got) != 0 {
		t.Fatalf("refused input sent %v", got)
	}
	ref.SendInput(command)
	ref.SendInput(WebDown(1, 2))
	ref.SendInput(WebMove(3, 4))
	ref.SendInput(WebUp(3, 4))
	got := sent()
	if len(got) != 4 || !got[0].Modifiers.Platform || got[1].Kind != WebInputDown || got[2].Kind != WebInputMove || got[2].Button != MouseButtonLeft || got[3].Kind != WebInputUp {
		t.Fatalf("drag sent %+v", got)
	}
	// A WebUp with no Button releases the one WebDown pressed.
	h.tree.SetEnvironment(Environment{CanSendInput: true, WebInputFeatures: driver.WebInputFeatureButtons | driver.WebInputFeatureDrag})
	secondDown := WebDown(1, 2)
	secondDown.Button = MouseButtonRight
	ref.SendInput(secondDown)
	ref.SendInput(WebUp(1, 2))
	if got := sent(); len(got) != 2 || got[1].Kind != WebInputUp || got[1].Button != MouseButtonRight {
		t.Fatalf("secondary drag's release sent %+v", got)
	}
	h.tree.SetEnvironment(Environment{CanSendInput: true, WebInputFeatures: driver.WebInputFeatureKeyModifiers | driver.WebInputFeatureDrag})
	// A move after the drag hovers, which this environment refuses.
	ref.SendInput(WebMove(6, 6))
	if got := sent(); len(got) != 0 {
		t.Fatalf("hover after drag sent %+v", got)
	}
	h.tree.SetEnvironment(Environment{CanSendInput: true, WebInputFeatures: driver.WebInputFeaturesAll})
	back := WebClick(5, 5)
	back.Button = MouseButtonBack
	if h.root.Env().CanSendWebInput(back) || !h.root.Env().CanSendWebInput(right) || !h.root.Env().CanSendWebInput(WebWheel(1, 1, 0, 1)) {
		t.Error("CanSendWebInput with every feature: want back refused, secondary and wheel given")
	}
}

func TestEnvironmentWebViewCapability(t *testing.T) {
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		if cx.Env().HasWebView() || cx.Env().CanSendInput() {
			t.Fatal("test environment unexpectedly has web capabilities")
		}
		return View{}
	})
	h.commit()
	h.tree.SetEnvironment(Environment{HasWebView: true, CanSendInput: true})
	if !h.root.Env().HasWebView() || !h.root.Env().CanSendInput() {
		t.Fatalf("environment capabilities: web=%v input=%v", h.root.Env().HasWebView(), h.root.Env().CanSendInput())
	}
}

func TestJSString(t *testing.T) {
	for in, want := range map[string]string{
		`a"b\c` + "\nd": `"a\"b\\c\nd"`,
		"\x01":          `"\u0001"`,
		"\u2028é":       `"\u2028é"`,
	} {
		if got := driver.JSString(in); got != want {
			t.Errorf("JSString(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestWebWindowRequestsUseThePagesNavigationPolicy(t *testing.T) {
	var requests []WebWindowRequest
	var refused []string
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.ProvideAccess(hostsAccess{hosts: []string{"allowed.example"}})
		if err := cx.ServeSchemeRequest("nsgo-popup", func(*WebSchemeRequest) *WebSchemeResponse { return nil }); err != nil {
			t.Fatal(err)
		}
		return WebView{TestID: "web",
			OnOpenWindow: func(r WebWindowRequest) { requests = append(requests, r) },
			OnError: func(err error) {
				e, ok := err.(*WebError)
				if !ok {
					t.Errorf("refused request returned %v, want a web error", err)
					return
				}
				refused = append(refused, e.URL)
			},
		}
	})
	batch := h.commit()
	id := h.find("web").id
	var config *driver.WebConfig
	var mask driver.EventMask
	for _, it := range batch.Items {
		if it.ID != id {
			continue
		}
		switch it.Kind {
		case driver.ItemWeb:
			config = it.Web()
		case driver.ItemEvents:
			mask = it.Events
		}
	}
	if config == nil || !mask.Has(driver.EventWebOpenWindow) {
		t.Fatalf("web config = %+v, event mask = %b", config, mask)
	}
	allowed := []WebWindowRequest{
		{URL: "https://allowed.example/path", UserInitiated: true},
		{URL: "nsgo-popup://main/path"},
	}
	denied := []string{"https://denied.example/path", "other-popup://main/path"}
	for _, request := range append(allowed, WebWindowRequest{URL: denied[0]}, WebWindowRequest{URL: denied[1]}) {
		ev := config.OpenWindowEvent(request)
		ev.ID = id
		h.tree.Dispatch(ev)
	}
	if !slices.Equal(requests, allowed) {
		t.Errorf("web window requests = %v, want %v", requests, allowed)
	}
	if !slices.Equal(refused, denied) {
		t.Errorf("refused URLs = %v, want %v", refused, denied)
	}
}

func TestWebViewDownloadConfigAndDispatch(t *testing.T) {
	dataDir := t.TempDir()
	wantDir := filepath.Join(dataDir, "downloads")

	var got []WebDownload
	newDownloadHost := func(restricted bool, onDownload func(WebDownload)) *host {
		h := &host{t: t, clock: NewManualClock(time.Unix(0, 0))}
		h.root = testRoot(RootOptions{
			Post:         h.post,
			Clock:        h.clock,
			Report:       func(err error) { h.errs = append(h.errs, err) },
			RequestFrame: func() { h.frameWanted = true },
			DataDir:      dataDir,
		})
		h.tree = NewTree(h.root, ApproxTextEngine{})
		h.tree.Resize(Size{Width: 100, Height: 100}, Geometry{})
		h.tree.Mount(func(cx *Scope) Node {
			if restricted {
				cx.ProvideAccess(hostsAccess{hosts: []string{"example.com"}})
			}
			return WebView{TestID: "web", Source: WebSrc("https://example.com/"), OnDownload: onDownload}
		})
		return h
	}

	inspect := func(h *host) (*driver.WebConfig, driver.EventMask) {
		var cfg *driver.WebConfig
		var mask driver.EventMask
		id := h.find("web").id
		for _, it := range h.commit().Items {
			if it.ID != id {
				continue
			}
			switch it.Kind {
			case driver.ItemWeb:
				cfg = it.Web()
			case driver.ItemEvents:
				mask = it.Events
			}
		}
		return cfg, mask
	}

	// Without OnDownload, DownloadDir stays empty and EventDownload is not requested.
	hNo := newDownloadHost(false, nil)
	if cfg, mask := inspect(hNo); cfg == nil || cfg.DownloadDir != "" || mask.Has(driver.EventDownload) {
		t.Fatalf("without OnDownload: cfg=%+v mask=%b", cfg, mask)
	}

	// Restricted views clear DownloadDir even when OnDownload is set.
	hRestricted := newDownloadHost(true, func(d WebDownload) { got = append(got, d) })
	if cfg, _ := inspect(hRestricted); cfg == nil || cfg.DownloadDir != "" {
		t.Fatalf("restricted view DownloadDir = %q, want empty", cfg.DownloadDir)
	}

	// Unrestricted view with OnDownload sets DownloadDir and dispatches download lifecycle events.
	h := newDownloadHost(false, func(d WebDownload) { got = append(got, d) })
	cfg, mask := inspect(h)
	if cfg == nil || cfg.DownloadDir != wantDir || !mask.Has(driver.EventDownload) {
		t.Fatalf("with OnDownload: cfg=%+v mask=%b, want DownloadDir=%q", cfg, mask, wantDir)
	}
	id := h.find("web").id
	want := []WebDownload{
		{State: WebDownloadStarted, ID: "dl-1", URL: "https://example.com/file.pdf", Filename: "file.pdf", Path: filepath.Join(wantDir, "dl-1", "file.pdf")},
		{State: WebDownloadFinished, ID: "dl-1", URL: "https://example.com/file.pdf", Filename: "file.pdf", Path: filepath.Join(wantDir, "dl-1", "file.pdf"), Bytes: 2048},
		{State: WebDownloadFailed, ID: "dl-2", URL: "https://example.com/missing", Filename: "missing", Path: filepath.Join(wantDir, "dl-2", "missing"), Message: "HTTP 404"},
	}
	for i := range want {
		dl := want[i]
		h.tree.Dispatch(driver.Event{Kind: driver.EventDownload, ID: id, Data: &dl})
	}
	if !slices.Equal(got, want) {
		t.Fatalf("dispatched downloads = %+v, want %+v", got, want)
	}
}

func TestWebViewDownloadStart(t *testing.T) {
	dataDir := t.TempDir()
	destDir := t.TempDir()
	destPath := filepath.Join(destDir, "custom.pdf")

	newHost := func(restricted bool, onStart func(WebDownloadRequest, func(string)), onDownload func(WebDownload)) (*host, *Signal[bool]) {
		h := &host{t: t, clock: NewManualClock(time.Unix(0, 0))}
		h.root = testRoot(RootOptions{
			Post:         h.post,
			Clock:        h.clock,
			Report:       func(err error) { h.errs = append(h.errs, err) },
			RequestFrame: func() { h.frameWanted = true },
			DataDir:      dataDir,
		})
		h.tree = NewTree(h.root, ApproxTextEngine{})
		h.tree.Resize(Size{Width: 100, Height: 100}, Geometry{})
		var show *Signal[bool]
		h.tree.Mount(func(cx *Scope) Node {
			show = NewSignal(cx, true)
			if restricted {
				cx.ProvideAccess(hostsAccess{hosts: []string{"example.com"}})
			}
			return Show{When: show.Get, Then: func(cx *Scope) Node {
				return WebView{
					TestID:          "web",
					Source:          WebSrc("https://example.com/"),
					OnDownloadStart: onStart,
					OnDownload:      onDownload,
				}
			}}
		})
		return h, show
	}

	decisions := func(batch *driver.MountBatch) []driver.WebDownloadDecision {
		if batch == nil {
			return nil
		}
		var out []driver.WebDownloadDecision
		for _, it := range batch.Items {
			if it.Kind == driver.ItemWebCommand && it.WebCommand == driver.WebDecideDownload {
				if d, ok := it.Data().(*driver.WebDownloadDecision); ok && d != nil {
					out = append(out, *d)
				}
			}
		}
		return out
	}

	// Restricted views clear both DownloadStart and DownloadDir.
	t.Run("restricted clears DownloadStart", func(t *testing.T) {
		h, _ := newHost(true, func(_ WebDownloadRequest, decide func(string)) { decide(destPath) }, func(WebDownload) {})
		id := h.find("web").id
		var cfg *driver.WebConfig
		for _, it := range h.commit().Items {
			if it.ID == id && it.Kind == driver.ItemWeb {
				cfg = it.Web()
			}
		}
		if cfg == nil || cfg.DownloadStart || cfg.DownloadDir != "" {
			t.Fatalf("restricted cfg = %+v, want DownloadStart=false DownloadDir=\"\"", cfg)
		}
	})

	// OnDownloadStart sets DownloadStart=true and leaves DownloadDir empty (fail-safe on backends without intercept).
	t.Run("sync decision and duplicate decide is no-op", func(t *testing.T) {
		var gotReq WebDownloadRequest
		h, _ := newHost(false, func(req WebDownloadRequest, decide func(string)) {
			gotReq = req
			decide(destPath)
			decide(filepath.Join(destDir, "second.pdf")) // no-op
			decide("")                                   // no-op
		}, nil)
		id := h.find("web").id
		var cfg *driver.WebConfig
		for _, it := range h.commit().Items {
			if it.ID == id && it.Kind == driver.ItemWeb {
				cfg = it.Web()
			}
		}
		if cfg == nil || !cfg.DownloadStart || cfg.DownloadDir != "" {
			t.Fatalf("cfg = %+v, want DownloadStart=true DownloadDir=\"\"", cfg)
		}
		req := WebDownloadRequest{ID: "dl-sync", URL: "https://example.com/r.pdf", SuggestedFilename: "r.pdf", MIMEType: "application/pdf", TotalBytes: 42}
		h.tree.Dispatch(driver.Event{Kind: driver.EventWebDownloadStart, ID: id, Data: &req})
		if gotReq != req {
			t.Fatalf("gotReq = %+v, want %+v", gotReq, req)
		}
		got := decisions(h.commit())
		if len(got) != 1 || got[0] != (driver.WebDownloadDecision{ID: "dl-sync", Path: destPath}) {
			t.Fatalf("decisions = %+v, want single decision for %q", got, destPath)
		}
	})

	// Async decision posts onto the engine goroutine and settles once.
	t.Run("async decision and cancel", func(t *testing.T) {
		var savedDecide func(string)
		h, _ := newHost(false, func(_ WebDownloadRequest, decide func(string)) {
			savedDecide = decide
		}, nil)
		h.commit()
		id := h.find("web").id
		h.tree.Dispatch(driver.Event{Kind: driver.EventWebDownloadStart, ID: id, Data: &WebDownloadRequest{ID: "dl-async", URL: "https://example.com/a.bin", SuggestedFilename: "a.bin"}})
		if got := decisions(h.commit()); len(got) != 0 {
			t.Fatalf("premature decisions = %+v", got)
		}
		savedDecide("")
		savedDecide(destPath) // second call must be ignored
		h.drain()
		got := decisions(h.commit())
		if len(got) != 1 || got[0] != (driver.WebDownloadDecision{ID: "dl-async", Path: ""}) {
			t.Fatalf("decisions = %+v, want cancel", got)
		}
	})

	// Relative paths are rejected safely as cancellations.
	t.Run("relative path cancels", func(t *testing.T) {
		h, _ := newHost(false, func(_ WebDownloadRequest, decide func(string)) {
			decide("relative/file.txt")
		}, nil)
		h.commit()
		id := h.find("web").id
		h.tree.Dispatch(driver.Event{Kind: driver.EventWebDownloadStart, ID: id, Data: &WebDownloadRequest{ID: "dl-rel"}})
		got := decisions(h.commit())
		if len(got) != 1 || got[0].Path != "" {
			t.Fatalf("decisions = %+v, want cancel for relative path", got)
		}
	})

	// Panic inside OnDownloadStart immediately cancels the download.
	t.Run("panic cancels download", func(t *testing.T) {
		h, _ := newHost(false, func(_ WebDownloadRequest, _ func(string)) {
			panic("boom")
		}, nil)
		h.commit()
		id := h.find("web").id
		h.tree.Dispatch(driver.Event{Kind: driver.EventWebDownloadStart, ID: id, Data: &WebDownloadRequest{ID: "dl-panic"}})
		got := decisions(h.commit())
		if len(got) != 1 || got[0] != (driver.WebDownloadDecision{ID: "dl-panic", Path: ""}) {
			t.Fatalf("decisions after panic = %+v, want cancel", got)
		}
	})

	// Unmounting the WebView retires pending decisions; calling decide later is a no-op.
	t.Run("unmount retires pending decision", func(t *testing.T) {
		var savedDecide func(string)
		h, show := newHost(false, func(_ WebDownloadRequest, decide func(string)) {
			savedDecide = decide
		}, nil)
		h.commit()
		id := h.find("web").id
		h.tree.Dispatch(driver.Event{Kind: driver.EventWebDownloadStart, ID: id, Data: &WebDownloadRequest{ID: "dl-unmount"}})
		show.Set(false)
		h.commit()
		savedDecide(destPath)
		h.drain()
		if got := decisions(h.commit()); len(got) != 0 {
			t.Fatalf("decisions after unmount = %+v, want none", got)
		}
	})

	// Abandoning decide without calling it cancels via GC cleanup.
	t.Run("abandoned decide cancels on GC", func(t *testing.T) {
		h, _ := newHost(false, func(_ WebDownloadRequest, _ func(string)) {
			// Intentionally drop decide without calling it.
		}, nil)
		h.commit()
		id := h.find("web").id
		h.tree.Dispatch(driver.Event{Kind: driver.EventWebDownloadStart, ID: id, Data: &WebDownloadRequest{ID: "dl-abandon"}})
		h.commit()
		deadline := time.Now().Add(2 * time.Second)
		var got []driver.WebDownloadDecision
		for time.Now().Before(deadline) {
			goruntime.GC()
			time.Sleep(10 * time.Millisecond)
			h.drain()
			if batch := h.commit(); batch != nil {
				got = append(got, decisions(batch)...)
				if len(got) > 0 {
					break
				}
			}
		}
		if len(got) != 1 || got[0] != (driver.WebDownloadDecision{ID: "dl-abandon", Path: ""}) {
			t.Fatalf("abandoned decide decisions = %+v, want cancel", got)
		}
	})
}

func extractEvalMarker(t *testing.T, batch *driver.MountBatch) string {
	t.Helper()
	if batch == nil {
		t.Fatal("expected mount batch with WebInjectJavaScript, got nil")
	}
	for _, it := range batch.Items {
		if it.Kind == driver.ItemWebCommand && it.WebCommand == driver.WebInjectJavaScript {
			if marker, ok := driver.WebEvaluateMarker(it.Value); ok {
				return marker
			}
		}
	}
	t.Fatalf("no WebEvaluateScripts command in batch %+v", batch.Items)
	return ""
}

func TestWebEvaluateTimeoutAndLateReplySwallowed(t *testing.T) {
	var ref Ref
	var leaked []string
	var leakedFrom []WebMessage
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{
			Ref:           &ref,
			TestID:        "web",
			Source:        WebHTML("<p>hi</p>", ""),
			OnMessage:     func(s string) { leaked = append(leaked, s) },
			OnMessageFrom: func(m WebMessage) { leakedFrom = append(leakedFrom, m) },
		}
	})
	h.tree.SetEnvironment(Environment{HasWebView: true})
	h.commit()
	id := h.find("web").id

	var calls int
	var gotErr error
	ref.Evaluate("new Promise(() => {})", func(_ string, err error) {
		calls++
		gotErr = err
	})
	marker := extractEvalMarker(t, h.commit())

	// Just before WebEvaluateTimeout, the eval is still pending.
	h.clock.Advance(WebEvaluateTimeout - time.Millisecond)
	h.drain()
	if calls != 0 {
		t.Fatalf("Evaluate settled early: calls=%d err=%v", calls, gotErr)
	}

	// Advancing to WebEvaluateTimeout settles once with ErrWebEvaluateTimeout (matching context.DeadlineExceeded).
	h.clock.Advance(time.Millisecond)
	h.drain()
	if calls != 1 || !errors.Is(gotErr, ErrWebEvaluateTimeout) || !errors.Is(gotErr, context.DeadlineExceeded) {
		t.Fatalf("Evaluate timeout: calls=%d err=%v, want 1 call matching ErrWebEvaluateTimeout & DeadlineExceeded", calls, gotErr)
	}

	// A late reply arriving after timeout must NOT invoke done again and must NOT leak to OnMessage/OnMessageFrom.
	h.tree.Dispatch(driver.Event{
		Kind:      driver.EventMessage,
		ID:        id,
		Text:      marker + `{"json":"\"late\""}`,
		Origin:    "null",
		URL:       "about:blank",
		MainFrame: true,
	})
	h.drain()
	if calls != 1 {
		t.Fatalf("late reply re-invoked done: calls=%d, want 1", calls)
	}
	if len(leaked) != 0 || len(leakedFrom) != 0 {
		t.Fatalf("late eval reply leaked to message handlers: OnMessage=%q OnMessageFrom=%+v", leaked, leakedFrom)
	}
}

func TestWebEvaluateContextCancelDeadlineAndLateReply(t *testing.T) {
	var ref Ref
	var leaked []string
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{
			Ref:       &ref,
			TestID:    "web",
			Source:    WebHTML("<p>hi</p>", ""),
			OnMessage: func(s string) { leaked = append(leaked, s) },
		}
	})
	h.tree.SetEnvironment(Environment{HasWebView: true})
	h.commit()
	id := h.find("web").id

	// Explicit cancellation settles once with context.Canceled and swallows late reply.
	ctx, cancel := context.WithCancel(context.Background())
	var calls int
	var gotErr error
	ref.EvaluateContext(ctx, "vanishedBridge()", func(_ string, err error) {
		calls++
		gotErr = err
	})
	marker := extractEvalMarker(t, h.commit())
	cancel()
	// Wait briefly for context.AfterFunc goroutine to enqueue post.
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		h.drain()
		if calls > 0 {
			break
		}
	}
	if calls != 1 || !errors.Is(gotErr, context.Canceled) {
		t.Fatalf("cancelled EvaluateContext: calls=%d err=%v, want 1 call with context.Canceled", calls, gotErr)
	}
	// Late reply after cancellation is swallowed.
	h.tree.Dispatch(driver.Event{
		Kind:      driver.EventMessage,
		ID:        id,
		Text:      marker + `{"json":"42"}`,
		Origin:    "null",
		URL:       "about:blank",
		MainFrame: true,
	})
	h.drain()
	if calls != 1 || len(leaked) != 0 {
		t.Fatalf("late reply after cancel: calls=%d leaked=%q", calls, leaked)
	}

	// Custom context deadline longer than WebEvaluateTimeout is NOT cut short by default timer.
	longCtx, longCancel := context.WithTimeout(context.Background(), 2*WebEvaluateTimeout)
	defer longCancel()
	var longCalls int
	var longRes string
	var longErr error
	ref.EvaluateContext(longCtx, "longTask()", func(res string, err error) {
		longCalls++
		longRes, longErr = res, err
	})
	longMarker := extractEvalMarker(t, h.commit())
	h.clock.Advance(WebEvaluateTimeout + time.Second)
	h.drain()
	if longCalls != 0 {
		t.Fatalf("EvaluateContext with explicit deadline was cut short by default timer: calls=%d err=%v", longCalls, longErr)
	}
	h.tree.Dispatch(driver.Event{
		Kind:      driver.EventMessage,
		ID:        id,
		Text:      longMarker + `{"json":"\"done\""}`,
		Origin:    "null",
		URL:       "about:blank",
		MainFrame: true,
	})
	if longCalls != 1 || longErr != nil || longRes != `"done"` {
		t.Fatalf("long EvaluateContext reply: calls=%d res=%q err=%v", longCalls, longRes, longErr)
	}
}

func TestWebEvaluateDisposalNavigationAndUnsupportedUpfront(t *testing.T) {
	// 1. !HasWebView() fails upfront without queuing WebInjectJavaScript.
	var noWebRef Ref
	hNoWeb := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{Ref: &noWebRef, TestID: "web", Source: WebHTML("<p>hi</p>", "")}
	})
	hNoWeb.commit()
	var noWebCalls int
	var noWebErr error
	noWebRef.Evaluate("1+1", func(_ string, err error) {
		noWebCalls++
		noWebErr = err
	})
	if noWebCalls != 1 || !errors.Is(noWebErr, errors.ErrUnsupported) {
		t.Fatalf("Evaluate without HasWebView: calls=%d err=%v, want 1 call with ErrUnsupported", noWebCalls, noWebErr)
	}
	if b := hNoWeb.commit(); b != nil && len(b.Items) != 0 {
		t.Fatalf("Evaluate without HasWebView queued commands: %+v", b.Items)
	}
	// nil done does not panic.
	noWebRef.Evaluate("1+1", nil)
	noWebRef.EvaluateContext(context.Background(), "1+1", nil)

	// 2. Root/window disposal settles all pending evals in call order with ErrWebViewClosed, once.
	var ref Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{Ref: &ref, TestID: "web", Source: WebHTML("<p>hi</p>", "")}
	})
	h.tree.SetEnvironment(Environment{HasWebView: true})
	h.commit()

	var order []int
	var errs []error
	for i := 1; i <= 3; i++ {
		idx := i
		ref.Evaluate("pending()", func(_ string, err error) {
			order = append(order, idx)
			errs = append(errs, err)
		})
	}
	h.commit()
	h.root.Dispose()
	// Advancing clock after disposal must not re-fire timers or invoke callbacks again.
	h.clock.Advance(2 * WebEvaluateTimeout)
	h.drain()
	if !slices.Equal(order, []int{1, 2, 3}) {
		t.Fatalf("disposal order = %v, want [1 2 3]", order)
	}
	for i, err := range errs {
		if !errors.Is(err, ErrWebViewClosed) {
			t.Fatalf("disposal err[%d] = %v, want ErrWebViewClosed", i, err)
		}
	}

	// 3. SourceFunc change settles pending evals with ErrWebPageLeft even without EventLoadStart.
	var srcRef Ref
	var src *Signal[WebSource]
	hSrc := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		src = NewSignal(cx, WebHTML("<p>one</p>", ""))
		return WebView{Ref: &srcRef, TestID: "web", SourceFunc: src.Get}
	})
	hSrc.tree.SetEnvironment(Environment{HasWebView: true})
	hSrc.commit()

	var srcCalls int
	var srcErr error
	srcRef.Evaluate("pending()", func(_ string, err error) {
		srcCalls++
		srcErr = err
	})
	hSrc.commit()
	src.Set(WebHTML("<p>two</p>", ""))
	hSrc.commit()
	hSrc.drain()
	// Even if EventLoadStart arrives after commit, done is still called only once.
	hSrc.tree.Dispatch(driver.Event{Kind: driver.EventLoadStart, ID: hSrc.find("web").id})
	hSrc.drain()
	if srcCalls != 1 || !errors.Is(srcErr, ErrWebPageLeft) {
		t.Fatalf("SourceFunc change: calls=%d err=%v, want 1 call with ErrWebPageLeft", srcCalls, srcErr)
	}
}

func TestWebProcessGoneValueFailureEndsEvaluates(t *testing.T) {
	var ref Ref
	var gotErr error
	h := newHost(t, Size{Width: 100, Height: 100}, func(*Scope) Node {
		return WebView{
			Ref:     &ref,
			TestID:  "web",
			Source:  WebSrc("https://example.com/doc"),
			OnError: func(err error) { gotErr = err },
		}
	})
	h.tree.SetEnvironment(Environment{HasWebView: true})
	h.commit()

	var evalErr error
	ref.Evaluate("1+1", func(_ string, err error) { evalErr = err })
	h.commit()

	// Dispatch a non-pointer driver.WebFailure value carrying ErrWebProcessGone.
	h.tree.Dispatch(driver.Event{
		Kind:       driver.EventError,
		ID:         h.find("web").id,
		Text:       driver.ErrWebProcessGone.Error(),
		Navigation: &driver.WebNavigation{URL: "https://example.com/doc"},
		Data:       driver.WebFailure{Domain: "WKErrorDomain", Code: 2, Err: driver.ErrWebProcessGone},
	})
	h.drain()

	if !errors.Is(evalErr, ErrWebProcessGone) {
		t.Fatalf("pending Evaluate ended with %v, want ErrWebProcessGone", evalErr)
	}
	var we *WebError
	if !errors.As(gotErr, &we) || !errors.Is(we, ErrWebProcessGone) || we.Domain != "WKErrorDomain" || we.Code != 2 {
		t.Fatalf("OnError got %#v, want *WebError wrapping ErrWebProcessGone", gotErr)
	}
}

// sentWeb is the WebConfig b mounts, nil for none.
func sentWeb(b *driver.MountBatch) *driver.WebConfig {
	for _, it := range b.Items {
		if it.Kind == driver.ItemWeb {
			return it.Web()
		}
	}
	return nil
}

// TestAllowNavigationHoldsOneView holds one web view of an app without Access to its AllowNavigation, leaving out the patterns that do not read, while a view beside it stays unrestricted.
func TestAllowNavigationHoldsOneView(t *testing.T) {
	var held, free *driver.WebConfig
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		return View{Children: []Node{
			WebView{Source: WebSrc("https://ok.com/"), AllowNavigation: []string{"OK.com.", "*.cdn.com", "a.com/path", "", "*", "x*.com"}, TestID: "held"},
			WebView{Source: WebSrc("https://ok.com/"), TestID: "free"},
		}}
	})
	b := h.commit()
	for _, it := range b.Items {
		if it.Kind == driver.ItemWeb {
			switch h.tree.nodes[it.ID].props.TestID {
			case "held":
				held = it.Web()
			case "free":
				free = it.Web()
			}
		}
	}
	if held == nil || !held.Restricted || held.Hosts != "ok.com *.cdn.com *" || held.Schemes != "about blob data" || held.Source.Src != "https://ok.com/" {
		t.Fatalf("the narrowed view is sent %+v", held)
	}
	if free == nil || free.Restricted || free.Hosts != "" {
		t.Fatalf("the view beside it is sent %+v", free)
	}
}

// TestAllowNavigationNarrowsTheScope intersects AllowNavigation with the scope's WebHosts, refuses a source and a Ref.Load the scope allows but AllowNavigation leaves out, once each, and lets an empty list refuse every web page.
func TestAllowNavigationNarrowsTheScope(t *testing.T) {
	var ref Ref
	var failures []error
	var src *Signal[string]
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		src = NewSignal(cx, "https://a.com/")
		cx.ProvideAccess(hostsAccess{hosts: []string{"*.example.com", "a.com", "b.com"}})
		return WebView{Ref: &ref, SourceFunc: func() WebSource { return WebSrc(src.Get()) },
			AllowNavigation: []string{"api.example.com", "b.com", "evil.io"},
			OnError:         func(err error) { failures = append(failures, err) }}
	})
	web := sentWeb(h.commit())
	if web == nil || !web.Restricted || web.Hosts != "api.example.com b.com" || web.Source.Src != "about:blank" {
		t.Fatalf("the narrowed view is sent %+v", web)
	}
	if web.SourceNavigable("https://a.com/") || web.Navigable("https://evil.io/") || !web.Navigable("https://api.example.com/x") {
		t.Fatalf("the narrowed hosts %q allow the wrong pages", web.Hosts)
	}
	h.drain()
	h.commit()
	h.drain()
	if len(failures) != 1 {
		t.Fatalf("OnError heard %v, want the refused source once", failures)
	}
	if webErr, ok := errors.AsType[*WebError](failures[0]); !ok || webErr.URL != "https://a.com/" {
		t.Fatalf("refusal %#v", failures[0])
	}
	if coded, ok := errors.AsType[*Error](failures[0]); !ok || coded.Code != CodeAccessDenied {
		t.Fatalf("refusal %v does not wrap AccessDenied", failures[0])
	}

	src.Set("https://b.com/")
	if web := sentWeb(h.commit()); web == nil || web.Source.Src != "https://b.com/" {
		t.Fatalf("an allowed source is sent %+v", web)
	}
	ref.Load(WebSrc("https://a.com/next"))
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("a narrowed-out load sent %v", b.Items)
	}
	h.drain()
	if len(failures) != 2 || failures[1].(*WebError).URL != "https://a.com/next" {
		t.Fatalf("OnError heard %v, want the refused load", failures)
	}
	ref.Load(WebSrc("https://api.example.com/"))
	if b := h.commit(); len(b.Items) != 1 || b.Items[0].WebCommand != driver.WebLoad {
		t.Fatalf("an allowed load sent %v", b.Items)
	}
}

// TestEmptyAllowNavigationRefusesEveryWebPage refuses every http and https page with an empty AllowNavigation and still loads the app's HTML.
func TestEmptyAllowNavigationRefusesEveryWebPage(t *testing.T) {
	var ref Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		return WebView{Ref: &ref, Source: WebHTML("<p>", ""), AllowNavigation: []string{}}
	})
	web := sentWeb(h.commit())
	if web == nil || !web.Restricted || web.Hosts != "" || web.Source.HTML != "<p>" {
		t.Fatalf("the view is sent %+v", web)
	}
	if web.Navigable("https://example.com/") {
		t.Fatal("an empty AllowNavigation lets a page navigate to a web page")
	}
	ref.Load(WebSrc("https://example.com/"))
	if b := h.commit(); len(b.Items) != 0 {
		t.Fatalf("a web page loaded: %v", b.Items)
	}
}

// TestAllowNavigationRefusesWhatItCannotRead refuses, without an Access, a source and a Ref.Load that do not parse or whose scheme names no host, such as file:, as Android loads the app's own sources unchecked, and drops a base URL the list leaves out.
func TestAllowNavigationRefusesWhatItCannotRead(t *testing.T) {
	for _, src := range []string{`https://evil.io\@ok.com/`, " https://evil.io/", "\thttps://evil.io/", "file:///etc/hosts", "evil.io/page"} {
		var ref Ref
		var failures []error
		h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
			return WebView{Ref: &ref, Source: WebSrc(src), AllowNavigation: []string{"ok.com"},
				OnError: func(err error) { failures = append(failures, err) }}
		})
		if web := sentWeb(h.commit()); web == nil || web.Source.Src != "about:blank" {
			t.Fatalf("source %q is sent %+v", src, web)
		}
		h.drain()
		if len(failures) != 1 {
			t.Fatalf("source %q: OnError heard %v, want one refusal", src, failures)
		}
		ref.Load(WebSrc(src))
		if b := h.commit(); len(b.Items) != 0 {
			t.Fatalf("Ref.Load(%q) sent %v", src, b.Items)
		}
	}

	var ref Ref
	h := newHost(t, Size{Width: 100, Height: 100}, func(cx *Scope) Node {
		cx.ProvideAccess(hostsAccess{hosts: []string{"*.example.com"}})
		return WebView{Ref: &ref, Source: WebHTML("<p>", "https://other.example.com/"), AllowNavigation: []string{"api.example.com"}}
	})
	if web := sentWeb(h.commit()); web == nil || web.Source.HTML != "<p>" || web.Source.BaseURL != "" {
		t.Fatalf("HTML with a base URL the list leaves out is sent %+v", web)
	}
	ref.Load(WebHTML("<p>", "https://other.example.com/"))
	b := h.commit()
	if len(b.Items) != 1 || b.Items[0].WebCommand != driver.WebLoad || b.Items[0].Payload.(*WebSource).BaseURL != "" {
		t.Fatalf("Ref.Load of HTML with a base URL the list leaves out sent %v", b.Items)
	}
	ref.Load(WebHTML("<p>", "https://api.example.com/"))
	if b := h.commit(); len(b.Items) != 1 || b.Items[0].Payload.(*WebSource).BaseURL != "https://api.example.com/" {
		t.Fatalf("Ref.Load of HTML with an allowed base URL sent %v", b.Items)
	}
}

// TestAllowNavigationDropsATrailingDotWildcard drops "*.", which names no host, rather than reading it as "*".
func TestAllowNavigationDropsATrailingDotWildcard(t *testing.T) {
	if got := allowNavigation([]string{"*.", ".", "*", "Example.com."}); !slices.Equal(got, []string{"*", "example.com"}) {
		t.Fatalf("allowNavigation = %q", got)
	}
}
