package driver

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"testing"
)

func TestCompressedFormatMetadata(t *testing.T) {
	all := []struct {
		f     CompressedFormat
		gpu   GPUTextureFormat
		srgb  bool
		bpb   uint32
		size8 uint64
	}{
		{CompressedBC1RGBAUnorm, GPUFormatBC1RGBAUnorm, false, 8, 16},
		{CompressedBC1RGBAUnormSRGB, GPUFormatBC1RGBAUnormSRGB, true, 8, 16},
		{CompressedBC3RGBAUnorm, GPUFormatBC3RGBAUnorm, false, 16, 32},
		{CompressedBC3RGBAUnormSRGB, GPUFormatBC3RGBAUnormSRGB, true, 16, 32},
		{CompressedBC6HRGBUfloat, GPUFormatBC6HRGBUfloat, false, 16, 32},
		{CompressedBC6HRGBFloat, GPUFormatBC6HRGBFloat, false, 16, 32},
		{CompressedBC4RUnorm, GPUFormatBC4RUnorm, false, 8, 16},
		{CompressedBC5RGUnorm, GPUFormatBC5RGUnorm, false, 16, 32},
		{CompressedEACR11Unorm, GPUFormatEACR11Unorm, false, 8, 16},
		{CompressedEACRG11Unorm, GPUFormatEACRG11Unorm, false, 16, 32},
		{CompressedBC7RGBAUnorm, GPUFormatBC7RGBAUnorm, false, 16, 32},
		{CompressedBC7RGBAUnormSRGB, GPUFormatBC7RGBAUnormSRGB, true, 16, 32},
		{CompressedETC2RGB8Unorm, GPUFormatETC2RGB8Unorm, false, 8, 16},
		{CompressedETC2RGB8UnormSRGB, GPUFormatETC2RGB8UnormSRGB, true, 8, 16},
		{CompressedETC2RGBA8Unorm, GPUFormatETC2RGBA8Unorm, false, 16, 32},
		{CompressedETC2RGBA8UnormSRGB, GPUFormatETC2RGBA8UnormSRGB, true, 16, 32},
		{CompressedASTC4x4Unorm, GPUFormatASTC4x4Unorm, false, 16, 32},
		{CompressedASTC4x4UnormSRGB, GPUFormatASTC4x4UnormSRGB, true, 16, 32},
	}
	if CompressedFormat(0).Valid() || CompressedFormat(GPUFormatRGBA8Unorm).Valid() {
		t.Fatal("uncompressed format reported Valid() == true")
	}
	for _, tc := range all {
		if !tc.f.Valid() {
			t.Errorf("%v.Valid() = false", tc.f)
		}
		if got := CompressedGPUFormat(tc.f); got != tc.gpu {
			t.Errorf("CompressedGPUFormat(%v) = %v, want %v", tc.f, got, tc.gpu)
		}
		if got := tc.f.IsSRGB(); got != tc.srgb {
			t.Errorf("%v.IsSRGB() = %v, want %v", tc.f, got, tc.srgb)
		}
		bw, bh := tc.f.BlockSize()
		if bw != 4 || bh != 4 {
			t.Errorf("%v.BlockSize() = (%d,%d), want (4,4)", tc.f, bw, bh)
		}
		if got := tc.f.BytesPerBlock(); got != tc.bpb {
			t.Errorf("%v.BytesPerBlock() = %d, want %d", tc.f, got, tc.bpb)
		}
		if got := tc.f.ByteSize(8, 4); got != tc.size8 {
			t.Errorf("%v.ByteSize(8,4) = %d, want %d", tc.f, got, tc.size8)
		}
		if tc.f.String() == "Unknown" {
			t.Errorf("%v.String() = Unknown", tc.f)
		}
	}
}

func TestCompressedImageDecodeAndKey(t *testing.T) {
	// Half-transparent red ASTC 4x4 block: straight (200, 40, 20, 128)
	// premultiplies to ~(100, 20, 10, 128) when Premultiplied == false, and stays
	// (200, 40, 20, 128) when Premultiplied == true.
	astcBlk := makeASTC4x4VoidExtentBlock(200, 40, 20, 128)
	straight := &CompressedImage{
		Format:        CompressedASTC4x4UnormSRGB,
		Width:         4,
		Height:        4,
		Data:          astcBlk,
		Premultiplied: false,
	}
	premul := &CompressedImage{
		Format:        CompressedASTC4x4UnormSRGB,
		Width:         4,
		Height:        4,
		Data:          astcBlk,
		Premultiplied: true,
	}
	if straight.Key() == "" || straight.Key() == premul.Key() {
		t.Fatalf("distinct premul flags must produce distinct non-empty keys: %q vs %q", straight.Key(), premul.Key())
	}
	if !straight.Same(straight) || straight.Same(premul) {
		t.Fatalf("CompressedImage.Same mismatch")
	}

	gotS, err := DecodeCompressedImageToRGBA(straight)
	if err != nil {
		t.Fatalf("DecodeCompressedImageToRGBA straight: %v", err)
	}
	pxS := gotS.RGBAAt(1, 1)
	if pxS.R < 98 || pxS.R > 103 || pxS.G < 18 || pxS.G > 22 || pxS.B < 8 || pxS.B > 12 || pxS.A != 128 {
		t.Errorf("straight ASTC premultiplied pixel = %+v, want ~{100 20 10 128}", pxS)
	}

	gotP, err := DecodeCompressedImageToRGBA(premul)
	if err != nil {
		t.Fatalf("DecodeCompressedImageToRGBA premul: %v", err)
	}
	pxP := gotP.RGBAAt(1, 1)
	if pxP.R != 200 || pxP.G != 40 || pxP.B != 20 || pxP.A != 128 {
		t.Errorf("premultiplied ASTC pixel = %+v, want {200 40 20 128}", pxP)
	}

	// sRGB ETC2 RGBA8 decodes into sRGB-encoded canvas RGBA bytes (not linearized).
	etcRGBA := make([]byte, 16)
	etcRGBA[0] = 255
	copy(etcRGBA[8:16], makeETC2IndividualBlock(0x80, 0x80, 0x80, 0x80, 0x80, 0x80, false))
	etcImg := &CompressedImage{
		Format: CompressedETC2RGBA8UnormSRGB,
		Width:  4,
		Height: 4,
		Data:   etcRGBA,
	}
	gotETC, err := DecodeCompressedImageToRGBA(etcImg)
	if err != nil {
		t.Fatalf("DecodeCompressedImageToRGBA ETC2 sRGB: %v", err)
	}
	pxE := gotETC.RGBAAt(0, 0)
	if pxE.R < 130 || pxE.R > 142 || pxE.A != 255 {
		t.Errorf("ETC2 sRGB canvas pixel = %+v, want ~{138 138 138 255}", pxE)
	}

	// PackCompressedBlocks strips row padding and rejects short buffers.
	padded := make([]byte, 32)
	copy(padded[0:8], makeBC1SolidBlock(255, 0, 0))
	copy(padded[16:24], makeBC1SolidBlock(0, 255, 0))
	packed, err := PackCompressedBlocks(GPUFormatBC1RGBAUnorm, 4, 8, GPUDataLayout{BytesPerRow: 16}, padded)
	if err != nil || len(packed) != 16 || !bytes.Equal(packed[0:8], padded[0:8]) || !bytes.Equal(packed[8:16], padded[16:24]) {
		t.Fatalf("PackCompressedBlocks padded = %d bytes, err=%v", len(packed), err)
	}
	if _, err := PackCompressedBlocks(GPUFormatBC1RGBAUnorm, 8, 8, GPUDataLayout{}, make([]byte, 8)); err == nil {
		t.Fatal("expected error for truncated compressed buffer")
	}
}

func TestKTX2RoundTripMipmapsAndZlib(t *testing.T) {
	// 8x4 mip 0 (2 ASTC blocks) + 4x2 mip 1 (1 ASTC block), premultiplied.
	mip0 := append(makeASTC4x4VoidExtentBlock(255, 0, 0, 255), makeASTC4x4VoidExtentBlock(0, 255, 0, 255)...)
	mip1 := makeASTC4x4VoidExtentBlock(0, 0, 255, 255)
	src := &CompressedImage{
		Format:        CompressedASTC4x4UnormSRGB,
		Width:         8,
		Height:        4,
		Premultiplied: true,
		Levels: []CompressedLevel{
			{Width: 8, Height: 4, Data: mip0},
			{Width: 4, Height: 2, Data: mip1},
		},
	}
	ktx, err := EncodeKTX2(src)
	if err != nil {
		t.Fatalf("EncodeKTX2: %v", err)
	}
	if !IsKTX2(ktx) {
		t.Fatal("IsKTX2 returned false for encoded KTX2")
	}
	if sz, err := KTX2Size(ktx); err != nil || sz.Width != 8 || sz.Height != 4 {
		t.Fatalf("KTX2Size = %v, %v; want 8x4", sz, err)
	}
	parsed, err := ParseKTX2(ktx)
	if err != nil {
		t.Fatalf("ParseKTX2: %v", err)
	}
	if parsed.Format != src.Format || parsed.Width != 8 || parsed.Height != 4 || !parsed.Premultiplied || parsed.LevelCount() != 2 {
		t.Fatalf("parsed header mismatch: %+v", parsed)
	}
	lv0, ok0 := parsed.Level(0)
	lv1, ok1 := parsed.Level(1)
	if !ok0 || !ok1 || !bytes.Equal(lv0.Data, mip0) || !bytes.Equal(lv1.Data, mip1) {
		t.Fatalf("parsed mip data mismatch")
	}

	// Test every supported format through EncodeKTX2 -> ParseKTX2.
	for _, fm := range []CompressedFormat{
		CompressedBC1RGBAUnorm, CompressedBC1RGBAUnormSRGB,
		CompressedBC3RGBAUnorm, CompressedBC3RGBAUnormSRGB,
		CompressedBC6HRGBUfloat, CompressedBC6HRGBFloat,
		CompressedBC4RUnorm, CompressedBC5RGUnorm,
		CompressedEACR11Unorm, CompressedEACRG11Unorm,
		CompressedBC7RGBAUnorm, CompressedBC7RGBAUnormSRGB,
		CompressedETC2RGB8Unorm, CompressedETC2RGB8UnormSRGB,
		CompressedETC2RGBA8Unorm, CompressedETC2RGBA8UnormSRGB,
		CompressedASTC4x4Unorm, CompressedASTC4x4UnormSRGB,
	} {
		data := make([]byte, fm.ByteSize(4, 4))
		b, err := EncodeKTX2(&CompressedImage{Format: fm, Width: 4, Height: 4, Data: data})
		if err != nil {
			t.Fatalf("EncodeKTX2(%s): %v", fm, err)
		}
		got, err := ParseKTX2(b)
		if err != nil || got.Format != fm || got.Width != 4 || got.Height != 4 {
			t.Fatalf("ParseKTX2(%s) = %+v, %v", fm, got, err)
		}
	}

	// Test ZLIB supercompression (scheme 3) in KTX2.
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	zw.Write(mip0)
	zw.Close()
	zPayload := zbuf.Bytes()

	zKTX := make([]byte, ktx2HeaderSize+ktx2LevelEntry+len(zPayload))
	copy(zKTX[0:12], ktx2Identifier[:])
	binary.LittleEndian.PutUint32(zKTX[12:16], vkFormatASTC4x4SRGB)
	binary.LittleEndian.PutUint32(zKTX[16:20], 1)
	binary.LittleEndian.PutUint32(zKTX[20:24], 8)
	binary.LittleEndian.PutUint32(zKTX[24:28], 4)
	binary.LittleEndian.PutUint32(zKTX[40:44], 1) // 1 level
	binary.LittleEndian.PutUint32(zKTX[44:48], 3) // ZLIB supercompression
	dataOff := uint64(ktx2HeaderSize + ktx2LevelEntry)
	binary.LittleEndian.PutUint64(zKTX[ktx2HeaderSize:ktx2HeaderSize+8], dataOff)
	binary.LittleEndian.PutUint64(zKTX[ktx2HeaderSize+8:ktx2HeaderSize+16], uint64(len(zPayload)))
	binary.LittleEndian.PutUint64(zKTX[ktx2HeaderSize+16:ktx2HeaderSize+24], uint64(len(mip0)))
	copy(zKTX[dataOff:], zPayload)

	zParsed, err := ParseKTX2(zKTX)
	if err != nil {
		t.Fatalf("ParseKTX2(ZLIB): %v", err)
	}
	zLv0, ok := zParsed.Level(0)
	if !ok || !bytes.Equal(zLv0.Data, mip0) {
		t.Fatalf("ZLIB KTX2 level 0 mismatch")
	}

	// Error cases: non-KTX2, truncated, unsupported supercompression (Zstd=2), unknown vkFormat.
	if _, err := ParseKTX2([]byte("not-ktx2")); err == nil {
		t.Error("expected error for non-KTX2")
	}
	badSuper := append([]byte(nil), ktx...)
	binary.LittleEndian.PutUint32(badSuper[44:48], 2) // Zstd
	if _, err := ParseKTX2(badSuper); err == nil {
		t.Error("expected error for unsupported supercompression")
	}
	badFmt := append([]byte(nil), ktx...)
	binary.LittleEndian.PutUint32(badFmt[12:16], 0) // VK_FORMAT_UNDEFINED
	if _, err := ParseKTX2(badFmt); err == nil {
		t.Error("expected error for VK_FORMAT_UNDEFINED")
	}
}

// A KTX2 file of each VkFormat below, laid out as toktx writes it with its mip levels smallest first, parses to its format with each level's size and blocks (#5911, #5534).
func TestParseKTX2VkFormats(t *testing.T) {
	for _, tc := range []struct {
		vk   uint32
		want CompressedFormat
	}{
		{143, CompressedBC6HRGBUfloat},
		{144, CompressedBC6HRGBFloat},
		{139, CompressedBC4RUnorm},
		{141, CompressedBC5RGUnorm},
		{153, CompressedEACR11Unorm},
		{155, CompressedEACRG11Unorm},
	} {
		t.Run(tc.want.String(), func(t *testing.T) {
			// 6x6 with two levels: 2x2 blocks at level 0 and one block for the 3x3 level 1.
			level0 := make([]byte, 4*tc.want.BytesPerBlock())
			for i := range level0 {
				level0[i] = byte(i + 1)
			}
			level1 := bytes.Repeat([]byte{0xC6}, int(tc.want.BytesPerBlock()))
			const levels = 2
			level1Off := (ktx2HeaderSize + levels*ktx2LevelEntry + 15) &^ 15
			level0Off := level1Off + len(level1)
			data := make([]byte, level0Off+len(level0))
			copy(data, ktx2Identifier[:])
			binary.LittleEndian.PutUint32(data[12:], tc.vk)
			binary.LittleEndian.PutUint32(data[16:], 1) // typeSize
			binary.LittleEndian.PutUint32(data[20:], 6)
			binary.LittleEndian.PutUint32(data[24:], 6)
			binary.LittleEndian.PutUint32(data[36:], 1) // faceCount
			binary.LittleEndian.PutUint32(data[40:], levels)
			for i, lv := range []struct {
				off  int
				data []byte
			}{{level0Off, level0}, {level1Off, level1}} {
				ent := ktx2HeaderSize + i*ktx2LevelEntry
				binary.LittleEndian.PutUint64(data[ent:], uint64(lv.off))
				binary.LittleEndian.PutUint64(data[ent+8:], uint64(len(lv.data)))
				binary.LittleEndian.PutUint64(data[ent+16:], uint64(len(lv.data)))
				copy(data[lv.off:], lv.data)
			}

			got, err := ParseKTX2(data)
			if err != nil {
				t.Fatalf("ParseKTX2: %v", err)
			}
			if got.Format != tc.want || got.Width != 6 || got.Height != 6 || got.LevelCount() != levels {
				t.Fatalf("ParseKTX2 = %s %dx%d with %d levels, want %s 6x6 with %d", got.Format, got.Width, got.Height, got.LevelCount(), tc.want, levels)
			}
			for i, want := range []struct {
				w, h uint32
				data []byte
			}{{6, 6, level0}, {3, 3, level1}} {
				lv, ok := got.Level(i)
				if !ok || lv.Width != want.w || lv.Height != want.h || !bytes.Equal(lv.Data, want.data) {
					t.Fatalf("level %d = %dx%d ok %v, want %dx%d and its blocks", i, lv.Width, lv.Height, ok, want.w, want.h)
				}
			}

			out, err := EncodeKTX2(got)
			if err != nil {
				t.Fatalf("EncodeKTX2: %v", err)
			}
			if vk := binary.LittleEndian.Uint32(out[12:]); vk != tc.vk {
				t.Fatalf("EncodeKTX2 wrote VkFormat %d, want %d", vk, tc.vk)
			}
		})
	}
}
