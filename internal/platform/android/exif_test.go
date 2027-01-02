package android

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/exif/exiftest"
)

// TestExifMatchesGo holds Exif.java to internal/exif: the same orientation for each file, from its bytes and from a stream read only as far as it must be, and the same turn of its pixels.
func TestExifMatchesGo(t *testing.T) {
	dir := t.TempDir()
	var files, want []string
	add := func(name string, data []byte) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
		want = append(want, fmt.Sprint(exif.Orientation(bytes.NewReader(data))))
	}
	for _, format := range exiftest.Formats {
		for turn := 1; turn <= 8; turn++ {
			add(fmt.Sprint(format, turn), exiftest.Encode(format, turn))
		}
		data := exiftest.Encode(format, 6)
		for n := 1; n < len(data) && n < 120; n += 3 {
			add(fmt.Sprint(format, "cut", n), data[:n])
		}
	}
	png := exiftest.EncodeStored("png", 20, 30, 1)
	little := exiftest.TIFF(binary.LittleEndian, 8)
	add("little", exiftest.WithEXIF(png, little))
	add("range", exiftest.WithEXIF(png, exiftest.TIFF(binary.BigEndian, 9)))
	add("last", bytes.Join([][]byte{png[:len(png)-12], exiftest.PNGChunk("eXIf", little), png[len(png)-12:]}, nil))
	// Past the head kept in memory, and the prefix looked for before it, which a stream has to go back for.
	profile := exiftest.PNGChunk("iCCP", make([]byte, 9000))
	add("far", bytes.Join([][]byte{png[:33], profile, exiftest.PNGChunk("eXIf", little), png[33:]}, nil))
	webp := exiftest.Encode("webp", 5)
	exifAt := bytes.LastIndex(webp, []byte("EXIF"))
	filler := binary.LittleEndian.AppendUint32([]byte("XMP "), 9001)
	add("farwebp", bytes.Join([][]byte{webp[:exifAt], append(filler, make([]byte, 9002)...), webp[exifAt:]}, nil))

	turned := make([]string, 0, 8)
	for turn := 1; turn <= 8; turn++ {
		pix := make([]byte, 6*4)
		src := make([]byte, 6*4)
		for i := range 6 {
			src[i*4] = byte(i)
		}
		exif.OrientPixels(pix, src, 3, 2, 12, turn)
		var b strings.Builder
		for i := range 6 {
			fmt.Fprint(&b, pix[i*4])
		}
		turned = append(turned, b.String())
	}
	list := filepath.Join(dir, "list")
	if err := os.WriteFile(list, []byte(strings.Join(files, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runJava(t, "ExifHarness", fmt.Sprintf(`package dev.oneo.nsgo;

import java.io.FileInputStream;
import java.nio.file.*;
import java.util.*;

public class ExifHarness {
    public static void main(String[] args) throws Exception {
        List<String> files = Files.readAllLines(Paths.get(%q));
        String[] want = %q.split(" ");
        for (int i = 0; i < files.size(); i++) {
            String file = files.get(i);
            int bytes = Exif.orientation(Files.readAllBytes(Paths.get(file)));
            try (Exif.Source src = new Exif.Source(() -> new FileInputStream(file))) {
                int stream = Exif.orientation(src);
                boolean prefixed = Exif.prefixedWebP(src);
                if (prefixed != Paths.get(file).getFileName().toString().matches("prefixed-webp[1-8]") && !file.contains("cut"))
                    throw new AssertionError(file + ": prefixed is " + prefixed);
                if (prefixed && !file.contains("cut")) {
                    byte[] bare = Exif.withoutPrefix(Files.readAllBytes(Paths.get(file)));
                    if (Exif.prefixedWebP(new Exif.Source(bare)) || Exif.orientation(bare) != bytes)
                        throw new AssertionError(file + ": still prefixed, or turned otherwise, without its prefix");
                }
                if (bytes != Integer.parseInt(want[i]) || stream != bytes)
                    throw new AssertionError(file + ": " + bytes + " from bytes, " + stream + " from a stream, want " + want[i]);
            }
        }
        String[] turned = %q.split(" ");
        for (int turn = 2; turn <= 8; turn++) {
            StringBuilder got = new StringBuilder();
            for (int p : Exif.turn(new int[] {0, 1, 2, 3, 4, 5}, 3, 2, turn)) got.append(p);
            if (!got.toString().equals(turned[turn - 1])) throw new AssertionError(turn + ": " + got + ", want " + turned[turn - 1]);
        }
        System.out.println("ok");
    }
}
`, list, strings.Join(want, " "), strings.Join(turned, " ")), "Exif.java")
}
