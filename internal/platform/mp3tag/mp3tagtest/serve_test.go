package mp3tagtest

import (
	"bytes"
	"io"
	"net/http"
	"testing"
)

func TestSlowlyServesTheWholeFileAsAudio(t *testing.T) {
	data := make([]byte, 700)
	for i := range data {
		data[i] = byte(i)
	}
	resp, err := http.Get(Serve(t, data, Slowly))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "audio/mpeg" {
		t.Errorf("Content-Type = %q, want audio/mpeg", ct)
	}
	if !bytes.Equal(got, data) {
		t.Errorf("body = %d bytes, want the %d bytes served", len(got), len(data))
	}
}
