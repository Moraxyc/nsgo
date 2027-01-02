package core

import (
	"fmt"
	"image"
	"testing"
	"time"
)

func benchTreeChecked(b *testing.B, size Size, checkCommits bool, app func(cx *Scope) Node) *Tree {
	b.Helper()
	root := NewRoot(RootOptions{
		CheckCommits: checkCommits,
		Post:         func(func()) {},
		Clock:        NewManualClock(time.Unix(0, 0)),
		RequestFrame: func() {},
	})
	b.Cleanup(root.Dispose)
	tree := NewTree(root, ApproxTextEngine{})
	tree.Resize(size, Geometry{})
	tree.Mount(app)
	tree.Commit()
	return tree
}

// BenchmarkCommitImageSpriteTick benchmarks a high-frequency core.Image
// StyleFunc tick (sprite-sheet frame clip animation shifting Left: Pct(...)).
func BenchmarkCommitImageSpriteTick(b *testing.B) {
	var frame *Signal[int]
	sprite := image.NewRGBA(image.Rect(0, 0, 256, 32))
	src := ImageSource{Pixels: sprite, Frozen: true, Size: Size{Width: 256, Height: 32}}
	tree := benchTreeChecked(b, Size{Width: 400, Height: 300}, false, func(cx *Scope) Node {
		frame = NewSignal(cx, 0)
		return View{
			Style: Style{Width: Pt(32), Height: Pt(32), Overflow: Hidden},
			Children: []Node{
				Image{
					Source: src,
					Style:  Style{Position: Absolute, Top: Pt(0), Width: Pt(256), Height: Pt(32)},
					StyleFunc: func() Style {
						return Style{Left: Pct(-float32(frame.Get()%8) * 100)}
					},
				},
			},
		}
	})
	commitEach(b, tree, func(i int) { frame.Set(i + 1) })
}

// BenchmarkCommitImageSourceTick benchmarks a high-frequency core.Image
// SourceFunc tick bumping ImageSource.Version (as video / canvas frame ticks do).
func BenchmarkCommitImageSourceTick(b *testing.B) {
	var ver *Signal[uint64]
	pix := image.NewRGBA(image.Rect(0, 0, 16, 16))
	tree := benchTreeChecked(b, Size{Width: 400, Height: 300}, false, func(cx *Scope) Node {
		ver = NewSignal(cx, uint64(1))
		return View{
			Style: Style{Width: Pt(160), Height: Pt(120)},
			Children: []Node{
				Image{
					Style: Style{Width: Pt(160), Height: Pt(120)},
					SourceFunc: func() ImageSource {
						return ImageSource{
							Pixels:  pix,
							Frozen:  true,
							Version: ver.Get(),
							Size:    Size{Width: 160, Height: 120},
						}
					},
				},
			},
		}
	})
	commitEach(b, tree, func(i int) { ver.Set(uint64(i + 2)) })
}

// BenchmarkCommitIncrementalTree400 benchmarks incremental commits on a ~400-node
// mixed UI tree (View, Text, Image, Scroll, Canvas) updating a small subset of nodes.
func BenchmarkCommitIncrementalTree400(b *testing.B) {
	iconPix := image.NewRGBA(image.Rect(0, 0, 16, 16))
	iconSrc := ImageSource{Pixels: iconPix, Frozen: true, Size: Size{Width: 16, Height: 16}}

	buildTree := func(b *testing.B) (*Tree, *Scope, *Signal[int], *Signal[int], *Signal[uint64], *Signal[int]) {
		var root *Scope
		var textTick, styleTick, canvasTick *Signal[int]
		var imgVer *Signal[uint64]
		tree := benchTreeChecked(b, Size{Width: 960, Height: 720}, false, func(cx *Scope) Node {
			root = cx
			textTick = NewSignal(cx, 0)
			styleTick = NewSignal(cx, 0)
			imgVer = NewSignal(cx, uint64(1))
			canvasTick = NewSignal(cx, 0)

			// 80 rows * 5 nodes/row ~= 400 nodes across View, Text, Image, Canvas inside Scroll.
			rows := make([]Node, 80)
			for i := range rows {
				idx := i
				var label Node
				if idx < 4 {
					label = Text{
						ContentFunc: func() string { return fmt.Sprintf("item %d (%d)", idx, textTick.Get()) },
						Style:       Style{FontSize: 13},
					}
				} else {
					label = Text{Content: fmt.Sprintf("item %d", idx), Style: Style{FontSize: 13}}
				}
				var badge Node
				if idx < 2 {
					badge = View{
						Style: Style{Width: Pt(14), Height: Pt(14), CornerRadius: 4},
						StyleFunc: func() Style {
							return Style{Background: RGB(uint32(0x224466 + (styleTick.Get()+idx)%64))}
						},
					}
				} else {
					badge = View{Style: Style{Width: Pt(14), Height: Pt(14), CornerRadius: 4, Background: RGB(0x224466)}}
				}
				var thumb Node
				if idx == 0 {
					thumb = Image{
						Style: Style{Width: Pt(16), Height: Pt(16)},
						SourceFunc: func() ImageSource {
							return ImageSource{Pixels: iconPix, Frozen: true, Version: imgVer.Get(), Size: Size{Width: 16, Height: 16}}
						},
					}
				} else {
					thumb = Image{Source: iconSrc, Style: Style{Width: Pt(16), Height: Pt(16)}}
				}
				var spark Node
				if idx == 0 {
					spark = Canvas{
						Style: Style{Width: Pt(40), Height: Pt(16)},
						Draw: func(d *Drawing, sz Size) {
							v := float32(canvasTick.Get()%12 + 2)
							d.SetFillColor(RGB(0x3366ff)).FillRect(0, float32(sz.Height)-v, float32(sz.Width), v)
						},
					}
				} else {
					spark = Canvas{
						Style: Style{Width: Pt(40), Height: Pt(16)},
						Draw: func(d *Drawing, sz Size) {
							d.SetFillColor(RGB(0x8899aa)).FillRect(0, 0, float32(sz.Width), float32(sz.Height))
						},
					}
				}
				rows[i] = View{
					Style:    Style{Direction: Row, AlignItems: AlignCenter, Height: Pt(28), Padding: All(4), Gap: 8},
					Children: []Node{badge, thumb, label, spark},
				}
			}
			return Scroll{
				Style:    Style{FlexGrow: 1},
				Children: rows,
			}
		})
		return tree, root, textTick, styleTick, imgVer, canvasTick
	}

	b.Run("Mixed8Nodes", func(b *testing.B) {
		tree, root, textTick, styleTick, imgVer, canvasTick := buildTree(b)
		commitEach(b, tree, func(i int) {
			root.Batch(func() {
				textTick.Set(i + 1)
				styleTick.Set(i + 1)
				imgVer.Set(uint64(i + 2))
				canvasTick.Set(i + 1)
			})
		})
	})

	b.Run("SingleStyleNode", func(b *testing.B) {
		tree, _, _, styleTick, _, _ := buildTree(b)
		commitEach(b, tree, func(i int) {
			styleTick.Set(i + 1)
		})
	})

	b.Run("SingleImageNode", func(b *testing.B) {
		tree, _, _, _, imgVer, _ := buildTree(b)
		commitEach(b, tree, func(i int) {
			imgVer.Set(uint64(i + 2))
		})
	})
}

// BenchmarkCommitCleanSubtreeEmitParts benchmarks emitParts on clean nodes
// across mixed kinds (View, Text, Image, Scroll, Canvas) when a sibling header
// changes height by 1px, shifting child frames without modifying their own parts.
func BenchmarkCommitCleanSubtreeEmitParts(b *testing.B) {
	var spacerH *Signal[Points]
	iconPix := image.NewRGBA(image.Rect(0, 0, 16, 16))
	iconSrc := ImageSource{Pixels: iconPix, Frozen: true, Size: Size{Width: 16, Height: 16}}

	tree := benchTreeChecked(b, Size{Width: 800, Height: 2400}, false, func(cx *Scope) Node {
		spacerH = NewSignal(cx, Points(10))
		kids := make([]Node, 0, 101)
		kids = append(kids, View{
			StyleFunc: func() Style { return Style{Height: Pt(spacerH.Get())} },
		})
		for i := range 20 {
			kids = append(kids,
				View{Style: Style{Height: Pt(16), Background: RGB(0x223344), CornerRadius: 4}},
				Text{Content: fmt.Sprintf("clean text %d", i), Style: Style{Height: Pt(16), FontSize: 12}},
				Image{Source: iconSrc, Style: Style{Width: Pt(16), Height: Pt(16)}},
				Scroll{Style: Style{Height: Pt(16)}, Children: []Node{
					View{Style: Style{Height: Pt(32)}},
				}},
				Canvas{
					Style: Style{Width: Pt(32), Height: Pt(16)},
					Draw: func(d *Drawing, sz Size) {
						d.SetFillColor(RGB(0x445566)).FillRect(0, 0, float32(sz.Width), float32(sz.Height))
					},
				},
			)
		}
		return View{Style: Style{Width: Pt(800)}, Children: kids}
	})

	commitEach(b, tree, func(i int) {
		spacerH.Set(Points(10 + (i % 2)))
	})
}

// BenchmarkCommitCheckCommit300 benchmarks commit with CheckCommits enabled
// (as nsgotest / -tags nsgocheck runs) on a 300-node mixed tree.
func BenchmarkCommitCheckCommit300(b *testing.B) {
	iconPix := image.NewRGBA(image.Rect(0, 0, 16, 16))
	iconSrc := ImageSource{Pixels: iconPix, Frozen: true, Size: Size{Width: 16, Height: 16}}

	for _, layoutChange := range []bool{false, true} {
		name := "NoLayout"
		if layoutChange {
			name = "WithLayout"
		}
		b.Run(name, func(b *testing.B) {
			var tick *Signal[int]
			tree := benchTreeChecked(b, Size{Width: 800, Height: 1200}, true, func(cx *Scope) Node {
				tick = NewSignal(cx, 0)
				rows := make([]Node, 60)
				for i := range rows {
					var first Node
					if i == 0 {
						if layoutChange {
							first = View{
								StyleFunc: func() Style {
									return Style{Width: Pt(Points(20 + tick.Get()%10)), Height: Pt(20), Background: RGB(0x3366ff)}
								},
							}
						} else {
							first = View{
								Style: Style{Width: Pt(20), Height: Pt(20)},
								StyleFunc: func() Style {
									return Style{Background: RGB(uint32(0x336600 + tick.Get()%256))}
								},
							}
						}
					} else {
						first = View{Style: Style{Width: Pt(20), Height: Pt(20), Background: RGB(0x3366ff)}}
					}
					rows[i] = View{
						Style: Style{Direction: Row, Height: Pt(24), Padding: All(2), Gap: 6},
						Children: []Node{
							first,
							Image{Source: iconSrc, Style: Style{Width: Pt(16), Height: Pt(16)}},
							Text{Content: fmt.Sprintf("row %d", i), Style: Style{FontSize: 13}},
							Canvas{
								Style: Style{Width: Pt(24), Height: Pt(16)},
								Draw: func(d *Drawing, sz Size) {
									d.SetFillColor(RGB(0x556677)).FillRect(0, 0, float32(sz.Width), float32(sz.Height))
								},
							},
						},
					}
				}
				return Scroll{Style: Style{FlexGrow: 1}, Children: rows}
			})
			commitEach(b, tree, func(i int) { tick.Set(i + 1) })
		})
	}
}

// BenchmarkCommitGradientEffectsTree200 benchmarks steady-state updates on a
// 200-card tree where cards share Oklab gradients, box shadows, and conditional
// StyleFuncs.
func BenchmarkCommitGradientEffectsTree200(b *testing.B) {
	var selected *Signal[int]
	var pulse *Signal[int]
	cardGrad := LinearGradient(135, ColorAccent.WithAlpha(0.14), Transparent)
	cardShadow := []BoxShadow{{Offset: Point{Y: 2}, Blur: 8, Color: RGBA(0, 0.12)}}
	tree := benchTreeChecked(b, Size{Width: 800, Height: 1200}, false, func(cx *Scope) Node {
		selected = NewSignal(cx, 0)
		pulse = NewSignal(cx, 0)
		cards := make([]Node, 200)
		for i := range cards {
			idx := i
			cards[i] = View{
				Style: Style{
					Height:       Pt(40),
					CornerRadius: 8,
					Gradients:    []Gradient{cardGrad},
					Shadows:      cardShadow,
					Padding:      All(8),
				},
				StyleFunc: func() Style {
					if selected.Get() == idx {
						return Style{BorderWidth: 1, BorderColor: ColorAccent}
					}
					if idx < 20 && pulse.Get()&1 == 1 {
						return Style{Opacity: Alpha(0.95)}
					}
					return Style{}
				},
				Children: []Node{
					Text{Content: fmt.Sprintf("card %d", idx), Style: Style{FontSize: 13}},
				},
			}
		}
		return Scroll{Style: Style{FlexGrow: 1}, Children: cards}
	})
	commitEach(b, tree, func(i int) {
		selected.Set(i % 20)
		pulse.Set(i)
	})
}

// BenchmarkTreeCommit300MountedRowsIdle benchmarks CheckCommits commits on a
// 300-row Each-mounted tree (with collapsed/hidden detail subtrees) when a
// non-layout visual signal updates (e.g. cursor/status indicator tick).
func BenchmarkTreeCommit300MountedRowsIdle(b *testing.B) {
	type toolRow struct {
		id    int
		title string
		meta  string
	}
	items := make([]toolRow, 300)
	for i := range items {
		items[i] = toolRow{
			id:    i,
			title: fmt.Sprintf("tool_call_%03d: read_file(path=\"src/module_%02d.go\")", i, i%25),
			meta:  fmt.Sprintf("%d ms", 10+i%90),
		}
	}
	var pulse *Signal[int]
	tree := benchTreeChecked(b, Size{Width: 900, Height: 700}, true, func(cx *Scope) Node {
		pulse = NewSignal(cx, 0)
		return View{
			Style: Style{FlexGrow: 1},
			Children: []Node{
				View{
					Style: Style{Direction: Row, Height: Pt(24), Padding: All(4), Gap: 8},
					Children: []Node{
						View{
							Style: Style{Width: Pt(8), Height: Pt(8), CornerRadius: 4},
							StyleFunc: func() Style {
								return Style{Background: RGB(uint32(0x22aa44 + pulse.Get()%32))}
							},
						},
						Text{Content: "Streaming session active", Style: Style{FontSize: 12}},
					},
				},
				Scroll{
					Style: Style{FlexGrow: 1},
					Children: []Node{
						Each(func() []toolRow { return items }, func(r toolRow) any { return r.id }, func(cx *Scope, item func() toolRow, _ func() int) Node {
							r := item()
							return View{
								Style: Style{Padding: All(4), Gap: 2},
								Children: []Node{
									View{
										Style: Style{Direction: Row, Height: Pt(22), Gap: 8, AlignItems: AlignCenter},
										Children: []Node{
											View{Style: Style{Width: Pt(6), Height: Pt(6), CornerRadius: 3, Background: RGB(0x44aa66)}},
											Text{Content: r.title, Style: Style{FontSize: 12, FlexGrow: 1}},
											Text{Content: r.meta, Style: Style{FontSize: 11, Color: RGB(0x888888)}},
										},
									},
									View{
										Style: Style{Display: DisplayNone},
										Children: []Node{
											Text{Content: "collapsed detail output", Style: Style{FontSize: 11}},
										},
									},
								},
							}
						}),
					},
				},
			},
		}
	})
	commitEach(b, tree, func(i int) { pulse.Set(i + 1) })
}

// BenchmarkTreeCommit300MountedRowsStreaming benchmarks CheckCommits commits on
// a 300-row Each-mounted tree during live streaming updates to the active tail
// row (both fixed-height text updates and layout-changing text growth).
func BenchmarkTreeCommit300MountedRowsStreaming(b *testing.B) {
	type toolRow struct {
		id    int
		title string
		meta  string
	}
	items := make([]toolRow, 300)
	for i := range items {
		items[i] = toolRow{
			id:    i,
			title: fmt.Sprintf("tool_call_%03d: inspect_package(pkg=\"core/sub_%02d\")", i, i%20),
			meta:  fmt.Sprintf("%d ms", 12+i%80),
		}
	}
	for _, growLayout := range []bool{false, true} {
		name := "SameHeight"
		if growLayout {
			name = "WithLayout"
		}
		b.Run(name, func(b *testing.B) {
			var chunk *Signal[int]
			tree := benchTreeChecked(b, Size{Width: 900, Height: 700}, true, func(cx *Scope) Node {
				chunk = NewSignal(cx, 0)
				return Scroll{
					Style: Style{FlexGrow: 1},
					Children: []Node{
						Each(func() []toolRow { return items }, func(r toolRow) any { return r.id }, func(cx *Scope, item func() toolRow, _ func() int) Node {
							r := item()
							return View{
								Style: Style{Direction: Row, Height: Pt(24), Padding: All(4), Gap: 8, AlignItems: AlignCenter},
								Children: []Node{
									View{Style: Style{Width: Pt(6), Height: Pt(6), CornerRadius: 3, Background: RGB(0x44aa66)}},
									Text{Content: r.title, Style: Style{FontSize: 12, FlexGrow: 1}},
									Text{Content: r.meta, Style: Style{FontSize: 11, Color: RGB(0x888888)}},
								},
							}
						}),
						View{
							Style: Style{Padding: All(8)},
							Children: []Node{
								Text{
									ContentFunc: func() string {
										n := chunk.Get()
										if growLayout {
											if n%2 == 0 {
												return fmt.Sprintf("streaming line %d", n)
											}
											return fmt.Sprintf("streaming line %d\nsecond line of streamed output %d", n, n)
										}
										return fmt.Sprintf("streaming token %05d", n)
									},
									Style: Style{FontSize: 13},
								},
							},
						},
					},
				}
			})
			commitEach(b, tree, func(i int) { chunk.Set(i + 1) })
		})
	}
}

// BenchmarkMountCommitDiffSpans benchmarks mounting and committing a 200-line
// syntax-highlighted selectable diff view (6 styled spans per line), directly
// exercising spanNode allocation/style sharing and ViewProps interning.
func BenchmarkMountCommitDiffSpans(b *testing.B) {
	kwStyle := Style{Color: RGB(0xc678dd), FontWeight: FontWeightSemibold}
	fnStyle := Style{Color: RGB(0x61afef)}
	strStyle := Style{Color: RGB(0x98c379)}
	punctStyle := Style{Color: RGB(0xabb2bf)}
	rowStyle := Style{Direction: Row, Height: Pt(20), Padding: Symmetric(0, 8), Gap: 8}
	gutterStyle := Style{Width: Pt(36), FontSize: 12, Color: RGB(0x636d83)}
	codeStyle := Style{FontSize: 12, FlexGrow: 1}
	makeSpans := func(i int) []Span {
		return []Span{
			{Content: "func ", Style: kwStyle},
			{Content: fmt.Sprintf("handleLine%d", i), Style: fnStyle},
			{Content: "(", Style: punctStyle},
			{Content: fmt.Sprintf(`"path/to/file_%02d.go"`, i%20), Style: strStyle},
			{Content: ") ", Style: punctStyle},
			{Content: "error", Style: kwStyle},
		}
	}
	b.ReportAllocs()
	for range b.N {
		root := NewRoot(RootOptions{Post: func(func()) {}, Clock: NewManualClock(time.Unix(0, 0)), RequestFrame: func() {}})
		tree := NewTree(root, ApproxTextEngine{})
		tree.Resize(Size{Width: 960, Height: 720}, Geometry{})
		tree.Mount(func(*Scope) Node {
			rows := make([]Node, 200)
			for i := range rows {
				rows[i] = View{
					Style: rowStyle,
					Children: []Node{
						Text{Content: fmt.Sprintf("%4d", i+1), Style: gutterStyle, Selectable: SelectableOff},
						Text{Spans: makeSpans(i), Style: codeStyle, Selectable: SelectableOn},
					},
				}
			}
			return Scroll{Style: Style{FlexGrow: 1}, Children: rows}
		})
		tree.Commit()
		root.Dispose()
	}
}
