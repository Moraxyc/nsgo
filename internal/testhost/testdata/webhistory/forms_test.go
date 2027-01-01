package webhistory_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/testhost"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// formsServer answers as 127.0.0.1 (inside the view's hosts) and localhost (outside) and keeps each request as "<host> <method> <path> <body>".
type formsServer struct {
	inside, outside string
	mu              sync.Mutex
	requests        []string
	at              chan string // what where's script sends: a run's number, the page's URL and its text
}

func newFormsServer(t *testing.T) *formsServer {
	s := &formsServer{at: make(chan string, 16)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		host := "inside"
		if strings.HasPrefix(r.Host, "localhost") {
			host = "outside"
		}
		if r.URL.Path == "/favicon.ico" {
			return
		}
		if r.URL.Path == "/at" {
			s.at <- string(body)
			return
		}
		s.mu.Lock()
		s.requests = append(s.requests, strings.TrimSpace(host+" "+r.Method+" "+r.URL.Path+" "+string(body)))
		s.mu.Unlock()
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Access-Control-Allow-Origin", "*")
		q := r.URL.Query()
		if to := q.Get("to"); to != "" {
			status, _ := strconv.Atoi(q.Get("status"))
			h.Set("Location", to)
			w.WriteHeader(status)
			return
		}
		if r.URL.Path == "/file" {
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Content-Disposition", "attachment; filename=file.bin")
			fmt.Fprint(w, "bytes")
			return
		}
		h.Set("Content-Type", "text/html")
		fmt.Fprintf(w, "<!doctype html><link rel=icon href=data:,><script>fetch(%q+location.hostname)</script><body>%s%s</body>", s.inside+"/own/", strings.TrimPrefix(r.URL.Path, "/"), body)
	}))
	t.Cleanup(server.Close)
	s.inside, s.outside = server.URL, strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	return s
}

func (s *formsServer) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.requests
	s.requests = nil
	return r
}

type formsView struct {
	*historyPage
	server            *formsServer
	asked             int
	starts, downloads []string
}

func startForms(t *testing.T, s *formsServer, source core.WebSource, downloads bool) (*nsgotest.App, *formsView) {
	switch nsgotest.Target() {
	case "macos", "ios", "ios_simulator", "android", "linux", "windows":
	default:
		t.Skip("checks native web views")
	}
	p := &formsView{server: s, historyPage: &historyPage{messages: map[string]bool{}}}
	locked := func(f func()) { p.mu.Lock(); defer p.mu.Unlock(); f() }
	view := core.WebView{
		Ref: &p.ref, Source: source, TestID: "history",
		Style:                           core.Style{Width: core.Pt(260), Height: core.Pt(180)},
		MessageOrigins:                  []string{"*"},
		InjectedJavaScriptBeforeContent: "fetch('" + s.inside + "/before/'+(location.hostname||'none')).catch(()=>{})",
		InjectedJavaScript:              "fetch('" + s.inside + "/after/'+(location.hostname||'none')).catch(()=>{}); window.nsgo && window.nsgo.postMessage('from '+location.hostname)",
		OnLoadStart:                     func(n core.WebNavigation) { locked(func() { p.starts = append(p.starts, n.URL) }) },
		OnLoad:                          func(n core.WebNavigation) { locked(func() { p.loads = append(p.loads, n) }) },
		OnError:                         func(err error) { locked(func() { p.errors = append(p.errors, err) }) },
		OnMessage:                       func(m string) { locked(func() { p.messages[m] = true }) },
	}
	if downloads {
		view.OnDownloadStart = func(d core.WebDownloadRequest, decide func(string)) {
			locked(func() { p.downloads = append(p.downloads, d.URL) })
			decide("")
		}
	}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		p.scope = cx
		cx.ProvideAccess(historyAccess{})
		return view
	}, nsgotest.Size(280, 200))
	return app, p
}

func (p *formsView) reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loads, p.errors, p.starts, p.messages = nil, nil, nil, map[string]bool{}
}

// refusedOne reports whether the view reported an error.
func (p *formsView) refusedOne() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.errors) > 0
}

// at is the page's URL.
func (p *formsView) at(t *testing.T) string {
	t.Helper()
	url, _ := p.where(t)
	return strconv.Quote(url)
}

// run runs script in the page, without the bridge Evaluate needs.
func (p *formsView) run(script string) { p.scope.Post(func() { p.ref.InjectJavaScript(script) }) }

// where has the page tell the server its URL and text.
func (p *formsView) where(t *testing.T) (url, text string) {
	t.Helper()
	for range 20 {
		p.asked++
		p.run(fmt.Sprintf("fetch('%s/at',{method:'POST',mode:'no-cors',body:'%d\\n'+location.href+'\\n'+(document.body?document.body.textContent.trim():'')}).catch(()=>{})", p.server.inside, p.asked))
		for wait := time.After(3 * time.Second); ; {
			select {
			case got := <-p.server.at:
				f := strings.SplitN(got, "\n", 3)
				if len(f) != 3 || f[0] != strconv.Itoa(p.asked) {
					continue
				}
				return f[1], f[2]
			case <-wait:
			}
			break
		}
	}
	t.Fatal("the page does not answer")
	return "", ""
}

func pause(app *nsgotest.App, d time.Duration) {
	end := time.Now().Add(d)
	app.WaitUntil(d+5*time.Second, func() bool { return time.Now().After(end) })
}

// open loads url and waits for it.
func (p *formsView) open(t *testing.T, app *nsgotest.App, url string) {
	t.Helper()
	p.reset()
	p.scope.Post(func() { p.ref.Load(core.WebSrc(url)) })
	p.arrive(t, app, url)
}

func (p *formsView) arrive(t *testing.T, app *nsgotest.App, url string) {
	t.Helper()
	app.WaitUntil(60*time.Second, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return slices.ContainsFunc(p.loads, func(n core.WebNavigation) bool { return n.URL == url })
	})
	if got := p.at(t); got != strconv.Quote(url) {
		t.Errorf("at %s, want %s", got, url)
	}
}

func form(method, action, target string) string {
	return fmt.Sprintf(`(() => { const f = document.createElement('form'); f.method=%q; f.action=%q; f.target=%q;
f.innerHTML='<input name=k value=v1>'; document.body.append(f); f.submit(); return 1 })()`, method, action, target)
}

func frame(src, script string) string {
	return fmt.Sprintf(`(() => { const i = document.createElement('iframe'); i.onload = () => { i.onload = null; %s }; i.src=%q; document.body.append(i); return 1 })()`, script, src)
}

func via(from string, status int, to string) string {
	return fmt.Sprintf("%s/via?status=%d&to=%s", from, status, to)
}

// TestWebHostsForms submits forms to a host the view's hosts leave out, directly, in a new window, from a frame and through redirects: the view stays or, on Android, shows about:blank, reports the refusal once, and runs none of the app's scripts for that host.
func TestWebHostsForms(t *testing.T) {
	s := newFormsServer(t)
	start := s.inside + "/start"
	app, p := startForms(t, s, core.WebSrc(start), false)
	p.arrive(t, app, start)
	out := s.outside + "/out"
	for _, c := range []struct{ name, script string }{
		{"get", form("GET", out, "")},
		{"post", form("POST", out, "")},
		{"post blank", form("POST", out, "_blank")},
		{"post 302", form("POST", via(s.inside, 302, out), "")},
		{"post 307", form("POST", via(s.inside, 307, out), "")},
		{"post 308", form("POST", via(s.inside, 308, out), "")},
		{"post 307 blank", form("POST", via(s.inside, 307, out), "_blank")},
		{"post out 307 in", form("POST", via(s.outside, 307, s.inside+"/back"), "")},
		{"post in 307 out 307 in", form("POST", s.inside+"/via?status=307&to="+strings.NewReplacer("?", "%3F", "&", "%26").Replace(via(s.outside, 307, s.inside+"/back")), "")},
		{"frame post top", frame(s.inside+"/frame", "i.contentWindow.eval("+strconv.Quote(form("POST", out, "_top"))+")")},
	} {
		if nsgotest.Target() == "ios_simulator" && !slices.Contains([]string{"post", "post 307", "frame post top"}, c.name) {
			continue // macOS runs every case with the same backend, and CI gives the simulator a minute for this package
		}
		p.open(t, app, start)
		app.Drag("history") // a tap, so that the history keeps the page
		pause(app, 300*time.Millisecond)
		p.reset()
		s.take()
		p.run(c.script)
		for end := time.Now().Add(2500 * time.Millisecond); time.Now().Before(end) && !p.refusedOne(); {
			pause(app, 100*time.Millisecond)
		}
		pause(app, time.Second) // for what must not follow the refusal
		p.mu.Lock()
		errs, loads, starts, messages := len(p.errors), []string{}, slices.Clone(p.starts), fmt.Sprint(p.messages)
		text := fmt.Sprint(p.errors)
		for _, n := range p.loads {
			loads = append(loads, n.URL)
		}
		p.mu.Unlock()
		requests := s.take()
		at := p.at(t)
		t.Logf("%s:\n  at %s\n  errors %s\n  starts %v\n  loads %v\n  messages %s\n  requests %q", c.name, at, text, starts, loads, messages, requests)
		all := strings.Join(slices.Concat(requests, loads, starts, []string{messages}), "\n")
		// Android refuses a redirect that keeps a POST as its page starts, once the request is made, and does not see one that ends on an allowed host.
		followed := nsgotest.Target() == "android" && strings.Contains(c.name, " 30") && !strings.HasPrefix(c.name, "post out")
		if followed && errs == 0 && at == strconv.Quote(s.inside+"/back") {
			continue
		}
		if strings.Contains(at, "localhost") || strings.Contains(at, "/back") {
			t.Errorf("%s: the page moved to %s", c.name, at)
		}
		// A new window to an allowed host is the app's to open, and older Android WebViews open none without a tap.
		windowless := c.name == "post 307 blank" && nsgotest.Target() != "android" ||
			strings.HasSuffix(c.name, "blank") && nsgotest.Target() == "android" && len(requests) == 0
		if errs != 1 && !windowless {
			t.Errorf("%s: %d errors", c.name, errs)
		}
		if strings.Contains(all, "outside POST") && !followed {
			t.Errorf("%s: the form was sent to a host left out", c.name)
		}
		if slices.ContainsFunc(slices.Concat(loads, starts), func(u string) bool { return strings.HasPrefix(u, s.outside) }) {
			t.Errorf("%s: a refused page's load reported", c.name)
		}
		for _, bad := range []string{"/own/localhost", "/before/localhost", "/after/localhost", "from localhost"} {
			if strings.Contains(all, bad) && !(followed && bad == "/own/localhost") { // the page's own script, before it is left
				t.Errorf("%s: %s", c.name, bad)
			}
		}
		if at != strconv.Quote(start) {
			p.reset()
			p.scope.Post(p.ref.GoBack)
			pause(app, time.Second)
			if at := p.at(t); at != strconv.Quote(start) {
				t.Errorf("%s: back went to %s, errors %v", c.name, at, p.errors)
			}
			p.reset()
			p.scope.Post(p.ref.GoForward)
			pause(app, time.Second)
			t.Logf("%s: forward went to %s, errors %v", c.name, p.at(t), p.errors)
		}
	}
}

// TestWebHostsAllowed checks what stays allowed: forms, redirects, history and downloads within the hosts, and frames of any host.
func TestWebHostsAllowed(t *testing.T) {
	s := newFormsServer(t)
	base := s.inside + "/based"
	app, p := startForms(t, s, core.WebHTML("<!doctype html><body>owned</body>", base), true)
	p.arrive(t, app, base)
	app.Drag("history")
	end := s.inside + "/end"
	step := func(name, script, url, body string) {
		t.Helper()
		p.reset()
		s.take()
		p.run(script)
		p.arrive(t, app, url)
		if _, text := p.where(t); text != body {
			t.Errorf("%s: the page shows %q, want %q", name, text, body)
		}
		if len(p.errors) != 0 {
			t.Errorf("%s: %v", name, p.errors)
		}
		t.Logf("%s: %q", name, s.take())
		app.Drag("history")
	}
	step("post from HTML", form("POST", end, ""), end, "endk=v1")
	step("post 307", form("POST", via(s.inside, 307, end+"1"), ""), end+"1", "end1k=v1")
	step("post 302", form("POST", via(s.inside, 302, end+"2"), ""), end+"2", "end2")
	step("get", form("GET", end+"4", ""), end+"4?k=v1", "end4")
	step("link 307", fmt.Sprintf("location.href=%q", via(s.inside, 307, end+"5")), end+"5", "end5")

	p.reset()
	p.scope.Post(p.ref.GoBack)
	p.arrive(t, app, end+"4?k=v1")
	p.reset()
	p.scope.Post(p.ref.GoForward)
	p.arrive(t, app, end+"5")

	// Frames go anywhere, by GET and POST.
	s.take()
	p.reset()
	p.run(frame(s.outside+"/frame", ""))
	p.run("(() => { const i=document.createElement('iframe'); i.name='named'; document.body.append(i); return 1 })()")
	p.run(form("POST", s.outside+"/named", "named"))
	pause(app, 2*time.Second)
	got := s.take()
	if !slices.Contains(got, "outside GET /frame") || !slices.Contains(got, "outside POST /named k=v1") || len(p.errors) != 0 {
		t.Errorf("frames: %q, errors %v", got, p.errors)
	}
	if at := p.at(t); at != strconv.Quote(end+"5") {
		t.Errorf("a frame moved the page to %s", at)
	}

	// The view's Access grants no download, so a file leaves the page where it is. Apple's backend shows the file as a page instead.
	if slices.Contains([]string{"macos", "ios", "ios_simulator"}, nsgotest.Target()) {
		return
	}
	files := []string{form("GET", s.inside+"/file", ""), form("POST", s.inside+"/file", ""), form("POST", via(s.inside, 307, s.inside+"/file"), "")}
	if nsgotest.Target() == "linux" { // WebKitGTK downloads only what a link asks for
		files = []string{fmt.Sprintf("(() => { const a=document.createElement('a'); a.href=%q; a.download='x.bin'; document.body.append(a); a.click(); return 1 })()", s.inside+"/file")}
	}
	for _, c := range files {
		p.mu.Lock()
		p.downloads = nil
		p.mu.Unlock()
		p.run(c)
		pause(app, 2*time.Second)
		if len(p.errors) != 0 && nsgotest.Target() == "android" {
			t.Errorf("download: %v, errors %v", p.downloads, p.errors)
		}
		t.Logf("download: %v %q", p.downloads, s.take())
	}
	if at := p.at(t); at != strconv.Quote(end+"5") {
		t.Errorf("a download moved the page to %s", at)
	}
}

// TestWebHostsDownloads downloads a file of an allowed host by a link and by forms, and submits forms for one of a host left out, in a view of the test host itself, whose app hears of downloads.
func TestWebHostsDownloads(t *testing.T) {
	if !slices.Contains([]string{"android", "linux", "windows", "macos"}, nsgotest.Target()) {
		t.Skip("checks native web views")
	}
	s := newFormsServer(t)
	type page struct {
		ref              core.Ref
		loads, downloads chan string
		errs             chan error
	}
	var (
		scope *core.Scope
		shown *core.Signal[*page]
	)
	ready := make(chan struct{})
	_, err := testhost.Current().Open(func(cx *core.Scope) core.Node {
		scope, shown = cx, core.NewSignal[*page](cx, nil)
		close(ready)
		pages := func() []*page {
			if p := shown.Get(); p != nil {
				return []*page{p}
			}
			return nil
		}
		return core.Each(pages, func(p *page) *page { return p }, func(_ *core.Scope, item func() *page, _ func() int) core.Node {
			p := item()
			return core.WebView{Ref: &p.ref, Source: core.WebSrc(s.inside + "/start"), AllowNavigation: []string{"127.0.0.1"}, Style: core.Style{Width: core.Pt(260), Height: core.Pt(180)},
				OnLoad: func(nav core.WebNavigation) { p.loads <- nav.URL }, OnError: func(err error) { p.errs <- err },
				OnDownloadStart: func(d core.WebDownloadRequest, decide func(string)) { p.downloads <- d.URL; decide("") }}
		})
	}, testhost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	<-ready
	// open shows a new view in place of the one before.
	open := func() *page {
		p := &page{loads: make(chan string, 16), downloads: make(chan string, 16), errs: make(chan error, 16)}
		scope.Post(func() { shown.Set(p) })
		select {
		case <-p.loads:
		case <-time.After(60 * time.Second):
			t.Fatal("no page")
		}
		return p
	}
	run := func(p *page, script string) { scope.Post(func() { p.ref.InjectJavaScript(script) }) }
	file := s.inside + "/file"
	files := []struct{ name, script, url string }{
		{"link", fmt.Sprintf("(() => { const a=document.createElement('a'); a.href=%q; a.download='x.bin'; document.body.append(a); a.click(); return 1 })()", file), file},
	}
	if nsgotest.Target() != "linux" { // WebKitGTK downloads only what a link asks for
		files = append(files, []struct{ name, script, url string }{
			{"get", form("GET", file, ""), file + "?k=v1"}, {"post", form("POST", file, ""), file}, {"post 307", form("POST", via(s.inside, 307, file), ""), file},
		}...)
	}
	for _, c := range files {
		p := open() // a view each, as WebView2 lets a page start one download without a click
		run(p, c.script)
		select {
		case url := <-p.downloads:
			if url != c.url {
				t.Errorf("%s: download of %s, want %s", c.name, url, c.url)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s: no download of an allowed host's file", c.name)
		}
	}

	forms := map[string]string{"post": form("POST", s.outside+"/file", "")}
	if nsgotest.Target() != "android" { // which offers the app a redirected form's file as a download
		forms["post 307"] = form("POST", via(s.inside, 307, s.outside+"/file"), "")
	}
	p := open()
	for name, script := range forms {
		time.Sleep(time.Second)
		s.take()
		for len(p.errs) > 0 {
			<-p.errs
		}
		run(p, script)
		select {
		case err := <-p.errs:
			t.Logf("%s: %v", name, err)
		case url := <-p.downloads:
			t.Errorf("%s: download of %s", name, url)
		case <-time.After(20 * time.Second):
			t.Errorf("%s: not reported", name)
		}
		time.Sleep(2 * time.Second)
		if got := s.take(); slices.ContainsFunc(got, func(r string) bool { return strings.HasPrefix(r, "outside POST") }) {
			t.Errorf("%s: the form was sent to a host left out: %q", name, got)
		}
		if len(p.downloads) > 0 {
			t.Errorf("%s: download of %s", name, <-p.downloads)
		}
	}
}
