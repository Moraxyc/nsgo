//go:build (darwin && !ios) || windows || nsgotest || nsgocheck

package core

import (
	"bytes"
	"fmt"
	"image/png"
)

// checkAppIcon decodes image as a PNG within the decoders' pixel budget, so the platform is sent only an image it can show.
func checkAppIcon(image []byte) error {
	cfg, err := png.DecodeConfig(bytes.NewReader(image))
	if err != nil {
		return fmt.Errorf("nsgo: app icon: %w", err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxDecodePixels {
		return fmt.Errorf("nsgo: app icon: %dx%d: %w", cfg.Width, cfg.Height, ErrImageTooLarge)
	}
	if _, err := png.Decode(bytes.NewReader(image)); err != nil {
		return fmt.Errorf("nsgo: app icon: %w", err)
	}
	return nil
}
