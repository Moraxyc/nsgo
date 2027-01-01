package canvastest

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The atlas-as-one sample's size in points.
const AtlasAsOneWidth, AtlasAsOneHeight = 200, 120

const atlasCellWidth, atlasCellHeight = 40, 20

// atlasOperators are those that clear the canvas around what is drawn. mix is a channel of the drawing s over the background b, whose alphas are sa and ba.
var atlasOperators = []struct {
	op  driver.CompositeOp
	mix func(s, sa, b, ba float64) float64
}{
	{driver.CompositeCopy, func(s, sa, b, ba float64) float64 { return s }},
	{driver.CompositeSourceIn, func(s, sa, b, ba float64) float64 { return s * ba }},
	{driver.CompositeSourceOut, func(s, sa, b, ba float64) float64 { return s * (1 - ba) }},
	{driver.CompositeDestinationIn, func(s, sa, b, ba float64) float64 { return b * sa }},
	{driver.CompositeDestinationAtop, func(s, sa, b, ba float64) float64 { return b*sa + s*(1-ba) }},
}

// atlasRows are the sample's rows: two sprites apart or over each other, upright and turned, whole and faded.
var atlasRows = []struct {
	name         string
	over, turned bool
	alpha        float32
}{
	{"apart", false, false, 1},
	{"over each other", true, false, 1},
	{"apart, faded", false, false, .75},
	{"over each other, faded", true, false, .75},
	{"apart, turned and faded", false, true, .75},
	{"over each other, turned and faded", true, true, .75},
}

// The colors of the sample's picture, its background and the tint of each second sprite.
var atlasPicture, atlasBackground, atlasTint = driver.RGB(0xe62828), driver.RGBA(0x2040e0, .6), driver.RGBA(0x80ffff, .6)

const atlasSide = 16

// AtlasAsOneSource makes the sample's picture, of one color, as a pixel buffer or an ETC2 texture.
func AtlasAsOneSource(compressed bool) driver.ImageSource {
	r, g, b, _ := atlasPicture.Components()
	c := color.RGBA{uint8(math.Round(float64(r) * 255)), uint8(math.Round(float64(g) * 255)), uint8(math.Round(float64(b) * 255)), 255}
	if compressed {
		five := func(v uint8) byte { return byte(math.Round(float64(v-2)*31/255)) << 3 }
		var data []byte
		for range atlasSide * atlasSide / 16 {
			data = append(data, five(c.R), five(c.G), five(c.B), 2, 0, 0, 0, 0)
		}
		return driver.ImageSource{Compressed: &driver.CompressedImage{Format: driver.CompressedETC2RGB8Unorm, Width: atlasSide, Height: atlasSide, Data: data, Premultiplied: true}}
	}
	img := image.NewRGBA(image.Rect(0, 0, atlasSide, atlasSide))
	for i := range atlasSide * atlasSide {
		img.SetRGBA(i%atlasSide, i/atlasSide, c)
	}
	return driver.ImageSource{Pixels: img, Version: 1}
}

// AtlasAsOneOffscreen is the size in points of an offscreen image of the picture, which DrawAtlasAsOnePicture draws.
var AtlasAsOneOffscreen = driver.Size{Width: atlasSide, Height: atlasSide}

// DrawAtlasAsOnePicture draws the picture as a fill.
func DrawAtlasAsOnePicture(d *driver.Drawing) {
	d.SetFillColor(atlasPicture).FillRect(0, 0, atlasSide, atlasSide)
}

// DrawAtlasAsOneSample draws atlases of two sprites of src with each operator that clears around what is drawn, a column for each, in a clip of their own over a translucent background: together the sprites meet the canvas once.
func DrawAtlasAsOneSample(d *driver.Drawing, src driver.ImageSource) {
	tile := driver.Bounds{Size: driver.Size{Width: 12, Height: 12}}
	for i, row := range atlasRows {
		for j, o := range atlasOperators {
			x, y := float32(j*atlasCellWidth), float32(i*atlasCellHeight)
			sprites := []driver.AtlasSprite{
				{Rect: tile, Transform: driver.AtlasTransform{A: 1, D: 1, TX: x + 4, TY: y + 4}},
				{Rect: tile, Transform: driver.AtlasTransform{A: 1, D: 1, TX: x + 24, TY: y + 4}, Color: atlasTint},
			}
			if row.over {
				sprites[1].Transform.TX = x + 10
			}
			if row.turned {
				for k := range sprites {
					t := &sprites[k].Transform
					*t = driver.AtlasTransform{B: 1, C: -1, TX: t.TX + 12, TY: t.TY}
				}
			}
			d.Save().BeginPath().Rect(x, y, atlasCellWidth, atlasCellHeight).Clip().SetFillColor(atlasBackground).FillRect(x, y, atlasCellWidth, atlasCellHeight)
			d.SetAlpha(row.alpha).SetComposite(o.op).DrawAtlas(src, sprites).Restore()
		}
	}
}

// CheckAtlasAsOneSample returns the parts of the sample, shown over white from origin on, that are not what the operators make of the two sprites drawn as one.
func CheckAtlasAsOneSample(img image.Image, origin driver.Point, scale float32) (failures []string) {
	type premultiplied [4]float64
	of := func(c driver.Color) premultiplied {
		r, g, b, a := c.Components()
		return premultiplied{float64(r) * float64(a), float64(g) * float64(a), float64(b) * float64(a), float64(a)}
	}
	over := func(s, b premultiplied) (out premultiplied) {
		for i := range out {
			out[i] = s[i] + b[i]*(1-s[3])
		}
		return out
	}
	for i, row := range atlasRows {
		first, second := of(atlasPicture), of(atlasPicture)
		tint := of(atlasTint)
		tr, tg, tb, _ := atlasTint.Components()
		for ch, t := range [4]float64{tr, tg, tb, 1} {
			first[ch] *= float64(row.alpha)
			second[ch] *= t * tint[3] * float64(row.alpha)
		}
		spots := []struct {
			name  string
			x     float32
			drawn premultiplied
		}{{"the first sprite", 7, first}, {"beside the sprites", 20, premultiplied{}}, {"the second sprite", 30, second}}
		if row.over {
			spots[1].name, spots[1].x, spots[1].drawn = "both sprites", 13, over(second, first)
			spots[2].x = 19
			spots = append(spots, struct {
				name  string
				x     float32
				drawn premultiplied
			}{"beside the sprites", 30, premultiplied{}})
		}
		for j, o := range atlasOperators {
			back := of(atlasBackground)
			for _, spot := range spots {
				var want premultiplied
				for ch := range want {
					want[ch] = o.mix(spot.drawn[ch], spot.drawn[3], back[ch], back[3])
				}
				want = over(want, premultiplied{1, 1, 1, 1})
				x := (float32(origin.X) + float32(j*atlasCellWidth) + spot.x) * scale
				y := (float32(origin.Y) + float32(i*atlasCellHeight) + atlasCellHeight/2) * scale
				got := color.RGBAModel.Convert(img.At(int(x), int(y))).(color.RGBA)
				// A window's colors go through the profile of its display, which moved them by up to 9.
				for ch, v := range [3]uint8{got.R, got.G, got.B} {
					if math.Abs(float64(v)-255*want[ch]) > 12 {
						failures = append(failures, fmt.Sprintf("%s, %s: %s is %v, want %.0f %.0f %.0f", row.name, o.op.Name(), spot.name, got, 255*want[0], 255*want[1], 255*want[2]))
						break
					}
				}
			}
		}
	}
	return failures
}
