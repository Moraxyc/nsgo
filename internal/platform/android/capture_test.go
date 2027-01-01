package android

import (
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestCaptureCapabilityGate keeps ItemCapture away from a runtime built before SurfaceCapture.java, which would misread the rest of the batch, answering it unavailable instead, and passes it to a runtime that sets capCapture.
func TestCaptureCapabilityGate(t *testing.T) {
	batch := &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemCapture, Count: 7},
		{Kind: driver.ItemKeepAwake},
		{Kind: driver.ItemCapture, ID: 3, Count: 8},
	}}
	var answers []driver.Event
	out := filterCaptures(false, batch, func(ev driver.Event) { answers = append(answers, ev) })
	if len(batch.Items) != 3 || len(out.Items) != 1 || out.Items[0].Kind != driver.ItemKeepAwake {
		t.Fatalf("an older runtime received capture items, or the original batch changed: %+v", out.Items)
	}
	if len(answers) != 2 {
		t.Fatalf("answers %+v, want one per capture", answers)
	}
	for i, want := range []uint32{7, 8} {
		if ev := answers[i]; ev.Kind != driver.EventFiles || ev.Count != want || ev.Text != driver.NoCapture {
			t.Errorf("capture %d answered %+v, want EventFiles %d with driver.NoCapture", i, ev, want)
		}
	}
	if filterCaptures(true, batch, func(driver.Event) { t.Fatal("a capable runtime's capture was answered in Go") }) != batch {
		t.Fatal("a capable runtime's batch was copied")
	}

	if capCapture == 0 || capCapture&(capCapture-1) != 0 || capCapture&(capExtendedSensors|capAuthSession|capVideoPiP) != 0 {
		t.Fatalf("capCapture %d is not a free single bit of the fourth byte", capCapture)
	}
	testhost.RequireSource(t)
	protocol, err := os.ReadFile("java/dev/oneo/nsgo/Protocol.java")
	if err != nil {
		t.Fatal(err)
	}
	if m := regexp.MustCompile(`static final int CAP_CAPTURE = (\d+);`).FindSubmatch(protocol); m == nil || string(m[1]) != strconv.Itoa(capCapture) {
		t.Fatalf("Protocol.java's CAP_CAPTURE is %q, protocol.go's capCapture %d", m, capCapture)
	}
}

// TestWebSubresourcesCapabilityGate keeps a web view's subresource policy from a runtime built before WebNode read it, which would misread the rest of the batch, loading nothing in the view instead and saying why, passes it to a runtime that sets capWebSubresources, writes it after the headers behind the flags' eighth bit, and holds Protocol.java and NsgoView.java to Go.
func TestWebSubresourcesCapabilityGate(t *testing.T) {
	policy := &driver.WebSubresources{Hosts: []string{"cdn.example.com", "*.img.example"}, Schemes: []string{"data"}}
	held := driver.WebConfig{Source: driver.WebSource{HTML: "<img src=https://tracker.example/p>"}, Subresources: policy}
	batch := &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemWeb, ID: 4, Payload: &held},
		{Kind: driver.ItemWeb, ID: 5, Payload: &driver.WebConfig{Source: driver.WebSource{HTML: "<p>hi</p>"}}},
	}}
	var answers []driver.Event
	out := filterWebSubresources(false, batch, func(ev driver.Event) { answers = append(answers, ev) })
	if c := out.Items[0].Web(); c.Subresources != nil || c.Source.Src != "about:blank" || c.Source.HTML != "" {
		t.Fatalf("an older runtime got %+v", c)
	}
	if batch.Items[0].Web().Subresources != policy || out.Items[1].Web() != batch.Items[1].Web() {
		t.Fatal("the original batch changed, or a view without a policy did")
	}
	if len(answers) != 1 || answers[0].Kind != driver.EventError || answers[0].ID != 4 {
		t.Fatalf("answers %+v, want one EventError for view 4", answers)
	}
	if filterWebSubresources(true, batch, func(driver.Event) { t.Fatal("a capable runtime's view was refused") }) != batch {
		t.Fatal("a capable runtime's batch was copied")
	}

	var w writer
	writeWebConfig(&w, &held)
	r := reader{w.buf}
	for range 7 {
		r.str() // the source, scripts and user agents
	}
	flags := r.byte()
	r.str()
	r.str()
	r.str()
	if n := r.u32(); n != 0 {
		t.Fatalf("%d headers, want none", n)
	}
	if hosts, schemes := r.str(), r.str(); flags&(1<<7) == 0 || hosts != "cdn.example.com *.img.example" || schemes != "data" || len(r.buf) != 0 {
		t.Fatalf("flags %08b, hosts %q, schemes %q, %d bytes left", flags, hosts, schemes, len(r.buf))
	}
	w = writer{}
	writeWebConfig(&w, &driver.WebConfig{})
	if r := (reader{w.buf[len(w.buf)-4-3*4-1:]}); r.byte()&(1<<7) != 0 {
		t.Error("a view without a policy set the flags' eighth bit")
	}

	for _, c := range []struct {
		tail []byte
		want byte
	}{{nil, 0}, {[]byte{capWebSubresources}, capWebSubresources}} {
		r := reader{c.tail}
		if got := readFifthCapabilities(&r); got != c.want || len(r.buf) != 0 {
			t.Errorf("fifth byte %v: read %d, want %d", c.tail, got, c.want)
		}
	}
	testhost.RequireSource(t)
	protocol, err := os.ReadFile("java/dev/oneo/nsgo/Protocol.java")
	if err != nil {
		t.Fatal(err)
	}
	if m := regexp.MustCompile(`static final int CAP_WEB_SUBRESOURCES = (\d+);`).FindSubmatch(protocol); m == nil || string(m[1]) != strconv.Itoa(capWebSubresources) {
		t.Errorf("Protocol.java's CAP_WEB_SUBRESOURCES is %q, protocol.go's capWebSubresources %d", m, capWebSubresources)
	}
	view, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`d\.writeByte\([^;]*Protocol\.CAP_WEB_SUBRESOURCES[^;]*\);`).Match(view) {
		t.Error("NsgoView.environment does not write the fifth capability byte")
	}
}

// TestWebSnapshotCapabilityGate answers WebSnapshot commands unavailable for a runtime built before WebNode.snapshot, which would read them and never answer, passes them to one that sets capWebSnapshot in the environment's fifth byte, and holds Protocol.java's constants to Go's.
func TestWebSnapshotCapabilityGate(t *testing.T) {
	snapshot := driver.MountItem{Kind: driver.ItemWebCommand, ID: 3, WebCommand: driver.WebSnapshotPage, Count: 9, Payload: &driver.WebSnapshot{FullPage: true}}
	batch := &driver.MountBatch{Items: []driver.MountItem{
		{Kind: driver.ItemWebCommand, ID: 3, WebCommand: driver.WebReload},
		snapshot,
	}}
	var answers []driver.Event
	out := filterWebSnapshots(false, batch, func(ev driver.Event) { answers = append(answers, ev) })
	if len(batch.Items) != 2 || len(out.Items) != 1 || out.Items[0].WebCommand != driver.WebReload {
		t.Fatalf("an older runtime received a snapshot, or the original batch changed: %+v", out.Items)
	}
	if len(answers) != 1 || answers[0].Kind != driver.EventFiles || answers[0].Count != 9 || answers[0].Text != driver.NoWebSnapshot {
		t.Fatalf("answers %+v, want EventFiles 9 with driver.NoWebSnapshot", answers)
	}
	find := driver.NewWebFindItem(3, 10, &driver.WebFind{Text: "word"})
	answers = nil
	out = filterWebSnapshots(true, &driver.MountBatch{Items: []driver.MountItem{snapshot, find}}, func(ev driver.Event) { answers = append(answers, ev) })
	if len(out.Items) != 1 || out.Items[0].WebCommand != driver.WebSnapshotPage || len(answers) != 1 || answers[0].Count != 10 || answers[0].Text != driver.NoWebFind {
		t.Fatalf("a find reached the runtime or went unanswered: %+v, answers %+v", out.Items, answers)
	}
	if filterWebSnapshots(true, batch, func(driver.Event) { t.Fatal("a capable runtime's snapshot was answered in Go") }) != batch {
		t.Fatal("a capable runtime's batch was copied")
	}
	pdf := &driver.MountBatch{Items: []driver.MountItem{driver.NewWebSnapshotItem(3, 10, &driver.WebSnapshot{PDF: true}), snapshot}}
	answers = nil
	out = filterWebSnapshots(true, pdf, func(ev driver.Event) { answers = append(answers, ev) })
	if len(out.Items) != 1 || out.Items[0].Count != 9 || len(answers) != 1 || answers[0].Count != 10 || answers[0].Text != driver.NoWebSnapshot {
		t.Fatalf("a PDF asked of a capable runtime left %+v and answered %+v, want only the PDF answered unavailable", out.Items, answers)
	}

	for _, c := range []struct {
		tail []byte
		want byte
	}{{nil, 0}, {[]byte{capWebSnapshot}, capWebSnapshot}} {
		r := reader{c.tail}
		if got := readFifthCapabilities(&r); got != c.want || len(r.buf) != 0 {
			t.Errorf("fifth byte %v: read %d, want %d", c.tail, got, c.want)
		}
	}

	testhost.RequireSource(t)
	protocol, err := os.ReadFile("java/dev/oneo/nsgo/Protocol.java")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		`static final int CAP_WEB_SNAPSHOT = (\d+);`:    strconv.Itoa(capWebSnapshot),
		`static final int WEB_SNAPSHOT = (\d+);`:        strconv.Itoa(int(driver.WebSnapshotPage)),
		`static final String NO_WEB_SNAPSHOT = "(.*)";`: driver.NoWebSnapshot,
	} {
		if m := regexp.MustCompile(name).FindSubmatch(protocol); m == nil || string(m[1]) != want {
			t.Errorf("Protocol.java's %s is %q, want %q", name, m, want)
		}
	}
	view, err := os.ReadFile("java/dev/oneo/nsgo/NsgoView.java")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`d\.writeByte\([^;]*Protocol\.CAP_WEB_SNAPSHOT[^;]*\);`).Match(view) {
		t.Error("NsgoView.environment does not write the fifth capability byte")
	}
}
