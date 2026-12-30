package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cdr2affinity/fonts"
	"cdr2affinity/scene"
)

// The grid shows every case of clipping and transparency in a labelled cell. To look at it:
//
//	PDF_GRID=/tmp/grid.pdf go test ./pdf -run TestGridFile
//
// This also writes /tmp/grid-alt.pdf, the same drawing without ClipForm and UnitForm.
//
// In each cell a blue bar lies behind the art, at y 35 to 55 of 0 to 90.
type cell struct {
	name, look string // look: what must be seen
	art        []scene.Node
	probes     []probe
}

// probe is a colour that the cell must have at a point.
type probe struct{ x, y, r, g, b float64 }

var (
	red   = scene.Color{Kind: scene.RGB, V: [4]float64{1}}
	green = scene.Color{Kind: scene.RGB, V: [4]float64{0, .6, 0}}
	blue  = scene.Color{Kind: scene.RGB, V: [4]float64{0, .2, .6}}
	gold  = scene.Color{Kind: scene.RGB, V: [4]float64{1, .8, 0}}
	black = scene.Color{Kind: scene.RGB}
	cut   = scene.Color{Kind: scene.Spot, SpotName: "CutContour", Tint: 1, V: [4]float64{0, 1, 0, 0}}
)

func solid(c scene.Color) *scene.Fill { return &scene.Fill{Color: c} }

func pen(w float64, c scene.Color) *scene.Stroke {
	return &scene.Stroke{Width: w, Color: c, NibScale: 1}
}

func shape(d scene.PathData, f *scene.Fill, s *scene.Stroke, o float64) *scene.Path {
	return &scene.Path{Data: d, Fill: f, Stroke: s, Opacity: o}
}

func group(o float64, blend string, n ...scene.Node) *scene.Group {
	return &scene.Group{Opacity: o, Blend: blend, Children: n}
}

func clipped(d scene.PathData, o float64, blend string, n ...scene.Node) *scene.Group {
	return &scene.Group{Clip: &d, Opacity: o, Blend: blend, Children: n}
}

func join(nonZero bool, l ...scene.PathData) scene.PathData {
	d := scene.PathData{NonZero: nonZero}
	for _, x := range l {
		d.Segs = append(d.Segs, x.Segs...)
	}
	return d
}

func circle(x, y, r float64) scene.PathData {
	k := r * .5523
	p := func(a, b float64) scene.Point { return scene.Point{X: x + a, Y: y + b} }
	c := func(a, b, d scene.Point) scene.Seg {
		return scene.Seg{Kind: scene.CurveTo, P: [3]scene.Point{a, b, d}}
	}
	return scene.PathData{Segs: []scene.Seg{{Kind: scene.MoveTo, P: [3]scene.Point{p(r, 0)}},
		c(p(r, k), p(k, r), p(0, r)), c(p(-k, r), p(-r, k), p(-r, 0)),
		c(p(-r, -k), p(-k, -r), p(0, -r)), c(p(k, -r), p(r, -k), p(r, 0)), {Kind: scene.Close}}}
}

// fade is a gradient from a (opacity oa) to b (opacity ob): over the width, or from the centre out.
func fade(k scene.FillKind, a, b scene.Color, oa, ob float64) *scene.Fill {
	f := &scene.Fill{Kind: k, P0: scene.Point{X: 50, Y: 45}, P1: scene.Point{X: 90, Y: 45},
		Stops: []scene.Stop{{Color: a, Opacity: oa}, {Offset: 1, Color: b, Opacity: ob}}}
	if k == scene.Linear {
		f.P0.X = 10
	}
	return f
}

func photo(alpha bool) *scene.ImageData {
	im := &scene.ImageData{W: 40, H: 35, Comps: 3, Bits: 8}
	for y := 0; y < 35; y++ {
		for x := 0; x < 40; x++ {
			im.Pix = append(im.Pix, 255, byte(y*4), 0)
			if alpha {
				a := byte(0)
				if x >= 20 {
					a = 255
				}
				im.Alpha = append(im.Alpha, a)
			}
		}
	}
	return im
}

func words(s string, size float64, f *scene.Fill, k *scene.Stroke, under bool, o float64) *scene.Text {
	return &scene.Text{M: scene.Matrix{A: 1, D: 1, E: 4, F: 33}, Opacity: o, Paras: []scene.Paragraph{{Spans: []scene.Span{{
		Text: s, Font: "Arial", Bold: true, Size: size, Fill: f, Stroke: k, Underline: under}}}}}
}

func grid() []cell {
	whole := square(10, 10, 80, 70)
	left, right := square(10, 15, 50, 40), square(40, 35, 50, 40)
	place := scene.Matrix{A: 80, D: 70, E: 10, F: 10}
	pic := func(alpha bool, o float64) *scene.Image {
		return &scene.Image{Data: photo(alpha), M: place, Opacity: o}
	}
	multiply := shape(whole, solid(gold), pen(10, green), 1)
	multiply.Blend = "Multiply"
	behind := shape(whole, solid(gold), pen(12, green), .5)
	behind.StrokeBehind = true
	arrow := &scene.Path{Data: scene.PathData{Segs: []scene.Seg{{P: [3]scene.Point{{X: 10, Y: 45}}}, {Kind: scene.LineTo, P: [3]scene.Point{{X: 75, Y: 45}}}}},
		Stroke: pen(14, red), Opacity: .5}
	arrow.Stroke.Arrows = []scene.PathData{*polygon(scene.Point{X: 60, Y: 20}, scene.Point{X: 95, Y: 45}, scene.Point{X: 60, Y: 70})}
	crop := circle(50, 45, 35)
	cropped := pic(false, .5)
	cropped.Clip = &crop
	var modes []scene.Node
	for i, m := range []string{"Multiply", "Screen", "Overlay", "Darken", "Lighten", "ColorDodge", "ColorBurn", "HardLight",
		"SoftLight", "Difference", "Exclusion", "Hue", "Saturation", "Color", "Luminosity"} {
		p := shape(square(3+float64(i%5)*19, 60-float64(i/5)*25, 16, 20), solid(scene.Color{Kind: scene.RGB, V: [4]float64{.9, .5, .2}}), nil, 1)
		p.Blend = m
		modes = append(modes, p)
	}
	back := shape(square(0, 5, 100, 80), solid(scene.Color{Kind: scene.RGB, V: [4]float64{.4, .7, .8}}), nil, 1)
	content := func() []scene.Node {
		return []scene.Node{shape(square(-10, -10, 65, 120), solid(red), nil, 1), shape(square(45, -10, 70, 120), solid(gold), nil, 1)}
	}
	cutLine := func(f *scene.Fill, o float64) *scene.Path { return shape(whole, f, pen(3, cut), o) }

	return []cell{
		{"1 Fill+outline 50%", "pink with an even light green outline, no darker inner half of the outline; bar shows through both",
			[]scene.Node{shape(whole, solid(red), pen(10, green), .5)}, []probe{{50, 20, 1, .5, .5}, {12.5, 25, .5, .8, .5}, {7.5, 25, .5, .8, .5}, {50, 45, .5, .1, .3}}},
		{"2 Fill+outline Multiply", "gold with one even green outline; bar shows darker through the gold",
			[]scene.Node{multiply}, []probe{{50, 20, 1, .8, 0}, {12.5, 25, 0, .6, 0}, {7.5, 25, 0, .6, 0}, {50, 45, 0, .16, 0}}},
		{"3 Outline behind 50%", "light gold, the outline only outside it, bar shows through",
			[]scene.Node{behind}, []probe{{50, 20, 1, .9, .5}, {13, 25, 1, .9, .5}, {7, 25, .5, .8, .5}}},
		{"4 Text 50%", "pink live text, bar shows through", []scene.Node{words("Text", 44, solid(red), nil, false, .5)}, nil},
		{"5 Text+outline+line 50%", "pink live text with an even green outline, underline not darker where it touches the letters",
			[]scene.Node{words("gyj", 50, solid(red), pen(3, green), true, .5)}, nil},
		{"6 Picture 50%", "red to orange picture, half transparent", []scene.Node{pic(false, .5)}, []probe{{50, 45, .5, .24, .3}}},
		{"7 Picture+alpha 50%", "only the right half of the picture, half transparent",
			[]scene.Node{pic(true, .5)}, []probe{{30, 45, 0, .2, .6}, {30, 20, 1, 1, 1}, {70, 45, .5, .24, .3}}},
		{"8 Group 50%", "red below gold; the red is not seen through the gold; bar shows through both",
			[]scene.Node{group(.5, "", shape(left, solid(red), nil, 1), shape(right, solid(gold), nil, 1))}, []probe{{20, 20, 1, .5, .5}, {50, 45, .5, .5, .3}, {80, 70, 1, .9, .5}}},
		{"9 Group Multiply", "red below gold, plain; both dark on the bar",
			[]scene.Node{group(1, "Multiply", shape(left, solid(red), nil, 1), shape(right, solid(gold), nil, 1))}, []probe{{20, 20, 1, 0, 0}, {50, 52, 0, .16, 0}, {80, 70, 1, .8, 0}}},
		{"10 Group 50% in group 50%", "very light red (25%)",
			[]scene.Node{group(.5, "", group(.5, "", shape(whole, solid(red), nil, 1)))}, []probe{{50, 20, 1, .75, .75}, {50, 45, .25, .15, .45}}},
		{"11 Blend modes", "15 swatches of different colours on light blue and the bar", append([]scene.Node{back}, modes...),
			[]probe{{10, 70, .36, .35, .16}, {29, 70, .94, .85, .84}, {67, 70, .4, .5, .2}}},
		{"12 Fade linear", "red at the left, gone at the right", []scene.Node{shape(whole, fade(scene.Linear, red, red, 1, 0), nil, 1)},
			[]probe{{12, 20, 1, .025, .025}, {50, 20, 1, .5, .5}, {88, 20, 1, .975, .975}}},
		{"13 Fade radial", "red in the middle, gone at the round edge", []scene.Node{shape(whole, fade(scene.Radial, red, red, 1, 0), nil, 1)},
			[]probe{{50, 25, 1, .5, .5}, {88, 45, .05, .19, .57}}},
		{"14 Fade conical", "solid red to the left, gone to the right, no rays that are darker than their neighbours",
			[]scene.Node{shape(whole, fade(scene.Conical, red, red, 1, 0), nil, 1)}, []probe{{50, 20, 1, .5, .5}, {50, 70, 1, .5, .5}}},
		{"15 Fade square", "red in the middle, gone at the edge, in squares", []scene.Node{shape(whole, fade(scene.Square, red, red, 1, 0), nil, 1)},
			[]probe{{50, 25, 1, .5, .5}, {65, 25, 1, .5, .5}, {70, 30, 1, .5, .5}}},
		{"16 Colour fade linear", "red at the left to gold, which is gone at the right", []scene.Node{shape(whole, fade(scene.Linear, red, gold, 1, 0), nil, 1)},
			[]probe{{50, 20, 1, .7, .5}}},
		{"17 Colour fade conical", "red to the left, turning to gold and gone to the right, smooth",
			[]scene.Node{shape(whole, fade(scene.Conical, red, gold, 1, 0), nil, 1)}, []probe{{50, 20, 1, .7, .5}}},
		{"18 Conical all 50%", "red to gold around the middle, all half transparent, bar shows evenly",
			[]scene.Node{shape(whole, fade(scene.Conical, red, gold, .5, .5), nil, 1)}, []probe{{50, 20, 1, .7, .5}, {88, 45, .5, .5, .3}}},
		{"19 Fade, solid outline", "the fill fades to the right, the green outline is solid all round",
			[]scene.Node{shape(whole, fade(scene.Linear, red, red, 1, 0), pen(10, green), 1)}, []probe{{50, 20, 1, .5, .5}, {92, 25, 0, .6, 0}, {87, 25, 0, .6, 0}}},
		{"20 Fade 50%, outline 50%", "as 19, but all of it half as strong",
			[]scene.Node{shape(whole, fade(scene.Linear, red, red, 1, 0), pen(10, green), .5)}, []probe{{50, 20, 1, .75, .75}, {92, 25, .5, .8, .5}, {87, 25, .5, .8, .5}}},
		{"21 Arrow 50%", "one even pink arrow, no darker part at the head", []scene.Node{arrow}, []probe{{40, 45, .5, .1, .3}, {68, 45, .5, .1, .3}, {68, 60, 1, .5, .5}}},
		{"22 Clip round", "red and gold inside a circle", []scene.Node{clipped(circle(50, 45, 40), 1, "", content()...)}, []probe{{30, 45, 1, 0, 0}, {70, 45, 1, .8, 0}, {13, 13, 1, 1, 1}}},
		{"23 Clip, 50% inside", "circle: red solid at the left, gold half transparent over it and the bar",
			[]scene.Node{clipped(circle(50, 45, 40), 1, "", content()[0], shape(square(45, -10, 70, 120), solid(gold), nil, .5))}, []probe{{30, 45, 1, 0, 0}, {50, 25, 1, .4, 0}, {75, 45, .5, .5, .3}}},
		{"24 Clip in clip", "red and gold only where circle and lower half meet",
			[]scene.Node{clipped(circle(50, 45, 40), 1, "", clipped(square(0, 0, 100, 45), 1, "", content()...))}, []probe{{30, 30, 1, 0, 0}, {30, 65, 1, 1, 1}, {8, 8, 1, 1, 1}}},
		{"25 Clip even-odd", "a ring: the hole shows paper and bar",
			[]scene.Node{clipped(join(false, circle(50, 45, 40), circle(50, 45, 20)), 1, "", content()...)}, []probe{{50, 45, 0, .2, .6}, {20, 45, 1, 0, 0}, {80, 45, 1, .8, 0}}},
		{"26 Clip non-zero", "same circles, but a full disc without a hole",
			[]scene.Node{clipped(join(true, circle(50, 45, 40), circle(50, 45, 20)), 1, "", content()...)}, []probe{{40, 45, 1, 0, 0}, {20, 45, 1, 0, 0}, {80, 45, 1, .8, 0}}},
		{"27 Clip two parts", "two separate discs, red and gold",
			[]scene.Node{clipped(join(false, circle(25, 45, 20), circle(75, 45, 20)), 1, "", content()...)}, []probe{{25, 45, 1, 0, 0}, {75, 45, 1, .8, 0}, {50, 45, 0, .2, .6}}},
		{"28 Clip empty", "only the bar", []scene.Node{clipped(scene.PathData{}, 1, "", content()...)}, []probe{{50, 45, 0, .2, .6}, {50, 20, 1, 1, 1}}},
		{"29 Clip 50% Multiply", "circle in light red and light gold, darker on the bar",
			[]scene.Node{clipped(circle(50, 45, 40), .5, "Multiply", content()...)}, []probe{{30, 25, 1, .5, .5}, {70, 25, 1, .9, .5}, {70, 45, 0, .18, .3}, {8, 8, 1, 1, 1}}},
		{"30 Clip, frame line", "circle as 22, the green line has its full width on top",
			[]scene.Node{group(1, "", clipped(circle(50, 45, 36), 1, "", content()...), shape(circle(50, 45, 36), nil, pen(10, green), 1))}, []probe{{12, 45, 0, .6, 0}, {16, 45, 0, .6, 0}, {30, 45, 1, 0, 0}}},
		{"31 Clip, frame line 50%", "as 30, all half transparent, the line is even",
			[]scene.Node{group(.5, "", clipped(circle(50, 45, 36), 1, "", content()...), shape(circle(50, 45, 36), nil, pen(10, green), 1))}, []probe{{12, 45, 0, .4, .3}, {16, 45, 0, .4, .3}, {30, 45, .5, .1, .3}}},
		{"32 Picture crop 50%", "picture in a circle, half transparent", []scene.Node{cropped}, []probe{{50, 45, .5, .24, .3}, {13, 13, 1, 1, 1}}},
		{"33 CutContour beside 50%", "pink square; solid cut line, a spot colour, no opacity",
			[]scene.Node{shape(whole, solid(red), nil, .5), cutLine(nil, 1)}, []probe{{50, 20, 1, .5, .5}}},
		{"34 CutContour, fading fill", "one object: fill fades to the right; solid cut line, a spot colour, no opacity",
			[]scene.Node{cutLine(fade(scene.Linear, red, red, 1, 0), 1)}, []probe{{50, 20, 1, .5, .5}}},
		{"35 CutContour 50%", "light fill and light line in the spot colour, a group of 50%", []scene.Node{cutLine(solid(cut), .5)}, nil},
	}
}

const cellW, cellH, columns = 116.0, 122.0, 7

// gridPage lays the cells out; at returns where the art of a cell starts.
func gridPage(cells []cell) (*scene.Document, func(i int) scene.Point) {
	rows := (len(cells) + columns - 1) / columns
	page := &scene.Page{Name: "Grid", Width: columns*cellW + 8, Height: float64(rows) * cellH}
	at := func(i int) scene.Point {
		return scene.Point{X: 12 + float64(i%columns)*cellW, Y: page.Height - float64(i/columns+1)*cellH + 6}
	}
	bars, art, labels := &scene.Layer{Name: "Bars"}, &scene.Layer{Name: "Art"}, &scene.Layer{Name: "Labels"}
	for i, c := range cells {
		p := at(i)
		bar := shape(square(p.X, p.Y+35, 100, 20), solid(blue), nil, 1)
		g := group(1, "", moved(c.art, p)...)
		g.Name = c.name
		l := words(c.name, 7.5, solid(black), nil, false, 1)
		l.M.E, l.M.F = p.X, p.Y+98
		bars.Children, art.Children, labels.Children = append(bars.Children, bar), append(art.Children, g), append(labels.Children, l)
	}
	page.Layers = []*scene.Layer{bars, art, labels}
	return &scene.Document{Title: "Transparency and clipping", Pages: []*scene.Page{page}}, at
}

func moved(l []scene.Node, by scene.Point) []scene.Node {
	pt := func(p scene.Point) scene.Point { return scene.Point{X: p.X + by.X, Y: p.Y + by.Y} }
	path := func(d scene.PathData) scene.PathData {
		d.Segs = append([]scene.Seg(nil), d.Segs...)
		for i := range d.Segs {
			for k := range d.Segs[i].P {
				d.Segs[i].P[k] = pt(d.Segs[i].P[k])
			}
		}
		return d
	}
	ptr := func(d *scene.PathData) *scene.PathData {
		if d == nil {
			return nil
		}
		n := path(*d)
		return &n
	}
	var out []scene.Node
	for _, n := range l {
		switch n := n.(type) {
		case *scene.Group:
			g := *n
			g.Clip, g.Children = ptr(n.Clip), moved(n.Children, by)
			out = append(out, &g)
		case *scene.Path:
			p := *n
			p.Data = path(n.Data)
			if n.Fill != nil {
				f := *n.Fill
				f.P0, f.P1 = pt(f.P0), pt(f.P1)
				p.Fill = &f
			}
			if n.Stroke != nil {
				s := *n.Stroke
				s.Arrows = nil
				for _, a := range n.Stroke.Arrows {
					s.Arrows = append(s.Arrows, path(a))
				}
				p.Stroke = &s
			}
			out = append(out, &p)
		case *scene.Image:
			m := *n
			m.Clip = ptr(n.Clip)
			m.M.E, m.M.F = m.M.E+by.X, m.M.F+by.Y
			out = append(out, &m)
		case *scene.Text:
			t := *n
			t.M.E, t.M.F = t.M.E+by.X, t.M.F+by.Y
			out = append(out, &t)
		}
	}
	return out
}

func writeGrid(t *testing.T, file string, fs fonts.Source) {
	t.Helper()
	doc, _ := gridPage(grid())
	var b bytes.Buffer
	if err := Write(&b, doc, fs); err != nil {
		t.Fatal(err)
	}
	inflate(t, b.Bytes())
	if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGridFile(t *testing.T) {
	file := os.Getenv("PDF_GRID")
	if file == "" {
		t.Skip("PDF_GRID is not set")
	}
	writeGrid(t, file, system(t))
	defer func() { ClipForm, UnitForm = true, true }()
	ClipForm, UnitForm = false, false
	writeGrid(t, strings.TrimSuffix(file, ".pdf")+"-alt.pdf", system(t))
	for _, c := range grid() {
		t.Logf("%s: %s", c.name, c.look)
	}
}

// TestGridLook draws the grid with poppler and compares colours.
func TestGridLook(t *testing.T) {
	tool, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("no pdftoppm")
	}
	file := filepath.Join(t.TempDir(), "grid")
	writeGrid(t, file+".pdf", nil)
	if out, err := exec.Command(tool, "-r", "144", "-png", "-singlefile", file+".pdf", file).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	f, err := os.Open(file + ".png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	checkGrid(t, img)
}

func checkGrid(t *testing.T, img image.Image) {
	cells := grid()
	doc, at := gridPage(cells)
	scale := float64(img.Bounds().Dx()) / doc.Pages[0].Width
	for i, c := range cells {
		for _, p := range c.probes {
			o := at(i)
			r, g, b, _ := img.At(int((o.X+p.x)*scale), int((doc.Pages[0].Height-o.Y-p.y)*scale)).RGBA()
			got := [3]float64{float64(r) / 65535, float64(g) / 65535, float64(b) / 65535}
			for k, want := range [3]float64{p.r, p.g, p.b} {
				if math.Abs(got[k]-want) > .035 {
					t.Errorf("%s at %v,%v: got %.2f, want %v (%s)", c.name, p.x, p.y, got, fmt.Sprint([]float64{p.r, p.g, p.b}), c.look)
					break
				}
			}
		}
	}
}
