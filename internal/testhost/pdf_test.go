package testhost

import (
	"bytes"
	"compress/zlib"
	"strings"
	"testing"
)

func TestPDFPages(t *testing.T) {
	const objects = "<< /Type /Pages /Count 2 /Kids [2 0 R 3 0 R] >> << /Type /Page /MediaBox [ 0 0 150 3000.75 ] >> << /Type /Page >>"
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	z.Write([]byte(objects + strings.Repeat(" ", 500))) // short text would be stored as it is
	z.Close()
	for name, data := range map[string]string{"plain": "%PDF-1.4\n" + objects, "compressed": "%PDF-1.5\n1 0 obj << /Type /ObjStm >>\nstream\n" + packed.String() + "\nendstream"} {
		if pages, width, height, err := PDFPages([]byte(data)); err != nil || pages != 2 || width != 150 || height != 3000.75 {
			t.Errorf("%s: %d pages of %gx%g (%v), want 2 of 150x3000.75", name, pages, width, height, err)
		}
	}
	if _, _, _, err := PDFPages([]byte("\x89PNG")); err == nil {
		t.Error("a PNG reads as a PDF")
	}
}
