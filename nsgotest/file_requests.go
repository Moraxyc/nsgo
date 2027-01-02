package nsgotest

import (
	"io"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// ImagePick records the app's photo picker or camera options.
type ImagePick struct {
	// Limit is the most images the user picks: 1 for a single pick.
	Limit        int
	MaxDimension int
	Quality      float32
	Format       core.PickFormat
}

func imagePick(r driver.PickRequest) ImagePick {
	return ImagePick{Limit: r.Limit, MaxDimension: r.MaxDimension, Quality: r.Quality, Format: r.Format}
}

// CodeScan records the kinds of codes the app asked to scan. An empty
// list asks for QR codes.
type CodeScan struct {
	Kinds []core.CodeKind
}

// Wants reports whether the scanner reads the given kind.
func (s CodeScan) Wants(k core.CodeKind) bool {
	return (driver.ScanRequest{Kinds: s.Kinds}).Wants(k)
}

func codeScan(r driver.ScanRequest) CodeScan {
	return CodeScan{Kinds: slices.Clone(r.Kinds)}
}

// FilePick records the app's options for picking files.
type FilePick struct {
	// Limit is the most files the user picks: 1 for a single pick, 0 for no limit.
	Limit     int
	Title     string
	Button    string
	TypesName string
	Start     string
	Types     []string
}

func filePick(r driver.FilesRequest) FilePick {
	return FilePick{
		Limit: r.Limit, Title: r.Title, Button: r.Button, TypesName: r.TypesName,
		Start: r.Start, Types: slices.Clone(r.Types),
	}
}

// MediaPick records the app's options for picking media from the photo library
// or system file dialog.
type MediaPick struct {
	// Limit is the most items the user picks: 1 for a single pick, 0 for no limit.
	Limit  int
	Kind   core.MediaKind
	Title  string
	Button string
	Start  string
}

func mediaPick(r driver.MediaRequest) MediaPick {
	return MediaPick{
		Limit: r.Limit, Kind: r.Kind, Title: r.Title, Button: r.Button, Start: r.Start,
	}
}

// DirectoryPick records the app's options for picking directories.
type DirectoryPick struct {
	// Limit is the most folders the user picks: 1 for a single pick, 0 for no limit.
	Limit   int
	Title   string
	Button  string
	Start   string
	Persist bool
	// Write says the app asked to write into the folder: a core.Directory with a Path answering it, such as t.TempDir(), comes back Writable.
	Write bool
}

func directoryPick(r driver.DirectoriesRequest) DirectoryPick {
	return DirectoryPick{Limit: r.Limit, Title: r.Title, Button: r.Button, Start: r.Start, Persist: r.Persist, Write: r.Write}
}

// FileSave records the app's suggested file name and what it wants to
// save, from SourceURI, Path, Open, or Data.
type FileSave struct {
	Photo     bool
	Video     bool
	Name      string
	MIME      string
	Types     []string
	TypesName string
	// Filters are the entries of the dialog's type menu, where the app gave several.
	Filters   []core.SaveFilter
	Title     string
	Button    string
	Start     string
	SourceURI string
	Path      string
	Open      func() (io.ReadCloser, error)
	Data      []byte
	// Preflight asks the platform to confirm the destination before writing.
	Preflight bool
	// ChooseOnly asks for the destination without writing to it.
	ChooseOnly bool
}

func fileSave(r driver.SaveRequest) FileSave {
	return FileSave{
		Photo: r.Photo, Video: r.Video, Name: r.Name, MIME: r.MIME, Types: slices.Clone(r.Types), TypesName: r.TypesName,
		Filters: slices.Clone(r.Filters), Title: r.Title, Button: r.Button, Start: r.Start, SourceURI: r.SourceURI, Path: r.Path, Open: r.Opener, Data: slices.Clone(r.Data), Preflight: r.Preflight, ChooseOnly: r.ChooseOnly,
	}
}
