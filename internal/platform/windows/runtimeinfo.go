//go:build windows

package windows

import (
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/imagedecode"
)

// RuntimeInfo reports the image decoders the backend uses (core.NativeRuntime).
func RuntimeInfo() driver.RuntimeInfo {
	return driver.RuntimeInfo{Images: []driver.ImageDecoder{wicImageDecoder(), {Name: "imagedecode", MIMETypes: imagedecode.MIMETypes()}}}
}

// wicImageDecoder reports the formats of the WIC decoders installed, which
// grow with codec packs such as the HEIF and AV1 extensions.
func wicImageDecoder() driver.ImageDecoder {
	d := driver.ImageDecoder{Name: "wic"}
	if wicDisabled() {
		d.Off = "NSGO_WIC=0"
		return d
	}
	factory, closeFactory, err := openWICFactory()
	if err != nil {
		d.Off = err.Error()
		return d
	}
	defer closeFactory()
	mimes, err := wicDecoderMIMETypes(factory)
	if len(mimes) == 0 && err != nil {
		d.Off = err.Error()
		return d
	}
	d.MIMETypes = mimes
	return d
}
