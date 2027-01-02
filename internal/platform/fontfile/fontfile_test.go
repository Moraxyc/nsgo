package fontfile

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"sort"
	"testing"

	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/gosmallcaps"
)

func wrapAsWOFF1(t *testing.T, sfntData []byte) []byte {
	t.Helper()
	flavor := binary.BigEndian.Uint32(sfntData[0:4])
	numTables := int(binary.BigEndian.Uint16(sfntData[4:6]))
	type tbl struct {
		tag      uint32
		raw      []byte
		comp     []byte
		checksum uint32
	}
	tables := make([]tbl, numTables)
	for i := range numTables {
		rec := 12 + 16*i
		tag := binary.BigEndian.Uint32(sfntData[rec : rec+4])
		off := binary.BigEndian.Uint32(sfntData[rec+8 : rec+12])
		length := binary.BigEndian.Uint32(sfntData[rec+12 : rec+16])
		raw := sfntData[off : off+length]
		padded := make([]byte, (len(raw)+3)&^3)
		copy(padded, raw)
		var sum uint32
		for j := 0; j < len(padded); j += 4 {
			if tag == 0x68656164 && j == 8 {
				continue
			}
			sum += binary.BigEndian.Uint32(padded[j : j+4])
		}
		var buf bytes.Buffer
		zw := zlib.NewWriter(&buf)
		_, _ = zw.Write(raw)
		_ = zw.Close()
		comp := raw
		if buf.Len() < len(raw) {
			comp = buf.Bytes()
		}
		tables[i] = tbl{tag: tag, raw: raw, comp: comp, checksum: sum}
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	totalSfntSize := uint32(12 + 16*numTables)
	for _, tb := range tables {
		totalSfntSize += uint32((len(tb.raw) + 3) &^ 3)
	}
	var body bytes.Buffer
	dir := make([]byte, numTables*20)
	baseOff := 44 + len(dir)
	for i, tb := range tables {
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
		off := uint32(baseOff + body.Len())
		body.Write(tb.comp)
		rec := i * 20
		binary.BigEndian.PutUint32(dir[rec:rec+4], tb.tag)
		binary.BigEndian.PutUint32(dir[rec+4:rec+8], off)
		binary.BigEndian.PutUint32(dir[rec+8:rec+12], uint32(len(tb.comp)))
		binary.BigEndian.PutUint32(dir[rec+12:rec+16], uint32(len(tb.raw)))
		binary.BigEndian.PutUint32(dir[rec+16:rec+20], tb.checksum)
	}
	out := make([]byte, 44+len(dir)+body.Len())
	copy(out[:4], "wOFF")
	binary.BigEndian.PutUint32(out[4:8], flavor)
	binary.BigEndian.PutUint32(out[8:12], uint32(len(out)))
	binary.BigEndian.PutUint16(out[12:14], uint16(numTables))
	binary.BigEndian.PutUint32(out[16:20], totalSfntSize)
	copy(out[44:], dir)
	copy(out[44+len(dir):], body.Bytes())
	return out
}

func TestDescribeReadsFamilyWeightAndSlant(t *testing.T) {
	for _, c := range []struct {
		data   []byte
		family string
		weight int
		italic bool
	}{
		{gosmallcaps.TTF, "Go Smallcaps", 400, false},
		{gobolditalic.TTF, "Go", 600, true}, // the Go fonts declare bold as 600
		{wrapAsWOFF1(t, gosmallcaps.TTF), "Go Smallcaps", 400, false},
		{wrapAsWOFF1(t, gobolditalic.TTF), "Go", 600, true},
	} {
		faces, err := Describe(c.data)
		if err != nil || len(faces) != 1 {
			t.Fatalf("faces %v, %v", faces, err)
		}
		if f := faces[0]; f.Family != c.family || f.Weight != c.weight || f.Italic != c.italic {
			t.Errorf("face = %+v, want %s %d %v", f, c.family, c.weight, c.italic)
		}
	}
	for _, bad := range [][]byte{
		[]byte("not a font, not at all"),
		gosmallcaps.TTF[:128],
		wrapAsWOFF1(t, gosmallcaps.TTF)[:64],
	} {
		if _, err := Describe(bad); err == nil {
			t.Errorf("invalid font len=%d described without error", len(bad))
		}
	}
}

func injectTable(t *testing.T, sfntData []byte, newTag string, payload []byte) []byte {
	t.Helper()
	flavor := binary.BigEndian.Uint32(sfntData[0:4])
	numTables := int(binary.BigEndian.Uint16(sfntData[4:6]))
	type tbl struct {
		tag uint32
		raw []byte
	}
	tables := make([]tbl, 0, numTables+1)
	for i := range numTables {
		rec := 12 + 16*i
		tag := binary.BigEndian.Uint32(sfntData[rec : rec+4])
		off := binary.BigEndian.Uint32(sfntData[rec+8 : rec+12])
		length := binary.BigEndian.Uint32(sfntData[rec+12 : rec+16])
		tables = append(tables, tbl{tag: tag, raw: sfntData[off : off+length]})
	}
	tables = append(tables, tbl{
		tag: binary.BigEndian.Uint32([]byte(newTag)),
		raw: payload,
	})
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })

	var body bytes.Buffer
	headerLen := 12 + 16*len(tables)
	out := make([]byte, headerLen)
	binary.BigEndian.PutUint32(out[0:4], flavor)
	binary.BigEndian.PutUint16(out[4:6], uint16(len(tables)))
	for i, tb := range tables {
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
		off := uint32(headerLen + body.Len())
		body.Write(tb.raw)
		rec := 12 + 16*i
		binary.BigEndian.PutUint32(out[rec:rec+4], tb.tag)
		binary.BigEndian.PutUint32(out[rec+8:rec+12], off)
		binary.BigEndian.PutUint32(out[rec+12:rec+16], uint32(len(tb.raw)))
	}
	return append(out, body.Bytes()...)
}

func buildFvarTable(minWeight, defWeight, maxWeight float64) []byte {
	// fvar header (16 bytes) + 1 axis record (20 bytes) = 36 bytes.
	buf := make([]byte, 36)
	binary.BigEndian.PutUint16(buf[0:2], 1)  // majorVersion
	binary.BigEndian.PutUint16(buf[4:6], 16) // axesArrayOffset
	binary.BigEndian.PutUint16(buf[8:10], 1) // axisCount
	binary.BigEndian.PutUint16(buf[10:12], 20)
	copy(buf[16:20], "wght")
	binary.BigEndian.PutUint32(buf[20:24], uint32(int32(minWeight*65536)))
	binary.BigEndian.PutUint32(buf[24:28], uint32(int32(defWeight*65536)))
	binary.BigEndian.PutUint32(buf[28:32], uint32(int32(maxWeight*65536)))
	return buf
}

func TestDescribeReadsFvarWeightRange(t *testing.T) {
	// Static font: MinWeight == MaxWeight == Weight.
	staticFaces, err := Describe(gobolditalic.TTF)
	if err != nil || len(staticFaces) != 1 {
		t.Fatalf("static Describe: %v, %v", staticFaces, err)
	}
	if staticFaces[0].MinWeight != 600 || staticFaces[0].MaxWeight != 600 {
		t.Fatalf("static weights = [%d, %d], want [600, 600]", staticFaces[0].MinWeight, staticFaces[0].MaxWeight)
	}

	// Variable font with wght 200..800.
	vf := injectTable(t, gosmallcaps.TTF, "fvar", buildFvarTable(200, 400, 800))
	faces, err := Describe(vf)
	if err != nil || len(faces) != 1 {
		t.Fatalf("variable Describe: %v, %v", faces, err)
	}
	if faces[0].MinWeight != 200 || faces[0].MaxWeight != 800 {
		t.Fatalf("variable weights = [%d, %d], want [200, 800]", faces[0].MinWeight, faces[0].MaxWeight)
	}

	// Clamps out-of-range fvar bounds to [1, 1000].
	clamped := injectTable(t, gosmallcaps.TTF, "fvar", buildFvarTable(-50, 400, 1500))
	faces, err = Describe(clamped)
	if err != nil || len(faces) != 1 {
		t.Fatalf("clamped Describe: %v, %v", faces, err)
	}
	if faces[0].MinWeight != 1 || faces[0].MaxWeight != 1000 {
		t.Fatalf("clamped weights = [%d, %d], want [1, 1000]", faces[0].MinWeight, faces[0].MaxWeight)
	}
}

func BenchmarkDescribeTTF(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Describe(gosmallcaps.TTF); err != nil {
			b.Fatal(err)
		}
		if _, err := Describe(gobolditalic.TTF); err != nil {
			b.Fatal(err)
		}
	}
}
