//go:build darwin

package apple

import (
	"errors"
	"math"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/objcblock"
)

var (
	cgPDFDocumentCreateWithProvider func(provider uintptr) uintptr
	cgPDFDocumentGetNumberOfPages   func(doc uintptr) uintptr
	cgPDFDocumentGetPage            func(doc uintptr, number uintptr) uintptr
	cgPDFPageGetBoxRect             func(page uintptr, box int32) CGRect
	cgContextDrawPDFPage            func(ctx, page uintptr)
)

var loadPDFOnce sync.Once

func loadPDF() {
	loadPDFOnce.Do(func() {
		cg := load("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
		purego.RegisterLibFunc(&cgPDFDocumentCreateWithProvider, cg, "CGPDFDocumentCreateWithProvider")
		purego.RegisterLibFunc(&cgPDFDocumentGetNumberOfPages, cg, "CGPDFDocumentGetNumberOfPages")
		purego.RegisterLibFunc(&cgPDFDocumentGetPage, cg, "CGPDFDocumentGetPage")
		purego.RegisterLibFunc(&cgPDFPageGetBoxRect, cg, "CGPDFPageGetBoxRect")
		purego.RegisterLibFunc(&cgContextDrawPDFPage, cg, "CGContextDrawPDFPage")
	})
}

// Snapshot renders the page to a PNG and calls done on the main thread, or on a worker once it has the pixels: its viewport through takeSnapshotWithConfiguration, or its whole document through createPDFWithConfiguration, whose pages are put together again and drawn at scale pixels a point. A PDF is that document itself. WebKit renders the page in its own process, so neither needs the view on screen. Call it on the main thread.
func (w *Web) Snapshot(opts driver.WebSnapshot, scale float64, done func([]byte, error)) {
	if w.web == 0 {
		done(nil, errors.New("apple: the web view has no page"))
		return
	}
	if scale <= 0 {
		scale = 1
	}
	if opts.PDF {
		w.pdf(done)
		return
	}
	if opts.FullPage {
		w.snapshotDocument(scale, done)
		return
	}
	answer := objcblock.New(func(_ objc.Block, image, failure objc.ID) {
		if image == 0 {
			done(nil, snapshotError(failure))
			return
		}
		var cg uintptr
		if objc.Send[bool](image, sel("respondsToSelector:"), sel("CGImage")) {
			cg = uintptr(image.Send(sel("CGImage"))) // UIImage
		} else {
			cg = uintptr(image.Send(sel("CGImageForProposedRect:context:hints:"), uintptr(0), objc.ID(0), objc.ID(0))) // NSImage
		}
		if cg == 0 {
			done(nil, errors.New("apple: the web view rendered no pixels"))
			return
		}
		cg = Retain(cg)
		go func() {
			var (
				data []byte
				err  error
			)
			WithPool(func() {
				defer Release(cg)
				data, err = PNGImage(cg)
			})
			done(data, err)
		}()
	})
	defer answer.Release()
	w.web.Send(sel("takeSnapshotWithConfiguration:completionHandler:"), objc.ID(0), answer)
}

// pdf calls done on the main thread with the whole document as one PDF page.
func (w *Web) pdf(done func([]byte, error)) {
	answer := objcblock.New(func(_ objc.Block, pdf, failure objc.ID) {
		if pdf == 0 {
			done(nil, snapshotError(failure))
			return
		}
		done(Bytes(pdf), nil)
	})
	defer answer.Release()
	w.web.Send(sel("createPDFWithConfiguration:completionHandler:"), objc.ID(0), answer)
}

func (w *Web) snapshotDocument(scale float64, done func([]byte, error)) {
	w.pdf(func(data []byte, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		go func() {
			var (
				pngData []byte
				err     error
			)
			WithPool(func() {
				pngData, err = rasterizePDF(data, scale)
			})
			done(pngData, err)
		}()
	})
}

func snapshotError(failure objc.ID) error {
	if failure == 0 {
		return errors.New("apple: the web view rendered no pixels")
	}
	return errors.New("apple: " + GoString(failure.Send(sel("localizedDescription"))))
}

// rasterizePDF draws the pages of pdf below each other at scale pixels a point and encodes them as one PNG. WebKit gives a document one page up to 14400 points, the largest a PDF page may be, and cuts a taller one into several.
func rasterizePDF(pdf []byte, scale float64) ([]byte, error) {
	if len(pdf) == 0 {
		return nil, errors.New("apple: the web view rendered no page")
	}
	loadPDF()
	cfData := cfDataCreate(0, &pdf[0], len(pdf))
	defer Release(cfData)
	provider := cgDataProviderCreateWithData(cfData)
	defer Release(provider)
	doc := cgPDFDocumentCreateWithProvider(provider)
	if doc == 0 {
		return nil, errors.New("apple: the web view's page does not read as a PDF")
	}
	defer Release(doc)
	const mediaBox = 0 // kCGPDFMediaBox
	type sheet struct {
		page uintptr
		box  CGRect
	}
	var (
		sheets []sheet
		size   CGSize
	)
	for number := uintptr(1); number <= cgPDFDocumentGetNumberOfPages(doc); number++ {
		page := cgPDFDocumentGetPage(doc, number)
		if page == 0 {
			return nil, errors.New("apple: the web view rendered no page")
		}
		box := cgPDFPageGetBoxRect(page, mediaBox)
		sheets = append(sheets, sheet{page: page, box: box})
		size.Width = max(size.Width, box.Size.Width)
		size.Height += box.Size.Height
	}
	width, height := int(math.Ceil(size.Width*scale)), int(math.Ceil(size.Height*scale))
	if width <= 0 || height <= 0 {
		return nil, errors.New("apple: the web view's page has no size")
	}
	bitmapsLoaded.Do(loadBitmaps)
	const premultipliedFirst, byteOrder32Little = 2, 2 << 12
	ctx := cgBitmapContextCreate(0, uintptr(width), uintptr(height), 8, uintptr(width*4), srgb, premultipliedFirst|byteOrder32Little)
	if ctx == 0 {
		return nil, errors.New("apple: the web view's page is too large to render")
	}
	defer Release(ctx)
	cgContextScaleCTM(ctx, scale, scale)
	// The context's origin is its bottom left, so the first page is the highest one.
	bottom := size.Height
	for _, s := range sheets {
		bottom -= s.box.Size.Height
		cgContextSaveGState(ctx)
		cgContextTranslateCTM(ctx, -s.box.Origin.X, bottom-s.box.Origin.Y)
		cgContextDrawPDFPage(ctx, s.page)
		cgContextRestoreGState(ctx)
	}
	image := cgBitmapContextCreateImage(ctx)
	defer Release(image)
	return PNGImage(image)
}
