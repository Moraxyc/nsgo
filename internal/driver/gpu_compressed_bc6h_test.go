package driver

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

type bc6hReference struct {
	signed bool
	mode   string
	block  []byte
	texels [16][3]uint16
}

// loadBC6HReference reads testdata/bc6h/reference.txt, whose header comment says where its decoded texels come from.
func loadBC6HReference(t *testing.T) []bc6hReference {
	t.Helper()
	f, err := os.Open("testdata/bc6h/reference.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var refs []bc6hReference
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Fields(text)
		if len(fields) != 3+16 {
			t.Fatalf("reference line %d has %d fields, want 19", line, len(fields))
		}
		r := bc6hReference{mode: fields[1]}
		switch fields[0] {
		case "uf16":
		case "sf16":
			r.signed = true
		default:
			t.Fatalf("reference line %d: unknown format %q", line, fields[0])
		}
		if r.block, err = hex.DecodeString(fields[2]); err != nil || len(r.block) != 16 {
			t.Fatalf("reference line %d: bad block %q: %v", line, fields[2], err)
		}
		for i := range 16 {
			raw, err := hex.DecodeString(fields[3+i])
			if err != nil || len(raw) != 6 {
				t.Fatalf("reference line %d: bad texel %q: %v", line, fields[3+i], err)
			}
			for ch := range 3 {
				r.texels[i][ch] = binary.BigEndian.Uint16(raw[ch*2:])
			}
		}
		refs = append(refs, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return refs
}

func TestDecodeBC6HBlockMatchesReference(t *testing.T) {
	covered := map[string]int{}
	for i, r := range loadBC6HReference(t) {
		var got [16][3]uint16
		decodeBC6HBlock(r.block, r.signed, &got)
		for px := range 16 {
			if got[px] != r.texels[px] {
				t.Errorf("block %d (%s signed=%v %x) texel %d = %04x, want %04x", i, r.mode, r.signed, r.block, px, got[px], r.texels[px])
				break
			}
		}
		format := "uf16"
		if r.signed {
			format = "sf16"
		}
		covered[format+" "+r.mode]++
	}
	for _, format := range []string{"uf16", "sf16"} {
		for _, mode := range []string{"mode1", "mode2", "mode3", "mode4", "mode5", "mode6", "mode7", "mode8", "mode9", "mode10", "mode11", "mode12", "mode13", "mode14", "reserved"} {
			if covered[format+" "+mode] == 0 {
				t.Errorf("reference covers no %s %s block", format, mode)
			}
		}
	}
}

func TestBC6HModeLayoutsFillTheHeader(t *testing.T) {
	for i, m := range bc6hModes {
		bits := m.modeBits
		for _, s := range m.segs {
			bits += int(s.n)
		}
		want := 82
		if m.regions == 1 {
			want = 65
		}
		if bits != want {
			t.Errorf("mode %d header has %d bits, want %d", i+1, bits, want)
		}
	}
}

// The software device keeps a BC6H upload's HDR values, above 1 and below 0, across a padded row stride and a partial region, while the RGBA8 fallback clamps them.
func TestSoftwareBC6HUploadKeepsHDR(t *testing.T) {
	var uf, sf bc6hReference
	for _, r := range loadBC6HReference(t) {
		if !r.signed && uf.block == nil && r.mode != "reserved" && r.texels[0][0] > 0x3c00 && r.texels[0] != r.texels[15] {
			uf = r
		}
		if r.signed && sf.block == nil && r.texels[0][0]&0x8000 != 0 && r.texels[0][0]&0x7fff > 0x3c00 {
			sf = r
		}
	}
	if uf.block == nil || sf.block == nil {
		t.Fatal("reference has no unsigned block above 1 or signed block below -1")
	}
	for _, tc := range []struct {
		format GPUTextureFormat
		ref    bc6hReference
	}{{GPUFormatBC6HRGBUfloat, uf}, {GPUFormatBC6HRGBFloat, sf}} {
		t.Run(tc.format.String(), func(t *testing.T) {
			// Two copies of the block side by side, each row padded to 48 bytes, written into the right 4x4 of an 8x4 texture.
			src := make([]byte, 48)
			copy(src, tc.ref.block)
			copy(src[16:], tc.ref.block)
			dst := make([]float32, 8*4*4)
			if err := decodeCompressedToFloats(tc.format, dst, 8, 4, 4, 0, 4, 4, GPUDataLayout{BytesPerRow: 48}, src); err != nil {
				t.Fatal(err)
			}
			for y := range 4 {
				for x := range 8 {
					got := [4]float32(dst[(y*8+x)*4:])
					if x < 4 {
						if got != ([4]float32{}) {
							t.Fatalf("texel (%d,%d) outside the region = %v, want untouched", x, y, got)
						}
						continue
					}
					h := tc.ref.texels[y*4+x-4]
					want := [4]float32{float16ToFloat32(h[0]), float16ToFloat32(h[1]), float16ToFloat32(h[2]), 1}
					if got != want {
						t.Fatalf("texel (%d,%d) = %v, want %v", x, y, got, want)
					}
				}
			}
			var rgba [64]byte
			decodeCompressedBlock(tc.format, tc.ref.block, &rgba)
			wantR := uint8(255)
			if tc.ref.signed {
				wantR = 0
			}
			if rgba[0] != wantR || rgba[3] != 255 {
				t.Errorf("RGBA8 fallback texel 0 = %v, want red %d alpha 255", rgba[:4], wantR)
			}
		})
	}
}
