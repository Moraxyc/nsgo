package driver

import "testing"

func TestDrawingInColor(t *testing.T) {
	red, green, gray, white := RGB(0xff0000), RGB(0x00ff00), RGB(0x808080), RGB(0xffffff)
	gradient := func(a, b Color) *CanvasGradient {
		return &CanvasGradient{X1: 10, Stops: []GradientStop{{Color: a}, {Color: b, Offset: 1}}}
	}
	for _, c := range []struct {
		name string
		d    *Drawing
		want bool
	}{
		{"nil", nil, false},
		{"empty", NewDrawing(nil), false},
		{"one color", NewDrawing(nil).SetFillColor(red).FillRect(0, 0, 9, 9).SetStrokeColor(red).StrokeRect(0, 0, 9, 9), false},
		{"one color at two alphas", NewDrawing(nil).SetFillColor(red).FillRect(0, 0, 9, 9).SetFillColor(red.WithAlpha(.5)).FillRect(0, 0, 9, 9), false},
		{"grays", NewDrawing(nil).SetFillColor(gray).FillRect(0, 0, 9, 9).SetFillColor(white).FillRect(0, 0, 9, 9), false},
		{"fill and stroke", NewDrawing(nil).SetFillColor(red).FillRect(0, 0, 9, 9).SetStrokeColor(green).StrokeRect(0, 0, 9, 9), true},
		{"a color and a gray", NewDrawing(nil).SetFillColor(red).FillRect(0, 0, 9, 9).SetFillColor(white).FillRect(0, 0, 9, 9), true},
		{"gradient", NewDrawing(nil).SetFillGradient(gradient(red, green)).FillRect(0, 0, 9, 9), true},
		{"gray gradient", NewDrawing(nil).SetFillGradient(gradient(gray, white)).FillRect(0, 0, 9, 9), false},
		{"image", NewDrawing(nil).SetFillColor(red).FillRect(0, 0, 9, 9).SetFillColor(green).DrawImage(ImageSource{Data: []byte("p")}, 0, 0), false},
	} {
		if got := DrawingInColor(c.d); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
