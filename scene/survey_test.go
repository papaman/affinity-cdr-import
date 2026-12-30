package scene

import (
	"math"
	"reflect"
	"testing"
)

func spot(name string) Color { return Color{Kind: Spot, SpotName: name, Tint: 1} }

func seg(k SegKind, p ...Point) (s Seg) {
	s.Kind = k
	copy(s.P[:], p)
	return
}

// square has sides of 10 points.
var square = PathData{Segs: []Seg{seg(MoveTo, Point{0, 0}), seg(LineTo, Point{10, 0}), seg(LineTo, Point{10, 10}), seg(LineTo, Point{0, 10}), seg(Close)}}

func TestSurvey(t *testing.T) {
	cut, red, white := spot("CutContour"), spot("My Red"), spot("RDG_WHITE")
	line := &Path{Data: square, Stroke: &Stroke{Color: cut}}
	stencil := &ImageData{Mask: true, MaskColor: white}
	doc := &Document{Pages: []*Page{
		{Layers: []*Layer{
			{Children: []Node{
				line,
				&Group{Clip: &square, Children: []Node{line, &Group{Children: []Node{line}}}},
				&Path{Data: square, Stroke: &Stroke{Color: Color{V: [4]float64{0, 1}}}, Fill: &Fill{Color: Color{Kind: RGB}}}, // plain colours
				&Path{Data: square, Fill: &Fill{Kind: Linear, Color: white, Stops: []Stop{{Color: red}, {Color: red}, {Color: cut}}}},
				&Path{Data: square, Fill: &Fill{Kind: Bitmap, Color: red, Image: stencil}},
				&Path{Stroke: &Stroke{Color: cut}}, // nothing to draw
				&Image{Data: stencil}, &Image{Data: stencil}, &Image{Data: &ImageData{MaskColor: white}}, &Image{},
			}},
		}},
		{Layers: []*Layer{
			{Hidden: true, Children: []Node{&Path{Data: square, Fill: &Fill{Color: cut}, Stroke: &Stroke{Color: cut}}}},
			{NoPrint: true, Children: []Node{&Text{Paras: []Paragraph{
				{Spans: []Span{{Text: "a", Fill: &Fill{Color: red}, Stroke: &Stroke{Color: cut}}, {Text: "b", Fill: &Fill{Color: red}}}},
				{Spans: []Span{{Text: " ", Fill: &Fill{Color: white}}}}}}}},
		}},
	}}
	want := []SpotUse{
		{Name: "CutContour", Outlines: 5, Fills: 2, Hidden: 2, Length: 160, Cut: true},
		{Name: "My Red", Fills: 2, Hidden: 1},
		{Name: "RDG_WHITE", Fills: 3},
	}
	for range 5 {
		Survey(doc)
		if !reflect.DeepEqual(doc.Report.Spots, want) {
			t.Fatalf("got  %+v\nwant %+v", doc.Report.Spots, want)
		}
	}
	doc.Report.AddLength(cut, 5)
	doc.Report.AddLength(Color{SpotName: "CutContour"}, 5)
	if doc.Report.Spots[0].Length != 165 {
		t.Error(doc.Report.Spots[0].Length)
	}
}

func TestLength(t *testing.T) {
	const k = 0.5522847498
	circle := func(r float64) PathData {
		p := func(x, y float64) Point { return Point{x * r, y * r} }
		return PathData{Segs: []Seg{seg(MoveTo, p(1, 0)), seg(CurveTo, p(1, k), p(k, 1), p(0, 1)), seg(CurveTo, p(-k, 1), p(-1, k), p(-1, 0)),
			seg(CurveTo, p(-1, -k), p(-k, -1), p(0, -1)), seg(CurveTo, p(k, -1), p(1, -k), p(1, 0)), seg(Close)}}
	}
	for _, r := range []float64{0.1, 10, 1e5} {
		d := circle(r)
		if l := d.Length(); math.Abs(l/(2*math.Pi*r)-1) > 5e-4 {
			t.Errorf("circle %v: %v", r, l)
		}
	}
	nan := math.NaN()
	for _, c := range []struct {
		segs []Seg
		want float64
	}{
		{nil, 0},
		{[]Seg{seg(MoveTo, Point{0, 0}), seg(LineTo, Point{3, 4}), seg(MoveTo, Point{100, 100}), seg(LineTo, Point{100, 101})}, 6}, // jumps do not count
		{[]Seg{seg(MoveTo, Point{0, 0}), seg(CurveTo, Point{20, 0}, Point{20, 0}, Point{0, 0})}, 30},                               // out and back
		{[]Seg{seg(LineTo, Point{50, 50}), seg(LineTo, Point{50, 51})}, 1},                                                         // no start
		{[]Seg{seg(MoveTo, Point{0, 0}), seg(LineTo, Point{nan, 0}), seg(LineTo, Point{1, 0}), seg(LineTo, Point{3, 0})}, 2},
	} {
		d := PathData{Segs: c.segs}
		if l := d.Length(); math.Abs(l-c.want) > 0.01 {
			t.Errorf("%v: %v, want %v", c.segs, l, c.want)
		}
	}
}

func TestCutNames(t *testing.T) {
	for _, s := range []string{"CutContour", "CutContour2", "cut contour 10", "CUT_CONTOUR", "CutContourHalf", "CutContourCut1", "ThruCut", "Thru-cut",
		"Through-cut", "KissCut", "Kiss Cut 2", "PerfCutContour", "Dieline", "Die line", "Die cut", "Crease", "Score", "Cut", "Half-Cut", "Route", "Drill"} {
		if !IsCutName(s) {
			t.Error(s, "is a cutting line")
		}
	}
	for _, s := range []string{"", "2", "Cutty Blue", "Uncut", "Cut Grass Green", "Haircut", "Scoreboard Red", "Creased Linen", "Perfect Pink", "Drill Green",
		"PANTONE 185 C", "RDG_WHITE", "Contour Gold", "Diesel", "Regmark", "Spot 12"} {
		if IsCutName(s) {
			t.Error(s, "is no cutting line")
		}
	}
}

func TestOddCutContour(t *testing.T) {
	for _, s := range []string{"Cut Contour", "cutcontour", "CUTCONTOUR", "Cutcontour", "CutContour ", " CutContour", "Cut-Contour", "cut_contour 2", "Cut\u00a0Contour"} {
		if !OddCutContour(s) {
			t.Errorf("%q is not CutContour", s)
		}
	}
	for _, s := range []string{"CutContour", "CutContour2", "CutContour 2", "CutContourHalf", "Kiss Cut", "Gold", ""} {
		if OddCutContour(s) {
			t.Errorf("%q is fine", s)
		}
	}
}
