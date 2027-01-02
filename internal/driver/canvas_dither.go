package driver

// CanvasDitherHost is set by a backend whose dithering of canvases links only into apps that dither, to a value implementing CanvasDitherer; it stays nil elsewhere. Drawing.SetDither type-asserts it when turned on, so the dithering stays unreachable to Go's linker in an app that never calls it.
var CanvasDitherHost any

// CanvasDitherer connects a backend's dithering of canvases. SetDither calls it each time it turns dithering on, on the UI thread.
type CanvasDitherer interface {
	EnableCanvasDither()
}
