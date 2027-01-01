//go:build linux && !android

package linux

import (
	"cmp"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

var (
	webkitPrintOperationNew              func(view uintptr) uintptr
	webkitPrintOperationSetPrintSettings func(op, settings uintptr)
	webkitPrintOperationSetPageSetup     func(op, setup uintptr)
	webkitPrintOperationPrint            func(op uintptr)

	gtkEnumeratePrinters       func(fn, data, destroy uintptr, wait int32)
	gtkPrinterIsVirtual        func(uintptr) int32
	gtkPrinterAcceptsPDF       func(uintptr) int32
	gtkPrinterGetName          func(uintptr) uintptr
	gtkPrintSettingsNew        func() uintptr
	gtkPrintSettingsSet        func(settings uintptr, key, value *byte)
	gtkPageSetupNew            func() uintptr
	gtkPageSetupSetPaperSize   func(setup, size uintptr)
	gtkPageSetupSetTopMargin   func(setup uintptr, margin float64, unit int32)
	gtkPageSetupSetRightMargin func(setup uintptr, margin float64, unit int32)
	gtkPageSetupSetBottom      func(setup uintptr, margin float64, unit int32)
	gtkPageSetupSetLeftMargin  func(setup uintptr, margin float64, unit int32)
	gtkPaperSizeNewCustom      func(name, display *byte, width, height float64, unit int32) uintptr
	gtkPaperSizeFree           func(uintptr)
)

const gtkUnitPoints = 1 // GTK_UNIT_POINTS

// bindPrinting binds what printing to a file takes, once, and reports whether this GTK can print.
var bindPrinting = sync.OnceValue(func() bool {
	if sym, err := purego.Dlsym(gtkLib, "gtk_enumerate_printers"); err != nil || sym == 0 {
		return false // GTK can be built without printing
	}
	reg := func(fn any, name string) { purego.RegisterLibFunc(fn, gtkLib, name) }
	reg(&gtkEnumeratePrinters, "gtk_enumerate_printers")
	reg(&gtkPrinterIsVirtual, "gtk_printer_is_virtual")
	reg(&gtkPrinterAcceptsPDF, "gtk_printer_accepts_pdf")
	reg(&gtkPrinterGetName, "gtk_printer_get_name")
	reg(&gtkPrintSettingsNew, "gtk_print_settings_new")
	reg(&gtkPrintSettingsSet, "gtk_print_settings_set")
	reg(&gtkPageSetupNew, "gtk_page_setup_new")
	reg(&gtkPageSetupSetPaperSize, "gtk_page_setup_set_paper_size")
	reg(&gtkPageSetupSetTopMargin, "gtk_page_setup_set_top_margin")
	reg(&gtkPageSetupSetRightMargin, "gtk_page_setup_set_right_margin")
	reg(&gtkPageSetupSetBottom, "gtk_page_setup_set_bottom_margin")
	reg(&gtkPageSetupSetLeftMargin, "gtk_page_setup_set_left_margin")
	reg(&gtkPaperSizeNewCustom, "gtk_paper_size_new_custom")
	reg(&gtkPaperSizeFree, "gtk_paper_size_free")
	cbWebPrinter = newCallback(webPrinterCallback)
	cbWebPrintFinished = newCallback(webPrintFinishedCallback)
	cbWebPrintFailed = newCallback(webPrintFailedCallback)
	return true
})

// filePrinter is the name of GTK's printer that writes PDF files, which is in the user's language, once an enumeration met it.
var filePrinter string

// webPrinterCallback is a GtkPrinterFunc, whose true answer ends the enumeration.
func webPrinterCallback(printer, _ uintptr) int32 {
	if gtkPrinterIsVirtual(printer) != 0 && gtkPrinterAcceptsPDF(printer) != 0 {
		filePrinter = goString(gtkPrinterGetName(printer))
	}
	if filePrinter != "" {
		return 1
	}
	return 0
}

// webPrint is a WebKitPrintOperation that prints to a file under dir, until its finished signal.
type webPrint struct {
	dir  string
	err  error
	done func([]byte, error)
}

var webPrints = map[uintptr]*webPrint{}

func webPrintFailedCallback(op, gerr, _ uintptr) {
	if p := webPrints[op]; p != nil {
		p.err = errors.New("linux: " + gErrorMessage(gerr))
	}
}

// webPrintFinishedCallback ends op, whose finished signal follows a failed one too.
func webPrintFinishedCallback(op, _ uintptr) {
	p := webPrints[op]
	if p == nil {
		return
	}
	delete(webPrints, op)
	gObjectUnref(op)
	go func() {
		pdf, err := os.ReadFile(filepath.Join(p.dir, "page.pdf"))
		os.RemoveAll(p.dir)
		p.done(pdf, cmp.Or(p.err, err))
	}()
}

// webDocumentSize evaluates to the document's size in CSS pixels.
const webDocumentSize = `(()=>{const d=document.documentElement,b=document.body;return JSON.stringify([d.scrollWidth,Math.max(d.scrollHeight,b?b.scrollHeight:0)])})()`

// printWeb has WebKit print page's whole document to a PDF of one page of its size, and calls done on a worker, or on the main loop when it cannot start. WebKit prints with the page's styles for paper.
func printWeb(page uintptr, done func([]byte, error)) {
	webkitWebViewEvaluateJavascript(page, cstr(webDocumentSize), -1, cstr("nsgo-print"), nil, 0, cbAsync, async(func(page, result uintptr) {
		var gerr uintptr
		value := webkitWebViewEvaluateJavascriptFinish(page, result, uintptr(unsafe.Pointer(&gerr)))
		if value == 0 {
			err := errors.New("linux: the web view's page has no size")
			if gerr != 0 {
				err = errors.New("linux: " + gErrorMessage(gerr))
				gErrorFree(gerr)
			}
			done(nil, err)
			return
		}
		p := jscValueToString(value)
		var size [2]float64
		err := json.Unmarshal([]byte(goString(p)), &size)
		gFree(p)
		gObjectUnref(value)
		if err != nil || size[0] <= 0 || size[1] <= 0 {
			done(nil, errors.New("linux: the web view's page has no size"))
			return
		}
		startWebPrint(page, size[0], size[1], done)
	}))
}

// onePagePaper returns the paper, in whole points, that a document of width by height CSS pixels fits on. WebKit lays the document out 1.25 pixels wide per point of paper (PrintContext::minimumShrinkFactor), cut to whole pixels, and cuts a page's height in the same proportion, so paper of exactly the document's size could lose a pixel of width and start a second page with the last lines.
func onePagePaper(width, height float64) (float64, float64) {
	const perPoint = 1.25
	paper := math.Ceil(width/perPoint) + 1
	return paper, math.Ceil((height+1)*paper/math.Floor(paper*perPoint)) + 1
}

func startWebPrint(page uintptr, width, height float64, done func([]byte, error)) {
	if filePrinter == "" {
		// Without waiting, GTK tells only the printers it knows at once, and its own that writes files is one of them.
		gtkEnumeratePrinters(cbWebPrinter, 0, 0, 0)
	}
	if filePrinter == "" {
		done(nil, errors.New("linux: GTK has no printer that writes files"))
		return
	}
	dir, err := os.MkdirTemp("", "nsgo-print-*")
	if err != nil {
		done(nil, err)
		return
	}
	settings := gtkPrintSettingsNew()
	defer gObjectUnref(settings)
	for _, s := range [][2]string{
		{"printer", filePrinter},
		{"output-uri", (&url.URL{Scheme: "file", Path: filepath.Join(dir, "page.pdf")}).String()},
		{"output-file-format", "pdf"},
	} {
		gtkPrintSettingsSet(settings, cstr(s[0]), cstr(s[1]))
	}
	width, height = onePagePaper(width, height)
	paper := gtkPaperSizeNewCustom(cstr("nsgo-page"), cstr("nsgo-page"), width, height, gtkUnitPoints)
	defer gtkPaperSizeFree(paper)
	setup := gtkPageSetupNew()
	defer gObjectUnref(setup)
	gtkPageSetupSetPaperSize(setup, paper)
	for _, margin := range []func(uintptr, float64, int32){gtkPageSetupSetTopMargin, gtkPageSetupSetRightMargin, gtkPageSetupSetBottom, gtkPageSetupSetLeftMargin} {
		margin(setup, 0, gtkUnitPoints)
	}
	op := webkitPrintOperationNew(page)
	webPrints[op] = &webPrint{dir: dir, done: done}
	webkitPrintOperationSetPrintSettings(op, settings)
	webkitPrintOperationSetPageSetup(op, setup)
	gSignalConnect(op, "failed", cbWebPrintFailed, 0)
	gSignalConnect(op, "finished", cbWebPrintFinished, 0)
	webkitPrintOperationPrint(op)
}

// pdfWeb answers a WebSnapshot command that asks for a PDF.
func (w *window) pdfWeb(v *view, count uint32) {
	dispatch := w.engine.Dispatch
	if !bindPrinting() {
		dispatch(driver.Event{Kind: driver.EventFiles, Count: count, Text: driver.NoWebSnapshot})
		return
	}
	printWeb(v.web.widget, func(pdf []byte, err error) { dispatch(driver.CaptureResult(count, pdf, err)) })
}
