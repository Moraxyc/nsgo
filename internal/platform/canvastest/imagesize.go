package canvastest

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The image size sample's size in points.
const ImageSizeWidth, ImageSizeHeight = 148, 164

// imageSizeTexels is the side in pixels of the sample's picture, whose rows and columns each have a level of their own.
const imageSizeTexels = 8

// ImageSizeShader draws image0 as it is, unsmoothed.
const ImageSizeShader = `package main

func Fragment(dst vec4, pos vec2) vec4 {
	return image0At(pos / rectSize() * image0Size())
}
`

func imageSizeLevel(i int) uint8 { return uint8(20 + 30*i) }

func imageSizePicture() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, imageSizeTexels, imageSizeTexels))
	for y := range imageSizeTexels {
		for x := range imageSizeTexels {
			img.SetRGBA(x, y, color.RGBA{R: imageSizeLevel(x), G: imageSizeLevel(y), B: 120, A: 255})
		}
	}
	return img
}

// ImageSizeSource makes the sample's picture as an encoded PNG, or as a pixel buffer.
func ImageSizeSource(encoded bool) driver.ImageSource {
	img := imageSizePicture()
	if !encoded {
		return driver.ImageSource{Pixels: img, Version: 1}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		panic(err)
	}
	return driver.ImageSource{Data: data.Bytes()}
}

// ImageSizeCompressedSource makes the picture as an ETC2 texture of 32 by 32 pixels, each of the picture's a block of one color. Its declared size makes it the same picture to the sample.
func ImageSizeCompressedSource() driver.ImageSource {
	img := imageSizePicture()
	var data []byte
	for y := range imageSizeTexels {
		for x := range imageSizeTexels {
			c := img.RGBAAt(x, y)
			// A differential block: 5 bits a channel, no difference between its halves, and every pixel 2 levels up.
			five := func(v uint8) byte { return byte(math.Round(float64(v-2)*31/255)) << 3 }
			data = append(data, five(c.R), five(c.G), five(c.B), 2, 0, 0, 0, 0)
		}
	}
	const side = 4 * imageSizeTexels
	return driver.ImageSource{Compressed: &driver.CompressedImage{Format: driver.CompressedETC2RGB8Unorm, Width: side, Height: side, Data: data, Premultiplied: true}}
}

// ImageSizeOffscreen is the size in points of an offscreen image of the sample's picture, which DrawImageSizePicture draws.
var ImageSizeOffscreen = driver.Size{Width: imageSizeTexels, Height: imageSizeTexels}

// DrawImageSizePicture draws the picture as fills.
func DrawImageSizePicture(d *driver.Drawing) {
	img := imageSizePicture()
	for y := range imageSizeTexels {
		for x := range imageSizeTexels {
			c := img.RGBAAt(x, y)
			d.SetFillColor(driver.RGB(uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B))).FillRect(float32(x), float32(y), 1, 1)
		}
	}
}

// ImageSizeOffscreenSource makes the picture as an offscreen canvas drawn by DrawImageSizePicture.
func ImageSizeOffscreenSource(d *driver.Drawing, id uint64) driver.ImageSource {
	DrawImageSizePicture(d)
	return driver.ImageSource{Offscreen: &driver.OffscreenCanvas{ID: id, Version: 1, Size: ImageSizeOffscreen, Scale: 1, Drawing: d}}
}

// imageSizeBoxes are where the sample shows the picture's columns from left and rows from top on.
var imageSizeBoxes = []struct {
	name                  string
	x, y, w, h            float64
	left, top, cols, rows int
	tinted                bool
}{
	{name: "DrawImage", x: 4, y: 4, w: 64, h: 24, cols: 8, rows: 8},
	{name: "DrawImageFrom", x: 76, y: 4, w: 64, h: 27, left: 2, top: 4, cols: 4, rows: 3},
	{name: "DrawAtlas", x: 4, y: 36, w: 64, h: 27, left: 2, top: 4, cols: 4, rows: 3},
	{name: "tinted DrawAtlas", x: 76, y: 36, w: 64, h: 27, left: 2, top: 4, cols: 4, rows: 3, tinted: true},
	{name: "DrawTintedImageFrom", x: 4, y: 68, w: 64, h: 27, left: 2, top: 4, cols: 4, rows: 3, tinted: true},
	{name: "DrawVertices", x: 76, y: 68, w: 64, h: 27, left: 2, top: 4, cols: 4, rows: 3},
	{name: "DrawImageIn", x: 4, y: 100, w: 64, h: 56, cols: 8, rows: 8},
	{name: "DrawImageFrom at another size", x: 76, y: 100, w: 64, h: 27, left: 2, top: 4, cols: 4, rows: 3},
	{name: "DrawVertices of quads", x: 76, y: 132, w: 64, h: 27, left: 2, top: 4, cols: 4, rows: 3},
}

// DrawImageSizeSample draws src, whose 8 by 8 pixels show at 64 by 24 points, whole and in part through each op that draws images, unsmoothed over white and through paint when it is set. Its columns are 8 points wide and its rows 3 points high.
func DrawImageSizeSample(d *driver.Drawing, src driver.ImageSource, paint driver.ShaderPaint, width, height float32) {
	const tint = 0xc0ffffff
	src.Size = driver.Size{Width: 64, Height: 24}
	d.SetFillColor(driver.RGB(0xffffff)).FillRect(0, 0, width, height)
	d.SetImageSmoothing(false)
	if driver.PaintShader(paint) != nil {
		d.SetShader(paint)
	}
	part := driver.Bounds{Origin: driver.Point{X: 16, Y: 12}, Size: driver.Size{Width: 32, Height: 9}}
	at := func(x, y float32, c driver.Color) []driver.AtlasSprite {
		return []driver.AtlasSprite{{Rect: part, Transform: driver.AtlasTransform{A: 2, D: 3, TX: x, TY: y}, Color: c}}
	}
	vertex := func(x, y, u, v driver.Points) driver.CanvasVertex {
		return driver.CanvasVertex{Position: driver.Point{X: x, Y: y}, TexCoord: driver.Point{X: u, Y: v}}
	}
	quad := func(x, y, w, h, u, v, uw, vh driver.Points) []driver.CanvasVertex {
		a, b, c, e := vertex(x, y, u, v), vertex(x+w, y, u+uw, v), vertex(x+w, y+h, u+uw, v+vh), vertex(x, y+h, u, v+vh)
		return []driver.CanvasVertex{a, b, c, a, c, e}
	}
	d.DrawImage(src, 4, 4)
	d.DrawImageFrom(src, 16, 12, 32, 9, 76, 4, 64, 27)
	d.DrawAtlas(src, at(4, 36, 0))
	d.DrawAtlas(src, at(76, 36, tint))
	d.DrawTintedImageFrom(src, tint, 16, 12, 32, 9, 4, 68, 64, 27)
	d.DrawVertices(src, quad(76, 68, 64, 27, 16, 12, 32, 9))
	d.DrawImageIn(src, 4, 100, 64, 56)
	other := src
	other.Size = driver.Size{Width: 32, Height: 80}
	d.DrawImageFrom(other, 8, 40, 16, 30, 76, 100, 64, 27)
	d.SetImageSmoothing(true) // for the players that draw quads as images
	d.DrawVertices(src, append(quad(76, 132, 32, 27, 16, 12, 16, 9), quad(108, 132, 32, 27, 32, 12, 16, 9)...))
}

// CheckImageSizeSample returns the draws of the sample that show another part of the picture than they should.
func CheckImageSizeSample(img image.Image, origin driver.Point, scale float32) []string {
	at := func(x, y float64) color.RGBA {
		b := img.Bounds()
		return color.RGBAModel.Convert(img.At(b.Min.X+int((float64(origin.X)+x)*float64(scale)), b.Min.Y+int((float64(origin.Y)+y)*float64(scale)))).(color.RGBA)
	}
	var failed []string
	for _, box := range imageSizeBoxes {
		if msg := func() string {
			for row := range box.rows {
				for col := range box.cols {
					x := box.x + box.w*(float64(col)+.5)/float64(box.cols)
					y := box.y + box.h*(float64(row)+.5)/float64(box.rows)
					got := at(x, y)
					r, g := box.left+col, box.top+row
					wantR, wantG := float64(imageSizeLevel(r)), float64(imageSizeLevel(g))
					if box.tinted {
						wantR *= 192. / 255
					}
					if math.Abs(float64(got.R)-wantR) > 8 || math.Abs(float64(got.G)-wantG) > 8 {
						return fmt.Sprintf("%s: column %d, row %d of the picture at (%v, %v) shows %v, want red %.0f and green %.0f", box.name, r, g, x, y, got, wantR, wantG)
					}
				}
			}
			return ""
		}(); msg != "" {
			failed = append(failed, msg)
		}
	}
	return failed
}
