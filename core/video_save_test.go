package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSaveVideoLibraryResults(t *testing.T) {
	for _, tc := range []struct {
		os   OS
		dest string
	}{
		{OSIOS, "A1B2C3D4-E5F6/L0/002"},
		{OSAndroid, "content://media/external/video/media/42"},
	} {
		t.Run(string(tc.os), func(t *testing.T) {
			var cx *Scope
			h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
			h.commit()
			h.tree.SetEnvironment(Environment{OS: tc.os})
			for _, message := range []string{"", "video library access denied"} {
				answered := false
				cx.SaveVideo(VideoSaveOptions{Name: "clip.mp4", Data: []byte("ftypisom")}, func(saved bool, path string, err error) {
					answered = true
					wantSaved := message == ""
					wantPath := ""
					if wantSaved {
						wantPath = tc.dest
					}
					if saved != wantSaved || path != wantPath || (err != nil) != !wantSaved {
						t.Errorf("saved=%v path=%q error=%v for %q", saved, path, err, message)
					}
				})
				it := command(h.commit(), driver.ItemSaveFile)
				if it == nil || !it.Save().Video || it.Save().Photo || it.Save().MIME != "video/mp4" {
					t.Fatalf("video request = %+v", it)
				}
				if answered {
					t.Fatal("save completed before the video library answered")
				}
				ev := driver.Event{Kind: driver.EventFiles, Count: it.Count, Finished: message == "", Text: message}
				if message == "" {
					ev.Data = tc.dest
				}
				h.tree.Dispatch(ev)
				if !answered {
					t.Fatal("video library result was not delivered")
				}
			}
		})
	}
}

func TestSaveVideoRejectsUnsupportedTargetsAndInputs(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  Environment
		opts VideoSaveOptions
	}{
		{"macos", Environment{OS: OSMacOS}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"windows", Environment{OS: OSWindows}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"linux", Environment{OS: OSLinux}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"web", Environment{OS: OSWeb}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"simulated ios on web", Environment{OS: OSIOS, Simulated: true}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"simulated android on web", Environment{OS: OSAndroid, Simulated: true}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"watchos", Environment{OS: OSIOS, Idiom: IdiomWatch}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"tvos", Environment{OS: OSIOS, Idiom: IdiomTV}, VideoSaveOptions{Name: "a.mp4", Data: []byte{1}}},
		{"empty data", Environment{OS: OSIOS}, VideoSaveOptions{Name: "a.mp4"}},
		{"non-video mime", Environment{OS: OSAndroid}, VideoSaveOptions{Name: "photo.jpg", Data: []byte{1}}},
		{"non-video document", Environment{OS: OSIOS}, VideoSaveOptions{Name: "doc.pdf", Data: []byte("%PDF")}},
		{"missing file", Environment{OS: OSIOS}, VideoSaveOptions{Path: filepath.Join(t.TempDir(), "missing.mp4")}},
		{"source uri on ios", Environment{OS: OSIOS}, VideoSaveOptions{Name: "clip.mp4", SourceURI: "content://provider/video/1"}},
		{"non-content source uri", Environment{OS: OSAndroid}, VideoSaveOptions{Name: "clip.mp4", SourceURI: "file:///tmp/clip.mp4"}},
		{"bare content scheme", Environment{OS: OSAndroid}, VideoSaveOptions{Name: "clip.mp4", SourceURI: "content://"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cx *Scope
			h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
			h.commit()
			h.tree.SetEnvironment(tc.env)
			called := false
			cx.SaveVideo(tc.opts, func(saved bool, path string, err error) {
				called = true
				if saved || path != "" || err == nil {
					t.Errorf("got saved=%v path=%q err=%v, want failure with error", saved, path, err)
				}
			})
			if !called {
				t.Fatal("callback was not called")
			}
			if it := command(h.commit(), driver.ItemSaveFile); it != nil {
				t.Fatalf("unexpected ItemSaveFile emitted: %+v", it)
			}
		})
	}
}

func TestSaveVideoNormalizesMIMEPathAndSourceURI(t *testing.T) {
	file := filepath.Join(t.TempDir(), "recording.mov")
	if err := os.WriteFile(file, []byte("moov"), 0o600); err != nil {
		t.Fatal(err)
	}
	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.commit()
	h.tree.SetEnvironment(Environment{OS: OSAndroid})

	cx.SaveVideo(VideoSaveOptions{Name: "..", Path: file}, nil)
	it := command(h.commit(), driver.ItemSaveFile)
	if it == nil || !it.Save().Video || it.Save().Name != "recording.mov" || it.Save().MIME != "video/quicktime" || it.Save().Path != file {
		t.Fatalf("path save request = %+v, want Name=recording.mov MIME=video/quicktime", it)
	}

	cx.SaveVideo(VideoSaveOptions{Name: "clip.mp4", MIME: " VIDEO/MP4; codecs=avc1 ", Data: []byte{1}}, nil)
	it = command(h.commit(), driver.ItemSaveFile)
	if it == nil || !it.Save().Video || it.Save().MIME != "video/mp4" {
		t.Fatalf("normalized MIME request = %+v, want MIME=video/mp4", it)
	}

	const uri = "content://com.android.externalstorage.documents/tree/primary%3AMovies/document/primary%3AMovies%2Ftake.mp4"
	cx.SaveVideo(VideoSaveOptions{Name: "dir/take.mp4", Path: "/nonexistent/ignored.mp4", SourceURI: uri, Data: []byte{9}}, nil)
	it = command(h.commit(), driver.ItemSaveFile)
	if it == nil || !it.Save().Video || it.Save().SourceURI != uri || it.Save().Path != "" || it.Save().Data != nil || it.Save().Name != "take.mp4" || it.Save().MIME != "video/mp4" {
		t.Fatalf("source URI request = %+v, want SourceURI=%q Path=\"\" Data=nil Name=take.mp4 MIME=video/mp4", it, uri)
	}
}
