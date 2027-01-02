//go:build windows

package windows

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/exif"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
	"github.com/nsgo-dev/nsgo/internal/platform/imageload"
)

// Windows Imaging Component (WIC) decodes local raster image files directly
// from their filesystem path, or from one read of a network volume's file
// into native memory, into native CoTaskMemAlloc buffers of
// premultiplied BGRA (GUID_WICPixelFormat32bppPBGRA), keeping both encoded
// file bytes and decoded pixels off Go's heap. Multi-frame animations, SVG,
// KTX2 and any format WIC rejects fall back cleanly to imagedecode.
// NSGO_WIC=0 disables WIC for testing or diagnostics.

var (
	clsidWICImagingFactory       = parseGUID("CACAF262-9370-4615-A13B-9F5539DA4C0A")
	iidWICImagingFactory         = parseGUID("EC5EC8A9-C395-4314-9C77-54D7A935FF70")
	guidWICPixelFormat32bppPBGRA = parseGUID("6FDDC324-4E03-4BFE-B185-3D77768DC910")
	errWICFallback               = errors.New("wic: fall back to imagedecode")
	wicConvertBitmapSource       = syscall.NewLazyDLL("windowscodecs.dll").NewProc("WICConvertBitmapSource")
)

const (
	// IWICImagingFactory vtable slots.
	wicFactoryCreateDecoderFromFilename = 3
	wicCreateDecoderFromStream          = 4
	wicFactoryCreateFormatConverter     = 10
	wicCreateScaler                     = 11
	wicCreateStream                     = 14

	// IWICStream vtable slots.
	wicStreamFromMemory = 16

	// IWICBitmapDecoder vtable slots.
	wicDecoderGetFrameCount = 12
	wicDecoderFrame         = 13

	// IWICBitmapSource / IWICBitmapFrameDecode / IWICFormatConverter / IWICBitmapScaler vtable slots.
	wicSourceSize       = 3
	wicSourceCopyPixels = 7
	wicScalerInitialize = 8
)

// nativePixels owns a CoTaskMemAlloc pixel buffer outside Go's heap. free
// releases it once, when the owning slot drops its picture or when the
// collector finds the picture unreachable first.
type nativePixels struct {
	ptr   uintptr
	freed atomic.Bool
}

func (n *nativePixels) free() {
	if n == nil || n.freed.Swap(true) {
		return
	}
	if n.ptr != 0 {
		coTaskMemFree.Call(n.ptr)
	}
}

func (p *picture) own(n *nativePixels) {
	p.native = n
	p.cleanup = runtime.AddCleanup(p, func(n *nativePixels) { n.free() }, n)
}

func (p *picture) free() {
	switch {
	case p == nil:
	case p.shared != nil:
		p.shared.release()
	default:
		p.native.free()
	}
}

func wicDisabled() bool {
	return os.Getenv("NSGO_WIC") == "0"
}

// wicDecodeFile decodes a still raster image file directly from path via WIC
// into a premultiplied BGRA buffer outside Go's heap. When still is false and
// the file has more than one frame, it returns errWICFallback so callers can
// handle animation delays, disposal and loop counts.
func wicDecodeFile(path string, still bool) (*picture, error) {
	return wicDecodeFileRequest(context.Background(), imageload.LocalFile{Path: path}, imageDecodeRequest{still: still}, nil)
}

// wicDecodeFileRequest decodes lf as wicDecodeFile does, from one read of it
// into native memory when it is on a network volume (imageload.ReadNative),
// as CreateDecoderFromFilename would read it piece by piece.
func wicDecodeFileRequest(ctx context.Context, lf imageload.LocalFile, request imageDecodeRequest, progress imageload.Progress) (*picture, error) {
	if lf.Path == "" || wicDisabled() {
		return nil, errWICFallback
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if lf.Size > 0 && imageload.OnNetworkVolume(lf.Path) {
		return wicDecodeNetworkFile(ctx, lf, request, progress)
	}
	factory, closeFactory, err := openWICFactory()
	if err != nil {
		return nil, err
	}
	defer closeFactory()
	const (
		genericRead                    = 0x80000000
		wicDecodeMetadataCacheOnDemand = 0
	)
	var decoder *comObject
	if hr := factory.call(
		wicFactoryCreateDecoderFromFilename,
		uintptr(unsafe.Pointer(wide(lf.Path))),
		0,
		genericRead,
		wicDecodeMetadataCacheOnDemand,
		uintptr(unsafe.Pointer(&decoder)),
	); failed(hr) || decoder == nil {
		return nil, hresultError("wic: CreateDecoderFromFilename", hr)
	}
	defer decoder.release()
	return decodeWICFile(ctx, factory, decoder, request)
}

// wicDecodeNetworkFile decodes lf, a file on a network volume, from one plain
// read of it into CoTaskMemAlloc memory.
func wicDecodeNetworkFile(ctx context.Context, lf imageload.LocalFile, request imageDecodeRequest, progress imageload.Progress) (*picture, error) {
	factory, closeFactory, err := openWICFactory()
	if err != nil {
		return nil, err
	}
	defer closeFactory()
	var mem uintptr
	n, err := imageload.ReadNative(ctx, lf, func(size int) []byte {
		if uint64(size) > uint64(^uint32(0)) {
			return nil
		}
		mem, _, _ = coTaskMemAlloc.Call(uintptr(size))
		if mem == 0 {
			return nil
		}
		return unsafe.Slice(*(**byte)(unsafe.Pointer(&mem)), size)
	}, progress)
	if mem != 0 {
		defer coTaskMemFree.Call(mem)
	}
	if err != nil {
		return nil, err
	}
	decoder, closeDecoder, err := openWICMemoryDecoder(factory, mem, n)
	if err != nil {
		return nil, err
	}
	defer closeDecoder()
	return decodeWICFile(ctx, factory, decoder, request)
}

// decodeWICFile decodes a file's still frame, or leaves an animation to
// imagedecode.
func decodeWICFile(ctx context.Context, factory, decoder *comObject, request imageDecodeRequest) (*picture, error) {
	var count uint32
	if hr := decoder.call(wicDecoderGetFrameCount, uintptr(unsafe.Pointer(&count))); failed(hr) {
		return nil, hresultError("wic: GetFrameCount", hr)
	}
	if count == 0 {
		return nil, errors.New("wic: image has no frames")
	}
	if !request.still && count > 1 {
		return nil, errWICFallback
	}
	return decodeWICStillFrame(ctx, factory, decoder, request)
}

// wicSizeFile reads a local raster image's pixel dimensions directly from path
// via WIC without decoding pixels or copying the file onto Go's heap.
func wicSizeFile(path string) (driver.Size, error) {
	if path == "" || wicDisabled() {
		return driver.Size{}, imagedecode.ErrFormat
	}
	factory, closeFactory, err := openWICFactory()
	if err != nil {
		return driver.Size{}, err
	}
	defer closeFactory()
	const (
		genericRead                    = 0x80000000
		wicDecodeMetadataCacheOnDemand = 0
	)
	var decoder *comObject
	if hr := factory.call(
		wicFactoryCreateDecoderFromFilename,
		uintptr(unsafe.Pointer(wide(path))),
		0,
		genericRead,
		wicDecodeMetadataCacheOnDemand,
		uintptr(unsafe.Pointer(&decoder)),
	); failed(hr) || decoder == nil {
		return driver.Size{}, hresultError("wic: CreateDecoderFromFilename", hr)
	}
	defer decoder.release()

	frame, err := wicFirstFrame(decoder)
	if err != nil {
		return driver.Size{}, err
	}
	defer frame.release()

	w, h, err := wicFrameSize(frame)
	if err != nil {
		return driver.Size{}, err
	}
	return driver.Size{Width: driver.Points(w), Height: driver.Points(h)}, nil
}

// wicStill keeps APNG on the compositing decoder, including its distinct
// default image when the first animation frame follows IDAT.
func wicStill(data []byte) bool {
	switch imagedecode.Sniff(data) {
	case imagedecode.JPEG, imagedecode.BMP:
		return true
	case imagedecode.PNG:
		for b := data[8:]; len(b) >= 12; {
			n := uint64(binary.BigEndian.Uint32(b)) + 12
			if n > uint64(len(b)) {
				return false
			}
			switch string(b[4:8]) {
			case "acTL":
				return false
			case "IDAT":
				return true
			}
			b = b[int(n):]
		}
	}
	return false
}

// decodeWIC decodes data upright: WIC gives pixels as they are stored,
// whatever their EXIF orientation.
func decodeWIC(ctx context.Context, data []byte, request imageDecodeRequest) (*picture, error) {
	turn := exif.Orientation(bytes.NewReader(data))
	pic, err := decodeWICAsStored(ctx, data, request.asStored(turn))
	if err != nil {
		return nil, err
	}
	return pic.upright(turn)
}

// decodeWICAsStored completes the pipeline on one COM thread. Only owned pixels
// cross back to callers, so decoder interfaces never cross apartments.
func decodeWICAsStored(ctx context.Context, data []byte, request imageDecodeRequest) (*picture, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) == 0 || uint64(len(data)) > uint64(^uint32(0)) {
		return nil, imagedecode.ErrFormat
	}
	if imagedecode.Sniff(data) == imagedecode.GIF {
		var err error
		data, err = imagedecode.LimitGIF(data, request.still)
		if err != nil {
			return nil, err
		}
	}
	factory, closeFactory, err := openWICFactory()
	if err != nil {
		return nil, err
	}
	defer closeFactory()
	if imagedecode.Sniff(data) == imagedecode.WebP {
		animation, err := imagedecode.ParseWebPAnimation(data, request.still)
		if err != nil {
			return nil, err
		}
		if animation != nil {
			return decodeWICWebP(ctx, factory, animation, request)
		}
	}
	return decodeWICBitmap(ctx, factory, data, request)
}

// openWICFactory keeps its COM apartment on the calling thread until close runs.
func openWICFactory() (*comObject, func(), error) {
	runtime.LockOSThread()
	// A RenderDrawing caller can already own an STA apartment.
	hr, _, _ := coInitializeEx.Call(0, coinitMultithreaded)
	if failed(hr) && uint32(hr) != rpcEChangedMode {
		runtime.UnlockOSThread()
		return nil, nil, hresultError("windows: initialize image decoder", hr)
	}
	var factory *comObject
	closeFactory := func() {
		factory.release()
		if !failed(hr) {
			coUninitialize.Call()
		}
		runtime.UnlockOSThread()
	}
	if result, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidWICImagingFactory)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidWICImagingFactory)), uintptr(unsafe.Pointer(&factory))); failed(result) || factory == nil {
		closeFactory()
		return nil, nil, hresultError("windows: create image factory", result)
	}
	return factory, closeFactory, nil
}

// openWICDecoder keeps the bytes backing its stream pinned and alive until close runs.
func openWICDecoder(factory *comObject, data []byte) (*comObject, func(), error) {
	if len(data) == 0 || uint64(len(data)) > uint64(^uint32(0)) {
		return nil, nil, imagedecode.ErrFormat
	}
	var pinner runtime.Pinner
	pinner.Pin(&data[0])
	decoder, closeDecoder, err := openWICMemoryDecoder(factory, uintptr(unsafe.Pointer(&data[0])), len(data))
	if err != nil {
		pinner.Unpin()
		return nil, nil, err
	}
	return decoder, func() {
		closeDecoder()
		pinner.Unpin()
		runtime.KeepAlive(data)
	}, nil
}

// openWICMemoryDecoder decodes the n bytes at mem, which must outlive close.
func openWICMemoryDecoder(factory *comObject, mem uintptr, n int) (*comObject, func(), error) {
	if mem == 0 || n <= 0 || uint64(n) > uint64(^uint32(0)) {
		return nil, nil, imagedecode.ErrFormat
	}
	var stream *comObject
	if hr := factory.call(wicCreateStream, uintptr(unsafe.Pointer(&stream))); failed(hr) || stream == nil {
		return nil, nil, hresultError("windows: create image stream", hr)
	}
	var decoder *comObject
	closeDecoder := func() {
		decoder.release()
		stream.release()
	}
	if hr := stream.call(wicStreamFromMemory, mem, uintptr(n)); failed(hr) {
		closeDecoder()
		return nil, nil, hresultError("windows: open image stream", hr)
	}
	if hr := factory.call(wicCreateDecoderFromStream, stream.ptr(), 0, 0, uintptr(unsafe.Pointer(&decoder))); failed(hr) || decoder == nil {
		closeDecoder()
		return nil, nil, hresultError("windows: create image decoder", hr)
	}
	return decoder, closeDecoder, nil
}

// wicFirstFrame selects the first TIFF page or first ICO entry consistently
// for both display and size queries, regardless of the view's size.
func wicFirstFrame(decoder *comObject) (*comObject, error) {
	var frame *comObject
	if hr := decoder.call(wicDecoderFrame, 0, uintptr(unsafe.Pointer(&frame))); failed(hr) || frame == nil {
		return nil, hresultError("windows: read image frame", hr)
	}
	return frame, nil
}

func wicFrameSize(frame *comObject) (uint32, uint32, error) {
	var width, height uint32
	if hr := frame.call(wicSourceSize, uintptr(unsafe.Pointer(&width)), uintptr(unsafe.Pointer(&height))); failed(hr) {
		return 0, 0, hresultError("windows: read image size", hr)
	}
	if width == 0 || height == 0 {
		return 0, 0, imagedecode.ErrFormat
	}
	return width, height, nil
}

// wicImageSize reads the size of BMP and of the formats imagedecode does not
// know with WIC, whose installed codecs decide what it reads.
func wicImageSize(data []byte) (driver.Size, error) {
	if format := imagedecode.Sniff(data); wicDisabled() || format != imagedecode.Unknown && format != imagedecode.BMP {
		return imagedecode.Size(data)
	}
	factory, closeFactory, err := openWICFactory()
	if err != nil {
		return driver.Size{}, err
	}
	defer closeFactory()
	decoder, closeDecoder, err := openWICDecoder(factory, data)
	if err != nil {
		return driver.Size{}, err
	}
	defer closeDecoder()
	frame, err := wicFirstFrame(decoder)
	if err != nil {
		return driver.Size{}, err
	}
	defer frame.release()
	width, height, err := wicFrameSize(frame)
	return driver.Size{Width: driver.Points(width), Height: driver.Points(height)}, err
}

func decodeWICBitmap(ctx context.Context, factory *comObject, data []byte, request imageDecodeRequest) (*picture, error) {
	decoder, closeDecoder, err := openWICDecoder(factory, data)
	if err != nil {
		return nil, err
	}
	defer closeDecoder()
	if imagedecode.Sniff(data) == imagedecode.GIF {
		return decodeWICGIF(ctx, decoder, data, request)
	}
	return decodeWICStillFrame(ctx, factory, decoder, request)
}

func decodeWICStillFrame(ctx context.Context, factory, decoder *comObject, request imageDecodeRequest) (*picture, error) {
	frame, err := wicFirstFrame(decoder)
	if err != nil {
		return nil, err
	}
	defer frame.release()
	width, height, err := wicFrameSize(frame)
	if err != nil {
		return nil, err
	}
	if uint64(width)*uint64(height) > imagedecode.MaxBitmapPixels {
		return nil, fmt.Errorf("%w: %d×%d pixels", imagedecode.ErrTooLarge, width, height)
	}
	var source *comObject
	if hr, _, _ := wicConvertBitmapSource.Call(uintptr(unsafe.Pointer(&guidWICPixelFormat32bppPBGRA)), frame.ptr(), uintptr(unsafe.Pointer(&source))); failed(hr) || source == nil {
		return nil, hresultError("windows: convert image pixels", hr)
	}
	defer source.release()
	outputWidth, outputHeight := request.size(int(width), int(height))
	if outputWidth != int(width) || outputHeight != int(height) {
		var scaler *comObject
		if hr := factory.call(wicCreateScaler, uintptr(unsafe.Pointer(&scaler))); failed(hr) || scaler == nil {
			return nil, hresultError("windows: create image scaler", hr)
		}
		defer scaler.release()
		const interpolationFant = 3
		// Filter premultiplied colors so transparent RGB never bleeds into edges.
		if hr := scaler.call(wicScalerInitialize, source.ptr(), uintptr(outputWidth), uintptr(outputHeight), interpolationFant); failed(hr) {
			return nil, hresultError("windows: scale image", hr)
		}
		source = scaler
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pic, err := newWICPicture(outputWidth, outputHeight, 1, driver.Size{Width: driver.Points(width), Height: driver.Points(height)})
	if err != nil {
		return nil, err
	}
	defer runtime.KeepAlive(pic)
	if hr := source.call(wicSourceCopyPixels, 0, uintptr(outputWidth)*4, uintptr(len(pic.frames[0].Pix)), pic.native.ptr); failed(hr) {
		pic.free()
		return nil, hresultError("windows: decode image pixels", hr)
	}
	if err := ctx.Err(); err != nil {
		pic.free()
		return nil, err
	}
	return pic, nil
}

func allocateWICPixels(n int) (uintptr, []byte, error) {
	if n <= 0 {
		return 0, nil, imagedecode.ErrFormat
	}
	mem, _, _ := coTaskMemAlloc.Call(uintptr(n))
	if mem == 0 {
		return 0, nil, errors.New("windows: allocate image pixels")
	}
	return mem, unsafe.Slice(*(**byte)(unsafe.Pointer(&mem)), n), nil
}

func newWICPicture(width, height, count int, size driver.Size) (*picture, error) {
	if width <= 0 || height <= 0 || count <= 0 {
		return nil, imagedecode.ErrFormat
	}
	frameBytes64 := uint64(width) * uint64(height) * 4
	if frameBytes64 == 0 || frameBytes64 > math.MaxInt/uint64(count) {
		return nil, imagedecode.ErrTooLarge
	}
	frameBytes := int(frameBytes64)
	mem, pixels, err := allocateWICPixels(frameBytes * count)
	if err != nil {
		return nil, err
	}
	pic := &picture{width: width, height: height, size: size, frames: make([]imagedecode.Frame, count)}
	for i := range pic.frames {
		pic.frames[i].Pix = pixels[i*frameBytes : (i+1)*frameBytes : (i+1)*frameBytes]
	}
	pic.own(&nativePixels{ptr: mem})
	return pic, nil
}

func freeWICPixels(mem uintptr) {
	coTaskMemFree.Call(mem)
}
