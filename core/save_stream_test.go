package core

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestSaveFileSourceURI(t *testing.T) {
	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.commit()
	h.tree.SetEnvironment(Environment{OS: OSAndroid})
	h.commit()

	const contentURI = "content://10@com.android.externalstorage.documents/tree/primary%3ADashcam/document/primary%3ADashcam%2Fclip%201.mp4"
	var saved bool
	var savedPath string
	var saveErr error
	answered := 0
	done := func(ok bool, path string, err error) {
		saved, savedPath, saveErr = ok, path, err
		answered++
	}

	// Valid Android content:// SourceURI takes precedence over Path, Open and Data.
	openCalled := false
	cx.SaveFile(SaveOptions{
		Name:      "../clips/front.mp4",
		SourceURI: contentURI,
		Path:      filepath.Join(t.TempDir(), "missing.mp4"),
		Open: func() (io.ReadCloser, error) {
			openCalled = true
			return io.NopCloser(strings.NewReader("ignored")), nil
		},
		Data: []byte("ignored"),
	}, done)
	it := command(h.commit(), driver.ItemSaveFile)
	if it == nil {
		t.Fatal("missing ItemSaveFile")
	}
	req := it.Save()
	if req.SourceURI != contentURI || req.Path != "" || req.Opener != nil || req.Data != nil || req.Name != "front.mp4" || req.MIME != "video/mp4" {
		t.Fatalf("save request = %+v", req)
	}
	if openCalled {
		t.Fatal("Open was called when SourceURI took precedence")
	}
	h.tree.Dispatch(driver.Event{Kind: driver.EventFiles, Count: it.Count, Finished: true, Data: "content://dest/front.mp4"})
	if answered != 1 || !saved || savedPath != "content://dest/front.mp4" || saveErr != nil {
		t.Fatalf("result = saved:%v path:%q err:%v (answered=%d)", saved, savedPath, saveErr, answered)
	}

	// Default name falls back to "file" when Name is omitted with content://.
	cx.SaveFile(SaveOptions{SourceURI: contentURI}, nil)
	it = command(h.commit(), driver.ItemSaveFile)
	if it == nil || it.Save().Name != "file" || it.Save().SourceURI != contentURI {
		t.Fatalf("default name request = %+v", it)
	}

	// Invalid SourceURI schemes and malformed content URIs are rejected upfront.
	for _, bad := range []string{
		"content://",
		"content:///no-authority",
		"content://downloads/a b.mp4",
		"http://example.com/clip.mp4",
		"https://example.com/clip.mp4",
		"blob:https://example.com/uuid#clip.mp4",
	} {
		saveErr = nil
		cx.SaveFile(SaveOptions{Name: "clip.mp4", SourceURI: bad}, done)
		if saveErr == nil || command(h.commit(), driver.ItemSaveFile) != nil {
			t.Errorf("SourceURI %q: err=%v, want immediate rejection with no ItemSaveFile", bad, saveErr)
		}
	}

	// Content URIs are rejected off Android, including simulated Android on the web.
	for _, env := range []Environment{
		{OS: OSMacOS},
		{OS: OSIOS},
		{OS: OSWindows},
		{OS: OSLinux},
		{OS: OSWeb},
		{OS: OSAndroid, Simulated: true},
	} {
		h.tree.SetEnvironment(env)
		h.commit()
		saveErr = nil
		cx.SaveFile(SaveOptions{Name: "clip.mp4", SourceURI: contentURI}, done)
		if saveErr == nil || command(h.commit(), driver.ItemSaveFile) != nil {
			t.Errorf("env %+v: content SourceURI err=%v, want rejection", env, saveErr)
		}
	}

	// Local file:// URL (as Directory.MediaURI returns on desktops and iOS) resolves to Path.
	dir := t.TempDir()
	clip := filepath.Join(dir, "sentry clip.mp4")
	if err := os.WriteFile(clip, []byte("mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	mediaURI, err := (Directory{Path: dir}).MediaURI("sentry clip.mp4")
	if err != nil {
		t.Fatalf("MediaURI: %v", err)
	}
	h.tree.SetEnvironment(Environment{OS: OSMacOS})
	h.commit()
	cx.SaveFile(SaveOptions{SourceURI: mediaURI}, nil)
	it = command(h.commit(), driver.ItemSaveFile)
	if it == nil || it.Save().SourceURI != "" || it.Save().Path != clip || it.Save().Name != "sentry clip.mp4" || it.Save().MIME != "video/mp4" {
		t.Fatalf("file:// SourceURI request = %+v, want Path=%q", it, clip)
	}

	// Directory file:// URL and missing file:// URL are rejected.
	saveErr = nil
	cx.SaveFile(SaveOptions{SourceURI: driver.FilePathURL(dir)}, done)
	if saveErr == nil || command(h.commit(), driver.ItemSaveFile) != nil {
		t.Errorf("directory file:// URL err=%v, want rejection", saveErr)
	}
	saveErr = nil
	cx.SaveFile(SaveOptions{SourceURI: driver.FilePathURL(filepath.Join(dir, "missing.mp4"))}, done)
	if saveErr == nil || command(h.commit(), driver.ItemSaveFile) != nil {
		t.Errorf("missing file:// URL err=%v, want rejection", saveErr)
	}

	// Web rejects file:// SourceURI.
	h.tree.SetEnvironment(Environment{OS: OSWeb})
	h.commit()
	saveErr = nil
	cx.SaveFile(SaveOptions{SourceURI: mediaURI}, done)
	if saveErr == nil || command(h.commit(), driver.ItemSaveFile) != nil {
		t.Errorf("web file:// URL err=%v, want rejection", saveErr)
	}
}

func TestSaveFileOpenAndChooseSaveDestination(t *testing.T) {
	var cx *Scope
	h := newHost(t, Size{Width: 100, Height: 100}, func(c *Scope) Node { cx = c; return View{} })
	h.commit()
	h.tree.SetEnvironment(Environment{OS: OSMacOS})
	h.commit()

	called := 0
	opener := func() (io.ReadCloser, error) {
		called++
		return io.NopCloser(strings.NewReader("streamed")), nil
	}
	cx.SaveFile(SaveOptions{Name: "export.mp4", Open: opener, Data: []byte("ignored")}, nil)
	it := command(h.commit(), driver.ItemSaveFile)
	if it == nil {
		t.Fatal("missing ItemSaveFile")
	}
	req := it.Save()
	if req.Opener == nil || req.SourceURI != "" || req.Path != "" || req.Data != nil || req.Name != "export.mp4" || req.MIME != "video/mp4" {
		t.Fatalf("open save request = %+v", req)
	}
	if called != 0 {
		t.Fatalf("Open called %d times during SaveFile emit, want 0", called)
	}

	// ChooseSaveDestination ignores SourceURI (even invalid) and Open.
	cx.ChooseSaveDestination(SaveOptions{
		Name:      "chosen.mp4",
		SourceURI: "https://invalid.example/ignored",
		Open:      opener,
		Data:      []byte("ignored"),
	}, nil)
	it = command(h.commit(), driver.ItemSaveFile)
	if it == nil || !it.Save().ChooseOnly || it.Save().SourceURI != "" || it.Save().Opener != nil || it.Save().Path != "" || it.Save().Data != nil {
		t.Fatalf("ChooseSaveDestination request = %+v", it)
	}
	if called != 0 {
		t.Fatalf("Open called %d times during ChooseSaveDestination, want 0", called)
	}
}
