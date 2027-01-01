package main

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const machoLoadWeakDylib = 0x80000018

// syntheticPEWithImports builds a minimal valid PE32+ executable whose Import
// Directory Table lists dlls. When zeroOFT is true, OriginalFirstThunk is left
// 0 to exercise linkers that omit the Import Lookup Table pointer.
func syntheticPEWithImports(machine uint16, dlls []string, zeroOFT bool) []byte {
	const (
		peOffset   = 0x80
		optHdrSize = 240
		secRVA     = 0x2000
		secFileOff = 0x200
		fileAlign  = 0x200
	)
	var idata bytes.Buffer
	var importDirSize uint32
	if len(dlls) > 0 {
		importDirSize = uint32((len(dlls) + 1) * 20)
		var strs bytes.Buffer
		nameRVAs := make([]uint32, len(dlls))
		for i, name := range dlls {
			nameRVAs[i] = secRVA + importDirSize + uint32(strs.Len())
			strs.WriteString(name)
			strs.WriteByte(0)
		}
		for i := range dlls {
			var entry [20]byte
			if !zeroOFT {
				binary.LittleEndian.PutUint32(entry[0:4], secRVA+importDirSize)
			}
			binary.LittleEndian.PutUint32(entry[12:16], nameRVAs[i])
			binary.LittleEndian.PutUint32(entry[16:20], secRVA+importDirSize)
			idata.Write(entry[:])
		}
		// All-zero terminating IMAGE_IMPORT_DESCRIPTOR.
		idata.Write(make([]byte, 20))
		idata.Write(strs.Bytes())
	} else {
		idata.Write(make([]byte, 16))
	}

	rawSize := (idata.Len() + fileAlign - 1) &^ (fileAlign - 1)
	buf := make([]byte, secFileOff+rawSize)

	// DOS header.
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[0x3c:], peOffset)

	// PE signature + COFF FileHeader.
	copy(buf[peOffset:], "PE\x00\x00")
	coff := buf[peOffset+4:]
	binary.LittleEndian.PutUint16(coff[0:2], machine)
	binary.LittleEndian.PutUint16(coff[2:4], 1) // NumberOfSections
	binary.LittleEndian.PutUint16(coff[16:18], optHdrSize)
	binary.LittleEndian.PutUint16(coff[18:20], pe.IMAGE_FILE_EXECUTABLE_IMAGE|pe.IMAGE_FILE_LARGE_ADDRESS_AWARE)

	// OptionalHeader64.
	opt := buf[peOffset+4+20:]
	binary.LittleEndian.PutUint16(opt[0:2], 0x20b) // PE32+
	binary.LittleEndian.PutUint32(opt[32:36], 0x1000)
	binary.LittleEndian.PutUint32(opt[36:40], fileAlign)
	binary.LittleEndian.PutUint32(opt[108:112], 16) // NumberOfRvaAndSizes
	if len(dlls) > 0 {
		// DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT] (index 1: offset 112 + 8).
		binary.LittleEndian.PutUint32(opt[120:124], secRVA)
		binary.LittleEndian.PutUint32(opt[124:128], importDirSize)
	}

	// Section header (.idata).
	sec := buf[peOffset+4+20+optHdrSize:]
	copy(sec[0:8], ".idata")
	binary.LittleEndian.PutUint32(sec[8:12], uint32(idata.Len()))
	binary.LittleEndian.PutUint32(sec[12:16], secRVA)
	binary.LittleEndian.PutUint32(sec[16:20], uint32(rawSize))
	binary.LittleEndian.PutUint32(sec[20:24], secFileOff)
	binary.LittleEndian.PutUint32(sec[36:40], 0xc0000040)

	copy(buf[secFileOff:], idata.Bytes())
	return buf
}

// syntheticPE32WithImports builds a minimal valid 32-bit PE32 executable.
func syntheticPE32WithImports(dlls []string) []byte {
	const (
		peOffset   = 0x80
		optHdrSize = 224
		secRVA     = 0x2000
		secFileOff = 0x200
		fileAlign  = 0x200
	)
	var idata bytes.Buffer
	importDirSize := uint32((len(dlls) + 1) * 20)
	var strs bytes.Buffer
	nameRVAs := make([]uint32, len(dlls))
	for i, name := range dlls {
		nameRVAs[i] = secRVA + importDirSize + uint32(strs.Len())
		strs.WriteString(name)
		strs.WriteByte(0)
	}
	for i := range dlls {
		var entry [20]byte
		binary.LittleEndian.PutUint32(entry[0:4], secRVA+importDirSize)
		binary.LittleEndian.PutUint32(entry[12:16], nameRVAs[i])
		binary.LittleEndian.PutUint32(entry[16:20], secRVA+importDirSize)
		idata.Write(entry[:])
	}
	idata.Write(make([]byte, 20))
	idata.Write(strs.Bytes())

	rawSize := (idata.Len() + fileAlign - 1) &^ (fileAlign - 1)
	buf := make([]byte, secFileOff+rawSize)
	buf[0], buf[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(buf[0x3c:], peOffset)
	copy(buf[peOffset:], "PE\x00\x00")
	coff := buf[peOffset+4:]
	binary.LittleEndian.PutUint16(coff[0:2], pe.IMAGE_FILE_MACHINE_I386)
	binary.LittleEndian.PutUint16(coff[2:4], 1)
	binary.LittleEndian.PutUint16(coff[16:18], optHdrSize)
	binary.LittleEndian.PutUint16(coff[18:20], pe.IMAGE_FILE_EXECUTABLE_IMAGE)

	opt := buf[peOffset+4+20:]
	binary.LittleEndian.PutUint16(opt[0:2], 0x10b) // PE32
	binary.LittleEndian.PutUint32(opt[32:36], 0x1000)
	binary.LittleEndian.PutUint32(opt[36:40], fileAlign)
	binary.LittleEndian.PutUint32(opt[92:96], 16) // NumberOfRvaAndSizes
	if len(dlls) > 0 {
		// DataDirectory[IMAGE_DIRECTORY_ENTRY_IMPORT] (index 1: offset 96 + 8).
		binary.LittleEndian.PutUint32(opt[104:108], secRVA)
		binary.LittleEndian.PutUint32(opt[108:112], importDirSize)
	}

	sec := buf[peOffset+4+20+optHdrSize:]
	copy(sec[0:8], ".idata")
	binary.LittleEndian.PutUint32(sec[8:12], uint32(idata.Len()))
	binary.LittleEndian.PutUint32(sec[12:16], secRVA)
	binary.LittleEndian.PutUint32(sec[16:20], uint32(rawSize))
	binary.LittleEndian.PutUint32(sec[20:24], secFileOff)
	copy(buf[secFileOff:], idata.Bytes())
	return buf
}

// syntheticELF64WithNeeded builds a minimal valid 64-bit little-endian ELF
// executable with optional PT_INTERP and SHT_DYNAMIC DT_NEEDED entries.
func syntheticELF64WithNeeded(machine elf.Machine, interp string, needed ...string) []byte {
	const (
		ehdrSize = 64
		phdrSize = 56
		shdrSize = 64
	)
	var buf bytes.Buffer
	buf.Write(make([]byte, ehdrSize))

	var phoff uint64
	var phnum uint16
	var interpOff, interpSize uint64
	if interp != "" {
		phoff = uint64(buf.Len())
		phnum = 1
		buf.Write(make([]byte, phdrSize))
		interpOff = uint64(buf.Len())
		buf.WriteString(interp)
		buf.WriteByte(0)
		interpSize = uint64(len(interp) + 1)
	}

	// Build .shstrtab, .dynstr and .dynamic contents.
	var shstrtab bytes.Buffer
	shstrtab.WriteByte(0)
	shstrName := uint32(shstrtab.Len())
	shstrtab.WriteString(".shstrtab\x00")
	dynstrName := uint32(shstrtab.Len())
	shstrtab.WriteString(".dynstr\x00")
	dynamicName := uint32(shstrtab.Len())
	shstrtab.WriteString(".dynamic\x00")

	pad8 := func() {
		for buf.Len()%8 != 0 {
			buf.WriteByte(0)
		}
	}

	pad8()
	shstrOff := uint64(buf.Len())
	buf.Write(shstrtab.Bytes())

	var dynstrOff, dynstrSize, dynamicOff, dynamicSize uint64
	hasDyn := len(needed) > 0
	if hasDyn {
		var dynstr bytes.Buffer
		dynstr.WriteByte(0)
		var dynamic bytes.Buffer
		for _, lib := range needed {
			off := uint64(dynstr.Len())
			dynstr.WriteString(lib)
			dynstr.WriteByte(0)
			binary.Write(&dynamic, binary.LittleEndian, uint64(elf.DT_NEEDED))
			binary.Write(&dynamic, binary.LittleEndian, off)
		}
		binary.Write(&dynamic, binary.LittleEndian, uint64(elf.DT_NULL))
		binary.Write(&dynamic, binary.LittleEndian, uint64(0))

		pad8()
		dynstrOff = uint64(buf.Len())
		dynstrSize = uint64(dynstr.Len())
		buf.Write(dynstr.Bytes())

		pad8()
		dynamicOff = uint64(buf.Len())
		dynamicSize = uint64(dynamic.Len())
		buf.Write(dynamic.Bytes())
	}

	pad8()
	shoff := uint64(buf.Len())
	writeShdr := func(name uint32, typ elf.SectionType, off, size uint64, link uint32, entsize uint64) {
		var sh [shdrSize]byte
		binary.LittleEndian.PutUint32(sh[0:4], name)
		binary.LittleEndian.PutUint32(sh[4:8], uint32(typ))
		binary.LittleEndian.PutUint64(sh[24:32], off)
		binary.LittleEndian.PutUint64(sh[32:40], size)
		binary.LittleEndian.PutUint32(sh[40:44], link)
		binary.LittleEndian.PutUint64(sh[48:56], 8)
		binary.LittleEndian.PutUint64(sh[56:64], entsize)
		buf.Write(sh[:])
	}
	shnum := uint16(2)
	writeShdr(0, elf.SHT_NULL, 0, 0, 0, 0)
	writeShdr(shstrName, elf.SHT_STRTAB, shstrOff, uint64(shstrtab.Len()), 0, 0)
	if hasDyn {
		shnum = 4
		writeShdr(dynstrName, elf.SHT_STRTAB, dynstrOff, dynstrSize, 0, 0)
		writeShdr(dynamicName, elf.SHT_DYNAMIC, dynamicOff, dynamicSize, 2, 16)
	}

	raw := buf.Bytes()
	copy(raw[0:4], "\x7fELF")
	raw[4] = byte(elf.ELFCLASS64)
	raw[5] = byte(elf.ELFDATA2LSB)
	raw[6] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(raw[16:18], uint16(elf.ET_DYN))
	binary.LittleEndian.PutUint16(raw[18:20], uint16(machine))
	binary.LittleEndian.PutUint32(raw[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(raw[32:40], phoff)
	binary.LittleEndian.PutUint64(raw[40:48], shoff)
	binary.LittleEndian.PutUint16(raw[52:54], ehdrSize)
	binary.LittleEndian.PutUint16(raw[54:56], phdrSize)
	binary.LittleEndian.PutUint16(raw[56:58], phnum)
	binary.LittleEndian.PutUint16(raw[58:60], shdrSize)
	binary.LittleEndian.PutUint16(raw[60:62], shnum)
	binary.LittleEndian.PutUint16(raw[62:64], 1)

	if phnum == 1 {
		ph := raw[phoff : phoff+phdrSize]
		binary.LittleEndian.PutUint32(ph[0:4], uint32(elf.PT_INTERP))
		binary.LittleEndian.PutUint32(ph[4:8], uint32(elf.PF_R))
		binary.LittleEndian.PutUint64(ph[8:16], interpOff)
		binary.LittleEndian.PutUint64(ph[32:40], interpSize)
		binary.LittleEndian.PutUint64(ph[40:48], interpSize)
		binary.LittleEndian.PutUint64(ph[48:56], 1)
	}
	return raw
}

type machoTestLoad struct {
	cmd  uint32
	name string
}

// syntheticMachOExec builds a minimal valid 64-bit Mach-O executable carrying
// the given rpath and dylib load commands.
func syntheticMachOExec(cpu macho.Cpu, rpaths []string, loads ...machoTestLoad) []byte {
	order := binary.LittleEndian
	var cmds bytes.Buffer
	var ncmds uint32
	for _, l := range loads {
		cmd := l.cmd
		if cmd == 0 {
			cmd = machoLoadDylib
		}
		size := (24 + len(l.name) + 1 + 7) &^ 7
		b := make([]byte, size)
		order.PutUint32(b, cmd)
		order.PutUint32(b[4:], uint32(size))
		order.PutUint32(b[8:], 24)
		copy(b[24:], l.name)
		cmds.Write(b)
		ncmds++
	}
	for _, rp := range rpaths {
		size := (12 + len(rp) + 1 + 7) &^ 7
		b := make([]byte, size)
		order.PutUint32(b, machoRpath)
		order.PutUint32(b[4:], uint32(size))
		order.PutUint32(b[8:], 12)
		copy(b[12:], rp)
		cmds.Write(b)
		ncmds++
	}
	header := make([]byte, 32)
	order.PutUint32(header, macho.Magic64)
	order.PutUint32(header[4:], uint32(cpu))
	order.PutUint32(header[12:], uint32(macho.TypeExec))
	order.PutUint32(header[16:], ncmds)
	order.PutUint32(header[20:], uint32(cmds.Len()))
	return append(header, cmds.Bytes()...)
}

func TestPEImportedLibrariesParsing(t *testing.T) {
	t.Run("PE64 with MinGW and system DLLs", func(t *testing.T) {
		raw := syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_AMD64, []string{
			"KERNEL32.dll", "msvcrt.dll", "libstdc++-6.dll", "libgcc_s_seh-1.dll", "libwinpthread-1.dll", "kernel32.dll",
		}, false)
		f, err := pe.NewFile(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		got, err := peImportedLibraries(f)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"KERNEL32.dll", "msvcrt.dll", "libstdc++-6.dll", "libgcc_s_seh-1.dll", "libwinpthread-1.dll"}
		if !slices.Equal(got, want) {
			t.Fatalf("peImportedLibraries = %v, want %v", got, want)
		}
	})

	t.Run("PE64 with zero OriginalFirstThunk", func(t *testing.T) {
		raw := syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_ARM64, []string{"KERNEL32.dll", "libstdc++-6.dll"}, true)
		f, err := pe.NewFile(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		got, err := peImportedLibraries(f)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{"KERNEL32.dll", "libstdc++-6.dll"}) {
			t.Fatalf("peImportedLibraries (zero OFT) = %v", got)
		}
	})

	t.Run("PE64 with no imports", func(t *testing.T) {
		raw := syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_AMD64, nil, false)
		f, err := pe.NewFile(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		got, err := peImportedLibraries(f)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("peImportedLibraries (static) = %v, want empty", got)
		}
	})

	t.Run("PE32 imports", func(t *testing.T) {
		raw := syntheticPE32WithImports([]string{"KERNEL32.dll", "libgcc_s_dw2-1.dll"})
		f, err := pe.NewFile(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		got, err := peImportedLibraries(f)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{"KERNEL32.dll", "libgcc_s_dw2-1.dll"}) {
			t.Fatalf("peImportedLibraries (PE32) = %v", got)
		}
	})

	t.Run("real Go Windows PE imports only system DLLs", func(t *testing.T) {
		raw := buildTestPE(t)
		f, err := pe.NewFile(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		libs, err := peImportedLibraries(f)
		if err != nil {
			t.Fatal(err)
		}
		if len(libs) == 0 {
			t.Fatal("expected real Go Windows PE to import at least kernel32.dll")
		}
		check := cgoDepCheck{target: "windows_x64"}
		if err := check.checkWindowsLibs("app.exe", libs); err != nil {
			t.Fatalf("real Go Windows PE failed system DLL check (%v): %v", libs, err)
		}
	})
}

func TestCgoDepsWindows(t *testing.T) {
	writeBin := func(t *testing.T, dlls ...string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "App.exe")
		if err := os.WriteFile(p, syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_AMD64, dlls, false), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("static and system-only DLLs pass", func(t *testing.T) {
		bin := writeBin(t,
			"KERNEL32.dll", "USER32.DLL", "msvcrt.dll", "ucrtbase.dll",
			"api-ms-win-crt-runtime-l1-1-0.dll", "ext-ms-win-gdi-desktop-l1-1-0.dll",
			"WS2_32.dll", "d2d1.dll", "dwrite.dll", "dcomp.dll", "bcrypt.dll",
		)
		check := cgoDepCheck{target: "windows_x64"}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("unexpected error for Windows system DLLs: %v", err)
		}
	})

	t.Run("MinGW runtime DLLs fail naming all and both fixes", func(t *testing.T) {
		bin := writeBin(t, "KERNEL32.dll", "libstdc++-6.dll", "libgcc_s_seh-1.dll", "libwinpthread-1.dll")
		check := cgoDepCheck{target: "windows_x64"}
		err := check.checkBinaryFile(bin)
		if err == nil {
			t.Fatal("expected error for undeclared MinGW DLLs")
		}
		for _, want := range []string{
			"App.exe",
			"libgcc_s_seh-1.dll, libstdc++-6.dll, libwinpthread-1.dll",
			"statically",
			nativeManifestName,
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing %q", err.Error(), want)
			}
		}
	})

	t.Run("MSVC redistributable DLL is flagged", func(t *testing.T) {
		bin := writeBin(t, "KERNEL32.dll", "VCRUNTIME140.dll")
		check := cgoDepCheck{target: "windows_x64"}
		err := check.checkBinaryFile(bin)
		if err == nil || !strings.Contains(err.Error(), "VCRUNTIME140.dll") {
			t.Fatalf("expected VCRUNTIME140.dll failure, got %v", err)
		}
	})

	t.Run("declared in nsgo-natives.yaml passes case-insensitively", func(t *testing.T) {
		bin := writeBin(t, "KERNEL32.dll", "LIBSTDC++-6.DLL")
		check := cgoDepCheck{
			target:   "windows_x64",
			declared: []string{"libstdc++-6.dll"},
		}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("declared DLL rejected: %v", err)
		}
	})

	t.Run("bundled beside executable passes", func(t *testing.T) {
		bin := writeBin(t, "KERNEL32.dll", "libstdc++-6.dll")
		check := cgoDepCheck{
			target:  "windows_x64",
			bundled: []string{"libstdc++-6.dll"},
		}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("bundled DLL rejected: %v", err)
		}
	})
}

func TestCgoDepsLinuxAndAndroid(t *testing.T) {
	writeELF := func(t *testing.T, name string, machine elf.Machine, needed ...string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, syntheticELF64WithNeeded(machine, "", needed...), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("static Linux ELF passes", func(t *testing.T) {
		bin := writeELF(t, "app", elf.EM_X86_64)
		check := cgoDepCheck{target: "linux_x64"}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("static ELF failed: %v", err)
		}
	})

	t.Run("core Linux system libs pass", func(t *testing.T) {
		bin := writeELF(t, "app", elf.EM_X86_64,
			"libc.so.6", "libm.so.6", "libpthread.so.0", "libdl.so.2",
			"librt.so.1", "libresolv.so.2", "libgcc_s.so.1", "libstdc++.so.6",
			"ld-linux-x86-64.so.2",
		)
		check := cgoDepCheck{target: "linux_x64"}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("core Linux libs failed: %v", err)
		}
	})

	t.Run("undeclared Linux .so fails with linux hint", func(t *testing.T) {
		bin := writeELF(t, "app", elf.EM_X86_64, "libc.so.6", "libsqlcipher.so.0")
		check := cgoDepCheck{target: "linux_x64"}
		err := check.checkBinaryFile(bin)
		if err == nil {
			t.Fatal("expected error for undeclared libsqlcipher.so.0")
		}
		for _, want := range []string{"app", "libsqlcipher.so.0", "statically", nativeManifestName, "linux"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing %q", err.Error(), want)
			}
		}
	})

	t.Run("Linux .so declared in nsgo-natives.yaml libraries passes", func(t *testing.T) {
		bin := writeELF(t, "app", elf.EM_AARCH64, "libc.so.6", "libsqlcipher.so.0")
		check := cgoDepCheck{
			target:   "linux_arm64",
			declared: []string{"libsqlcipher.so.0"},
		}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("declared Linux lib rejected: %v", err)
		}
	})

	t.Run("Linux .so covered by linux depends passes and unrelated does not", func(t *testing.T) {
		bin := writeELF(t, "app", elf.EM_X86_64, "libc.so.6", "libsqlite3.so.0", "libva.so.2", "libgtk-4.so.1")
		check := cgoDepCheck{
			target: "linux_x64",
			linuxDepends: linuxDeps{
				Deb:  []string{"libgtk-4-1 (>= 4.14)", "libsqlite3-0", "libva2 | libva2-alt"},
				Arch: []string{"gtk4", "sqlite3", "libva"},
			},
		}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("Linux depends-declared libs rejected: %v", err)
		}

		// Ensure libfoobar1 does not accidentally match libfoo.so.1.
		bin2 := writeELF(t, "app", elf.EM_X86_64, "libc.so.6", "libfoo.so.1")
		check2 := cgoDepCheck{
			target: "linux_x64",
			linuxDepends: linuxDeps{
				Deb:  []string{"libfoobar1"},
				Arch: []string{"foobar"},
			},
		}
		if err := check2.checkBinaryFile(bin2); err == nil || !strings.Contains(err.Error(), "libfoo.so.1") {
			t.Fatalf("expected libfoo.so.1 failure despite libfoobar1, got %v", err)
		}
	})

	t.Run("Android NDK system libs pass and libc++_shared.so is flagged unless bundled", func(t *testing.T) {
		sysData := syntheticELF64WithNeeded(elf.EM_AARCH64, androidLinker, "libc.so", "libm.so", "libdl.so", "liblog.so", "libandroid.so")
		if err := (cgoDepCheck{target: "android_arm64"}).checkELFBytes("libnsgo.so", sysData); err != nil {
			t.Fatalf("Android system libs rejected: %v", err)
		}

		cppData := syntheticELF64WithNeeded(elf.EM_AARCH64, androidLinker, "libc.so", "libc++_shared.so")
		if err := (cgoDepCheck{target: "android_arm64"}).checkELFBytes("libnsgo.so", cppData); err == nil || !strings.Contains(err.Error(), "libc++_shared.so") {
			t.Fatalf("expected libc++_shared.so failure, got %v", err)
		}
		if err := (cgoDepCheck{target: "android_arm64", bundled: []string{"libc++_shared.so"}}).checkELFBytes("libnsgo.so", cppData); err != nil {
			t.Fatalf("bundled libc++_shared.so rejected: %v", err)
		}
	})
}

func TestCgoDepsMachO(t *testing.T) {
	writeMachO := func(t *testing.T, data []byte) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "App")
		if err := os.WriteFile(p, data, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("Apple system libraries and weak loads pass", func(t *testing.T) {
		data := syntheticMachOExec(macho.CpuArm64, []string{"/usr/lib/swift"},
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libSystem.B.dylib"},
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libc++.1.dylib"},
			machoTestLoad{cmd: machoLoadDylib, name: "/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation"},
			machoTestLoad{cmd: machoLoadDylib, name: "@rpath/libswiftCore.dylib"},
			machoTestLoad{cmd: machoLoadWeakDylib, name: "/opt/homebrew/lib/liboptional.dylib"},
		)
		bin := writeMachO(t, data)
		if err := (cgoDepCheck{target: "macos_arm64"}).checkBinaryFile(bin); err != nil {
			t.Fatalf("system Mach-O deps rejected: %v", err)
		}
	})

	t.Run("Homebrew absolute dylib fails", func(t *testing.T) {
		data := syntheticMachOExec(macho.CpuArm64, nil,
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libSystem.B.dylib"},
			machoTestLoad{cmd: machoLoadDylib, name: "/opt/homebrew/opt/openssl@3/lib/libcrypto.3.dylib"},
		)
		bin := writeMachO(t, data)
		err := (cgoDepCheck{target: "macos_arm64"}).checkBinaryFile(bin)
		if err == nil {
			t.Fatal("expected error for Homebrew dylib")
		}
		for _, want := range []string{"App", "/opt/homebrew/opt/openssl@3/lib/libcrypto.3.dylib", "statically", nativeManifestName} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing %q", err.Error(), want)
			}
		}
	})

	t.Run("absolute path fails even when same-named dylib is bundled", func(t *testing.T) {
		data := syntheticMachOExec(macho.CpuArm64, nil,
			machoTestLoad{cmd: machoLoadDylib, name: "/opt/homebrew/lib/libfoo.dylib"},
		)
		bin := writeMachO(t, data)
		err := (cgoDepCheck{target: "macos_arm64", declared: []string{"libfoo.dylib"}}).checkBinaryFile(bin)
		if err == nil || !strings.Contains(err.Error(), "absolute path") || !strings.Contains(err.Error(), "/opt/homebrew/lib/libfoo.dylib") {
			t.Fatalf("expected absolute path error, got %v", err)
		}
	})

	t.Run("rpath and executable_path dylibs and frameworks pass when declared or bundled", func(t *testing.T) {
		data := syntheticMachOExec(macho.CpuArm64, nil,
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libSystem.B.dylib"},
			machoTestLoad{cmd: machoLoadDylib, name: "@rpath/libfoo.dylib"},
			machoTestLoad{cmd: machoReexportDylib, name: "@executable_path/../Frameworks/libbar.dylib"},
			machoTestLoad{cmd: machoLazyLoadDylib, name: "@rpath/Example.framework/Versions/A/Example"},
		)
		bin := writeMachO(t, data)
		if err := (cgoDepCheck{target: "macos_arm64"}).checkBinaryFile(bin); err == nil {
			t.Fatal("expected error when rpath dylibs/frameworks are undeclared")
		}
		check := cgoDepCheck{
			target:   "macos_arm64",
			declared: []string{"libfoo.dylib"},
			bundled:  []string{"libbar.dylib", "Example.framework"},
		}
		if err := check.checkBinaryFile(bin); err != nil {
			t.Fatalf("declared/bundled rpath deps rejected: %v", err)
		}
	})

	t.Run("universal fat Mach-O catches non-system dylib in second slice", func(t *testing.T) {
		armSlice := syntheticMachOExec(macho.CpuArm64, nil,
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libSystem.B.dylib"},
		)
		x64Slice := syntheticMachOExec(macho.CpuAmd64, nil,
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libSystem.B.dylib"},
			machoTestLoad{cmd: machoLoadUpwardDylib, name: "/usr/local/lib/libx64only.dylib"},
		)
		bin := writeMachO(t, fatMachO(armSlice, x64Slice))
		err := (cgoDepCheck{target: "macos_universal"}).checkBinaryFile(bin)
		if err == nil || !strings.Contains(err.Error(), "/usr/local/lib/libx64only.dylib") {
			t.Fatalf("expected universal fat Mach-O error naming libx64only.dylib, got %v", err)
		}
	})
}

func TestPackageCommandCgoSharedLibraryChecks(t *testing.T) {
	t.Run("Windows packageCommand fails when exe imports missing libstdc++-6.dll", func(t *testing.T) {
		appDir, fromDir := writePackageFixture(t)
		peBytes := syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_AMD64, []string{"KERNEL32.dll", "libstdc++-6.dll"}, false)
		if err := os.WriteFile(filepath.Join(fromDir, "crychic.exe"), peBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := packageCommand(t.Context(), appDir, &packageOptions{
			target: "windows_x64",
			from:   fromDir,
			exe:    "crychic.exe",
			out:    filepath.Join(t.TempDir(), "setup.exe"),
		})
		if err == nil {
			t.Fatal("expected packageCommand to fail on missing libstdc++-6.dll")
		}
		for _, want := range []string{"libstdc++-6.dll", "statically", nativeManifestName} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing %q", err.Error(), want)
			}
		}

		// Once libstdc++-6.dll sits beside the executable in -from, the check passes.
		if err := os.WriteFile(filepath.Join(fromDir, "libstdc++-6.dll"), []byte("dll"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := checkPackageWindowsCgoDeps(fromDir, "windows_x64", "crychic.exe", nil); err != nil {
			t.Fatalf("checkPackageWindowsCgoDeps failed when DLL is bundled: %v", err)
		}
	})

	t.Run("Windows packageCommand check passes on static PE", func(t *testing.T) {
		_, fromDir := writePackageFixture(t)
		peBytes := syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_AMD64, []string{"KERNEL32.dll", "msvcrt.dll"}, false)
		if err := os.WriteFile(filepath.Join(fromDir, "crychic.exe"), peBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := checkPackageWindowsCgoDeps(fromDir, "windows_x64", "crychic.exe", nil); err != nil {
			t.Fatalf("static PE rejected: %v", err)
		}
	})

	t.Run("macOS packageCommand rejects Homebrew dylib and accepts bundled rpath dylib", func(t *testing.T) {
		root := t.TempDir()
		appDir := filepath.Join(root, "app")
		bundleDir := filepath.Join(root, "Hello.app")
		writeFiles(t, appDir, map[string]string{
			"nsgo.yaml": "name: Hello\nid: dev.example.hello\nversion: 1.0.0\n",
		})
		writeFiles(t, bundleDir, map[string]string{
			"Contents/Info.plist": `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>CFBundleExecutable</key><string>Hello</string></dict></plist>
`,
		})
		badBin := syntheticMachOExec(macho.CpuArm64, nil,
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libSystem.B.dylib"},
			machoTestLoad{cmd: machoLoadDylib, name: "/opt/homebrew/lib/libsqlcipher.0.dylib"},
		)
		binPath := filepath.Join(bundleDir, "Contents", "MacOS", "Hello")
		if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(binPath, badBin, 0o755); err != nil {
			t.Fatal(err)
		}
		outDMG := filepath.Join(t.TempDir(), "hello.dmg")
		_, err := packageCommand(t.Context(), appDir, &packageOptions{
			target: "macos_arm64",
			from:   bundleDir,
			out:    outDMG,
		})
		if err == nil || !strings.Contains(err.Error(), "/opt/homebrew/lib/libsqlcipher.0.dylib") {
			t.Fatalf("expected packageCommand to reject Homebrew dylib, got %v", err)
		}

		// Replace with @rpath dylib bundled in Contents/Frameworks: DMG packaging succeeds.
		goodBin := syntheticMachOExec(macho.CpuArm64, []string{"@executable_path/../Frameworks"},
			machoTestLoad{cmd: machoLoadDylib, name: "/usr/lib/libSystem.B.dylib"},
			machoTestLoad{cmd: machoLoadDylib, name: "@rpath/libsqlcipher.0.dylib"},
		)
		if err := os.WriteFile(binPath, goodBin, 0o755); err != nil {
			t.Fatal(err)
		}
		fwDir := filepath.Join(bundleDir, "Contents", "Frameworks")
		if err := os.MkdirAll(fwDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fwDir, "libsqlcipher.0.dylib"), nativeMachO(true), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := packageCommand(t.Context(), appDir, &packageOptions{
			target: "macos_arm64",
			from:   bundleDir,
			out:    outDMG,
		}); err != nil {
			t.Fatalf("packageCommand rejected bundled @rpath dylib: %v", err)
		}
	})

	t.Run("Android packageCommand rejects missing libc++_shared.so and accepts bundled one", func(t *testing.T) {
		elfBytes := syntheticELF64WithNeeded(elf.EM_AARCH64, androidLinker, "libc.so", "libdl.so", "libc++_shared.so")
		appDir, fromDir := androidPackageFixture(t, string(elfBytes))
		outAPK := filepath.Join(t.TempDir(), "hello.apk")
		_, err := packageCommand(t.Context(), appDir, &packageOptions{
			target: "android_arm64",
			from:   fromDir,
			exe:    "hello",
			out:    outAPK,
		})
		if err == nil || !strings.Contains(err.Error(), "libc++_shared.so") {
			t.Fatalf("expected Android packageCommand to fail on libc++_shared.so, got %v", err)
		}

		// Place a valid Android arm64 ELF shared library as libc++_shared.so in -from: packaging succeeds.
		if err := os.WriteFile(filepath.Join(fromDir, "libc++_shared.so"), nativeELF(true), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := packageCommand(t.Context(), appDir, &packageOptions{
			target: "android_arm64",
			from:   fromDir,
			exe:    "hello",
			out:    outAPK,
		}); err != nil {
			t.Fatalf("Android packageCommand failed with bundled libc++_shared.so: %v", err)
		}
	})
}

func TestMacOSReleaseCgoBuildChecksDeps(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS cgo build requires Xcode on macOS")
	}
	const cgoMain = `package main

/*
int cgo_one(void) { return 1; }
*/
import "C"
import "fmt"

func main() { fmt.Println(int(C.cgo_one())) }
`
	p := cgoAppFixture(t, cgoMain)
	writeFiles(t, p.Dir, map[string]string{
		"nsgo.yaml": "name: CgoRel\nid: dev.nsgo.cgorel\nversion: 1.0.0\nbuild:\n  cgo: [macos]\n  installers: false\n",
	})
	loaded, err := load(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded.Release = true
	if _, err := buildMacApp(t.Context(), loaded, t.TempDir(), runtime.GOARCH); err != nil {
		t.Fatalf("release macOS cgo build with only system libs failed: %v", err)
	}
}

func TestCheckBuiltCgoDepsHelpers(t *testing.T) {
	t.Run("shouldCheckCgoDeps gates on release non-dev non-test cgo-enabled target", func(t *testing.T) {
		p := &project{}
		p.Build.Cgo.Targets = []string{"windows_x64"}
		if p.shouldCheckCgoDeps("windows_x64") {
			t.Fatal("dev build (Release=false) should not gate on cgo deps")
		}
		p.Release = true
		if !p.shouldCheckCgoDeps("windows_x64") {
			t.Fatal("release cgo-enabled target should check deps")
		}
		if p.shouldCheckCgoDeps("linux_x64") {
			t.Fatal("non-cgo target should not check deps")
		}
		p.devClient = true
		if p.shouldCheckCgoDeps("windows_x64") {
			t.Fatal("devClient build should not gate on cgo deps")
		}
		p.devClient, p.testBinary = false, true
		if p.shouldCheckCgoDeps("windows_x64") {
			t.Fatal("testBinary build should not gate on cgo deps")
		}
	})

	t.Run("checkBuiltDesktopCgoDeps checks main binary and companion command on Windows", func(t *testing.T) {
		dir := t.TempDir()
		mainBin := filepath.Join(dir, "App.exe")
		cmdBin := filepath.Join(dir, "helper.exe")
		if err := os.WriteFile(mainBin, syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_AMD64, []string{"KERNEL32.dll"}, false), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cmdBin, syntheticPEWithImports(pe.IMAGE_FILE_MACHINE_AMD64, []string{"KERNEL32.dll", "libwinpthread-1.dll"}, false), 0o644); err != nil {
			t.Fatal(err)
		}
		p := &project{Name: "App", Release: true}
		p.Build.Cgo.Targets = []string{"windows_x64"}
		err := p.checkBuiltDesktopCgoDeps("windows_x64", dir, mainBin, cmdBin)
		if err == nil || !strings.Contains(err.Error(), "helper.exe") || !strings.Contains(err.Error(), "libwinpthread-1.dll") {
			t.Fatalf("expected helper.exe libwinpthread-1.dll failure, got %v", err)
		}
		p.nativeLibraries = map[string][]nativeLibrary{
			"windows_x64": {{Name: "libwinpthread-1.dll"}},
		}
		if err := p.checkBuiltDesktopCgoDeps("windows_x64", dir, mainBin, cmdBin); err != nil {
			t.Fatalf("declared native library should allow companion command: %v", err)
		}
	})

	t.Run("checkBuiltDesktopCgoDeps honors nsgo-natives.yaml linux depends", func(t *testing.T) {
		dir := t.TempDir()
		bin := filepath.Join(dir, "app")
		if err := os.WriteFile(bin, syntheticELF64WithNeeded(elf.EM_X86_64, "", "libc.so.6", "libva.so.2"), 0o755); err != nil {
			t.Fatal(err)
		}
		p := &project{Name: "App", Release: true}
		p.Build.Cgo.Targets = []string{"linux_x64"}
		if err := p.checkBuiltDesktopCgoDeps("linux_x64", dir, bin); err == nil || !strings.Contains(err.Error(), "libva.so.2") {
			t.Fatalf("expected undeclared libva.so.2 failure, got %v", err)
		}
		p.nativeLinuxDeps = map[string][]nativeLinuxDeps{
			"linux_x64": {{Depends: linuxDeps{Deb: []string{"libva2"}, Arch: []string{"libva"}}}},
		}
		if err := p.checkBuiltDesktopCgoDeps("linux_x64", dir, bin); err != nil {
			t.Fatalf("nsgo-natives.yaml linux.depends should allow libva.so.2: %v", err)
		}
	})

	t.Run("checkBuiltMacCgoDeps checks app and plugin extension", func(t *testing.T) {
		app := filepath.Join(t.TempDir(), "App.app")
		mainBin := filepath.Join(app, "Contents", "MacOS", "App")
		pluginBin := filepath.Join(app, "Contents", "PlugIns", "QuickLookPreview.appex", "Contents", "MacOS", "QuickLookPreview")
		for _, bin := range []string{mainBin, pluginBin} {
			if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(mainBin, syntheticMachOExec(macho.CpuArm64, nil, machoTestLoad{name: "/usr/lib/libSystem.B.dylib"}), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pluginBin, syntheticMachOExec(macho.CpuArm64, nil, machoTestLoad{name: "/opt/homebrew/lib/libfoo.dylib"}), 0o755); err != nil {
			t.Fatal(err)
		}
		p := &project{Name: "App", Release: true}
		p.Build.Cgo.Targets = []string{"macos_arm64"}
		err := p.checkBuiltMacCgoDeps("macos_arm64", app)
		if err == nil || !strings.Contains(err.Error(), "QuickLookPreview") || !strings.Contains(err.Error(), "/opt/homebrew/lib/libfoo.dylib") {
			t.Fatalf("expected plugin extension failure, got %v", err)
		}
	})

	t.Run("checkBuiltIOSCgoDeps checks iOS executable against Frameworks", func(t *testing.T) {
		app := filepath.Join(t.TempDir(), "App.app")
		if err := os.MkdirAll(filepath.Join(app, "Frameworks"), 0o755); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(app, "App")
		if err := os.WriteFile(bin, syntheticMachOExec(macho.CpuArm64, nil,
			machoTestLoad{name: "/usr/lib/libSystem.B.dylib"},
			machoTestLoad{name: "@rpath/Custom.framework/Custom"},
		), 0o755); err != nil {
			t.Fatal(err)
		}
		p := &project{Name: "App", Release: true}
		if err := p.checkBuiltIOSCgoDeps("ios", app); err == nil || !strings.Contains(err.Error(), "Custom.framework") {
			t.Fatalf("expected undeclared iOS framework failure, got %v", err)
		}
		p.nativeLibraries = map[string][]nativeLibrary{
			"ios": {{Name: "Custom.framework"}},
		}
		if err := p.checkBuiltIOSCgoDeps("ios", app); err != nil {
			t.Fatalf("declared iOS framework should pass: %v", err)
		}
	})
}
