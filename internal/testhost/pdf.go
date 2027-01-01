package testhost

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"regexp"
	"strconv"
)

// PDFPages reads how many pages a PDF that a platform's engine wrote has and the first one's size in points. It searches the objects rather than follow the file's tables, with those cairo compresses into streams.
func PDFPages(data []byte) (pages int, width, height float64, err error) {
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return 0, 0, 0, errors.New("testhost: no PDF")
	}
	// Compiled here, not in package variables: every app links this package, and a variable's value would link regexp into it (TestUIAppLinks).
	var (
		stream = regexp.MustCompile(`stream\r?\n`)
		page   = regexp.MustCompile(`/Type\s*/Page\b`)
		size   = regexp.MustCompile(`/MediaBox\s*\[\s*0\s+0\s+([0-9.]+)\s+([0-9.]+)\s*\]`)
	)
	objects := bytes.Clone(data)
	for _, at := range stream.FindAllIndex(data, -1) {
		z, err := zlib.NewReader(bytes.NewReader(data[at[1]:]))
		if err != nil {
			continue // not compressed, or the end of a stream
		}
		if text, err := io.ReadAll(z); err == nil {
			objects = append(objects, text...)
		}
	}
	box := size.FindSubmatch(objects)
	if box == nil {
		return 0, 0, 0, errors.New("testhost: the PDF tells no page size")
	}
	width, _ = strconv.ParseFloat(string(box[1]), 64)
	height, _ = strconv.ParseFloat(string(box[2]), 64)
	return len(page.FindAll(objects, -1)), width, height, nil
}
