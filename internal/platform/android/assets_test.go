//go:build android || nsgoandroidhost

package android

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"sync"
	"testing"
)

func TestAndroidReadAssetProgress(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()

	s := &surface{out: pw}
	s.extendedMessages.Store(true)

	type sample struct{ loaded, total int64 }
	chunk1Seen := make(chan struct{})
	var mu sync.Mutex
	var samples []sample

	done := make(chan struct{})
	var gotData []byte
	var gotErr error
	go func() {
		defer close(done)
		gotData, gotErr = s.readAssetProgress(context.Background(), "models/hero.glb", func(loaded, total int64) {
			mu.Lock()
			samples = append(samples, sample{loaded, total})
			n := len(samples)
			mu.Unlock()
			if n == 1 {
				close(chunk1Seen)
			}
		})
	}()

	kind, payload, err := readMessage(bufio.NewReader(pr))
	if err != nil {
		t.Fatalf("readMessage: %v", err)
	}
	if kind != msgExtended {
		t.Fatalf("kind = %d, want msgExtended", kind)
	}
	r := reader{buf: payload}
	if sub := r.byte(); sub != extAssetRead {
		t.Fatalf("sub = %d, want extAssetRead", sub)
	}
	id := r.u64()
	if path := r.str(); path != "models/hero.glb" {
		t.Fatalf("path = %q, want models/hero.glb", path)
	}

	sendReply := func(status byte, body []byte) {
		var w writer
		w.u64(id)
		w.byte(status)
		w.buf = append(w.buf, body...)
		rep := reader{buf: w.buf}
		s.assets.reply(&rep)
	}

	sendReply(assetChunk, []byte("abcd"))
	<-chunk1Seen
	sendReply(assetChunk, []byte("efghij"))
	sendReply(assetDone, nil)
	<-done

	if gotErr != nil || string(gotData) != "abcdefghij" {
		t.Fatalf("readAssetProgress = %q, %v", gotData, gotErr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(samples) < 2 {
		t.Fatalf("samples = %v, want chunk progress plus completion", samples)
	}
	if samples[0] != (sample{4, 0}) {
		t.Fatalf("first sample = %v, want {4 0}", samples[0])
	}
	if last := samples[len(samples)-1]; last != (sample{10, 10}) {
		t.Fatalf("last sample = %v, want {10 10}", last)
	}

	// Missing asset reports fs.ErrNotExist with no progress.
	var missingProgress bool
	doneMissing := make(chan struct{})
	var missingErr error
	go func() {
		defer close(doneMissing)
		_, missingErr = s.readAssetProgress(context.Background(), "missing.bin", func(int64, int64) {
			missingProgress = true
		})
	}()
	_, payload2, err := readMessage(bufio.NewReader(pr))
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("readMessage 2: %v", err)
	}
	r2 := reader{buf: payload2}
	_ = r2.byte()
	id2 := r2.u64()
	var w2 writer
	w2.u64(id2)
	w2.byte(assetMissing)
	rep2 := reader{buf: w2.buf}
	s.assets.reply(&rep2)
	<-doneMissing
	if !errors.Is(missingErr, fs.ErrNotExist) || missingProgress {
		t.Fatalf("missing err=%v progress=%v", missingErr, missingProgress)
	}
}

// Without an APK of its own, as with the app on the developer's computer, an asset opens from the bytes AssetManager reads.
func TestAndroidOpenAssetFallsBackToAssetManager(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()
	s := &surface{out: pw}
	s.extendedMessages.Store(true)
	in := bufio.NewReader(pr)
	answer := func(want string, status byte, body string) {
		_, payload, err := readMessage(in)
		if err != nil {
			t.Error(err)
			return
		}
		r := reader{buf: payload}
		_ = r.byte()
		id := r.u64()
		if path := r.str(); path != want {
			t.Errorf("path = %q, want %q", path, want)
		}
		send := func(status byte, body string) {
			var w writer
			w.u64(id)
			w.byte(status)
			w.buf = append(w.buf, body...)
			s.assets.reply(&reader{buf: w.buf})
		}
		if status == assetDone {
			send(assetChunk, body)
			body = ""
		}
		send(status, body)
	}
	go answer("nsgo-test/none.ogg", assetDone, "0123456789")
	f, err := s.openAsset(t.Context(), "nsgo-test/none.ogg")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := make([]byte, 3)
	if n, err := f.ReadRange(t.Context(), got, 6); string(got[:n]) != "678" || err != nil || f.Size() != 10 {
		t.Errorf("ReadRange = %q, %v, size %d", got[:n], err, f.Size())
	}
	go answer("nsgo-test/missing", assetMissing, "")
	if _, err := s.openAsset(t.Context(), "nsgo-test/missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing asset = %v, want fs.ErrNotExist", err)
	}
}
