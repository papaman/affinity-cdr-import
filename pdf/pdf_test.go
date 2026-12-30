package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"math"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"cdr2affinity/fonts"
	"cdr2affinity/scene"
)

func TestNumbers(t *testing.T) {
	for v, want := range map[float64]string{0: "0", -0.0001: "0", .5: ".5", -.25: "-.25", 107716.12345: "107716.123", 100: "100", math.Inf(1): "0"} {
		if got := num(v); got != want {
			t.Errorf("num(%v) = %q, want %q", v, got, want)
		}
	}
	if got := pdfName("Cut/Contour #1 Κ"); got != "/Cut#2FContour#20#231#20#CE#9A" {
		t.Error(got)
	}
}

func square(x, y, w, h float64) scene.PathData {
	d := *box(x, y, x+w, y+h)
	d.NonZero = false
	return d
}

func TestRect(t *testing.T) {
	d := square(10, 20, 30, -40)
	if r, ok := rect(&d, true); !ok || r != "10 20 30 -40 re" {
		t.Error(r, ok)
	}
	d.Segs[2].P[0].X++
	if _, ok := rect(&d, false); ok {
		t.Error("a trapezium is not a rectangle")
	}
}

func TestFunctionKeepsHardSteps(t *testing.T) {
	off := []float64{0, .5, .5, 1}
	val := []float64{0, 1, .2, .4}
	f := function(4, func(i int) (float64, []float64) { return off[i], val[i : i+1] })
	if !strings.Contains(f, "/Bounds[.5]") || strings.Count(f, "/FunctionType 2") != 2 {
		t.Error(f)
	}
}

func TestInvertAndNib(t *testing.T) {
	m, ok := nib(&scene.Stroke{Width: 10, NibScale: .2, NibAngle: 30})
	i, _ := invert(m)
	p := i.Apply(m.Apply(scene.Point{X: 3, Y: 4}))
	if !ok || math.Abs(p.X-3)+math.Abs(p.Y-4) > 1e-9 {
		t.Error(p)
	}
	if d := m.A*m.D - m.B*m.C; math.Abs(d-.2) > 1e-9 {
		t.Error("determinant", d)
	}
}

func render(t *testing.T, fs fonts.Source, n ...scene.Node) (string, *scene.Document) {
	t.Helper()
	doc := &scene.Document{Pages: []*scene.Page{{Width: 100, Height: 100, Layers: []*scene.Layer{{Name: "A", Children: n}, {Name: "Β", Hidden: true, Locked: true}}}}}
	var b bytes.Buffer
	if err := Write(&b, doc, fs); err != nil {
		t.Fatal(err)
	}
	return inflate(t, b.Bytes()), doc
}

// inflate checks the cross-reference table and returns the file with all streams decompressed.
func inflate(t *testing.T, b []byte) string {
	t.Helper()
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no startxref")
	}
	at, _ := strconv.Atoi(string(m[1]))
	for i, l := range strings.Split(string(b[at:]), "\n")[3:] {
		if len(l) != 19 {
			break
		}
		o, _ := strconv.Atoi(l[:10])
		if want := fmt.Sprintf("%d 0 obj\n", i+1); !bytes.HasPrefix(b[o:], []byte(want)) {
			t.Fatalf("object %d is not at %d", i+1, o)
		}
	}
	return regexp.MustCompile(`(?s)FlateDecode[^\n]*>>stream\n.*?\nendstream`).ReplaceAllStringFunc(string(b), func(s string) string {
		h, d, _ := strings.Cut(s, "stream\n")
		z, err := zlib.NewReader(strings.NewReader(d))
		if err != nil {
			t.Fatal(err)
		}
		r, err := io.ReadAll(z)
		if err != nil {
			t.Fatal(err)
		}
		return h + "stream\n" + string(r) + "\nendstream"
	})
}

func has(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Errorf("missing %q", p)
		}
	}
}

func TestSpotContour(t *testing.T) {
	cut := scene.Color{Kind: scene.Spot, SpotName: "CutContour", V: [4]float64{0, 1, 0, 0}, Tint: 1}
	s, _ := render(t, nil, &scene.Path{Data: square(-5000, 1, 2, 3), Fill: &scene.Fill{Color: cut}, Stroke: &scene.Stroke{Color: cut}, Opacity: 1})
	has(t, s, "[/Separation/CutContour/DeviceCMYK", " CS 1 SCN\n.25 w", " cs 1 scn\n-5000 1 2 3 re\nB*", "/OFF[", "/Locked[", "/Name<FEFF0392>")
	if strings.Count(s, "/Separation") != 1 {
		t.Error("one spot colour must be one object")
	}
}

func TestStrokeBehind(t *testing.T) {
	p := &scene.Path{Data: square(0, 0, 9, 9), Fill: &scene.Fill{}, Stroke: &scene.Stroke{Width: 5}, StrokeBehind: true, Opacity: .5}
	s, _ := render(t, nil, p)
	has(t, s, "/ca .5", "/Group<</S/Transparency>>", "re\nS\n0 0 0 0 k\n0 0 9 9 re\nf*")
}

func TestStateDoesNotLeak(t *testing.T) {
	p := func(o float64) scene.Node {
		return &scene.Path{Data: square(0, 0, 9, 9), Fill: &scene.Fill{}, Opacity: o}
	}
	clip := square(0, 0, 5, 5)
	s, _ := render(t, nil, &scene.Group{Clip: &clip, Opacity: 1, Children: []scene.Node{p(.5)}}, p(.5), &scene.Group{Opacity: 1, Children: []scene.Node{p(1)}})
	if strings.Count(s, " gs\n") != 3 { // inside the clip, again after it, and back before the group
		t.Error(s)
	}
}

func TestPixels(t *testing.T) {
	old := rand.New(rand.NewSource(1))
	const W, H = 700, 1300 // more than one block
	im := &scene.ImageData{W: W, H: H, Comps: 3, Bits: 8, Pix: make([]byte, W*H*3)}
	for i := range im.Pix {
		im.Pix[i] = byte(i/50 + i/W + old.Intn(4))
	}
	im.Pix = im.Pix[:len(im.Pix)-1000] // damaged: short
	var b bytes.Buffer
	doc := &scene.Document{Pages: []*scene.Page{{Width: 9, Height: 9, Layers: []*scene.Layer{{Children: []scene.Node{&scene.Image{Data: im, M: scene.Identity, Opacity: 1}, &scene.Image{Data: im, M: scene.Identity, Opacity: 1}}}}}}}
	if err := Write(&b, doc, nil); err != nil {
		t.Fatal(err)
	}
	if bytes.Count(b.Bytes(), []byte("/Subtype/Image")) != 1 {
		t.Error("a shared image must be written once")
	}
	i := bytes.Index(b.Bytes(), []byte("/Predictor 15"))
	z, err := zlib.NewReader(bytes.NewReader(b.Bytes()[i+bytes.Index(b.Bytes()[i:], []byte("stream\n"))+7:]))
	if err != nil {
		t.Fatal(err)
	}
	d, err := io.ReadAll(z) // also checks the joined checksum
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != H*(3*W+1) {
		t.Fatal(len(d))
	}
	prev := make([]byte, 3*W)
	want := append(append([]byte(nil), im.Pix...), make([]byte, 1000)...)
	for y := 0; y < H; y++ {
		r := d[y*(3*W+1):][:3*W+1]
		f, r := r[0], r[1:]
		for x := range r {
			switch {
			case f == 1 && x >= 3:
				r[x] += r[x-3]
			case f == 2:
				r[x] += prev[x]
			}
		}
		if !bytes.Equal(r, want[y*3*W:(y+1)*3*W]) {
			t.Fatal("row", y, "filter", f)
		}
		prev = r
	}
}

func system(t *testing.T) *fonts.Dir {
	d := fonts.NewDir("/usr/share/fonts", `C:\Windows\Fonts`)
	if len(d.Fonts()) == 0 {
		t.Skip("no fonts")
	}
	return d
}

func textNode(w float64, a scene.Align, s string) *scene.Text {
	return &scene.Text{M: scene.Matrix{A: 2, D: 2, E: 10, F: 50}, W: w, Opacity: 1,
		Paras: []scene.Paragraph{{Align: a, Spans: []scene.Span{{Text: s, Font: "Arial", Size: 10, Fill: &scene.Fill{}}}}}}
}

func TestTextLive(t *testing.T) {
	s, _ := render(t, system(t), textNode(0, scene.Left, "Κοπή"))
	has(t, s, " 20 Tf", "1 0 0 1 10 50 Tm", "/Encoding/Identity-H", "<039A>", "<03AE>")
	if n := strings.Count(s, " Tj") + strings.Count(s, " TJ"); n != 1 {
		t.Error("one line must be one show operator, got", n)
	}
}

func TestLayout(t *testing.T) {
	w := &writer{doc: &scene.Document{}, fs: system(t), found: map[findKey]*foundFont{}, warned: map[string]bool{}}
	l := w.layout(textNode(80, scene.Justify, "one two three four five six seven eight nine ten"))
	if len(l) < 3 {
		t.Fatal(len(l), "lines")
	}
	for i, x := range l {
		if x.width > 80.001 || i < len(l)-1 && math.Abs(width(x.g)-80) > .001 {
			t.Error("line", i, "width", x.width, width(x.g))
		}
		if i > 0 && math.Abs(l[i-1].y-x.y-12) > 1e-9 {
			t.Error("line distance", l[i-1].y-x.y)
		}
	}
	l = w.layout(textNode(20, scene.Left, "Wwwwwwwwwwwwwwww")) // a word wider than the frame
	if len(l) < 3 {
		t.Error(len(l))
	}
	l = w.layout(textNode(0, scene.Center, "abc"))
	if math.Abs(l[0].x+l[0].width/2) > 1e-9 {
		t.Error("centre")
	}
}

func TestRestrictedFontBecomesCurves(t *testing.T) {
	d := system(t)
	f, _ := d.Find("Arial", false, false, 0)
	f.FSType = 2
	s, doc := render(t, d, textNode(0, scene.Left, "ABC"))
	if strings.Contains(s, "/FontFile") || strings.Contains(s, "BT") || !strings.Contains(s, " c\n") {
		t.Error("expected curves")
	}
	if r := doc.Report.Fonts; len(r) != 1 || !r[0].Outlined || len(doc.Warnings) != 0 {
		t.Errorf("%+v %q", r, doc.Warnings)
	}
}

func TestOddInput(t *testing.T) {
	nan := math.NaN()
	render(t, nil, &scene.Path{Opacity: 1}, &scene.Path{Data: scene.PathData{Segs: []scene.Seg{{Kind: scene.LineTo}, {Kind: scene.Close}, {Kind: scene.LineTo, P: [3]scene.Point{{X: nan}}}}}, Fill: &scene.Fill{Kind: scene.Conical}, Stroke: &scene.Stroke{Width: nan, Dash: []float64{0, 0}}, Opacity: nan},
		&scene.Path{Data: square(0, 0, 1, 1), Fill: &scene.Fill{Kind: scene.Bitmap}, Opacity: 1}, &scene.Group{Clip: &scene.PathData{}, Opacity: 0, Children: []scene.Node{&scene.Image{}, textNode(0, 0, "x"), &scene.Text{}}},
		&scene.Image{Data: &scene.ImageData{JPEG: []byte{1}}, Opacity: 1})
}

func TestTransparencyStructure(t *testing.T) {
	r, black := square(0, 0, 9, 9), scene.Color{V: [4]float64{0, 0, 0, 1}}
	spot := scene.Color{Kind: scene.Spot, SpotName: "CutContour", V: [4]float64{0, 1, 0, 0}, Tint: 1}
	fill := &scene.Fill{Color: black}
	fading := func(k scene.FillKind) *scene.Fill {
		return &scene.Fill{Kind: k, P1: scene.Point{X: 9}, Stops: []scene.Stop{{Color: black, Opacity: 1}, {Offset: 1, Color: black}}}
	}
	isGroup := "/Group<</S/Transparency>>"

	s, _ := render(t, nil, &scene.Path{Data: r, Fill: fill, Stroke: &scene.Stroke{Width: 1}, Opacity: .5})
	has(t, s, isGroup, "re\nB*", "/ca .5/CA .5")

	s, _ = render(t, nil, &scene.Path{Data: r, Fill: fill, Opacity: .5}, &scene.Path{Data: r, Stroke: &scene.Stroke{Width: 1}, Opacity: .5})
	if strings.Contains(s, "/Subtype/Form") {
		t.Error("one paint needs no group")
	}

	s, _ = render(t, nil, &scene.Path{Data: r, Fill: fading(scene.Linear), Stroke: &scene.Stroke{Width: 1, Color: spot}, Opacity: 1})
	has(t, s, "/BBox[-1 -1 10 10]/Group<</S/Transparency/CS/DeviceGray>>", "/S/Luminosity", "[/Separation/CutContour/DeviceCMYK", " CS 1 SCN")
	if strings.Contains(s, isGroup) {
		t.Error("an opaque cut line must not be in a transparency group")
	}
	if strings.Count(s, "/PatternType 2") != 1 {
		t.Error("a fill of one colour needs no gradient, only its mask")
	}

	s, _ = render(t, nil, &scene.Path{Data: r, Fill: fading(scene.Conical), Opacity: 1})
	if strings.Count(s, "/S/Luminosity") != 1 {
		t.Error("one mask expected")
	}

	in := []scene.Node{&scene.Path{Data: r, Fill: fill, Opacity: 1}, &scene.Path{Data: r, Fill: fill, Opacity: 1}}
	clip := square(0, 0, 5, 5)
	s, _ = render(t, nil, &scene.Group{Clip: &clip, Opacity: 1, Children: in})
	if !regexp.MustCompile(`q\n0 0 5 5 re\nW\* n\nq /X\d+ Do Q\nQ\n`).MatchString(s) || strings.Contains(s, isGroup) {
		t.Error("a clip stands directly around one plain Form")
	}
	s, _ = render(t, nil, &scene.Group{Clip: &clip, Opacity: 1, Children: []scene.Node{&scene.Group{Opacity: 1, Children: in}}})
	if strings.Count(s, "/Subtype/Form") != 1 {
		t.Error("a group in a clip needs no second Form")
	}

	s, doc := render(t, nil, &scene.Group{Clip: &scene.PathData{}, Opacity: 1, Children: in})
	if strings.Contains(s, "f*") || len(doc.Warnings) != 1 {
		t.Error("empty clip", doc.Warnings)
	}
}

func TestTextOpacityStaysPlain(t *testing.T) {
	n := textNode(0, scene.Left, "abc")
	n.Opacity = .5
	s, _ := render(t, system(t), n)
	if strings.Contains(s, "/Subtype/Form") {
		t.Error("plain text needs no group")
	}
	n.Paras[0].Spans[0].Underline = true
	s, _ = render(t, system(t), n)
	has(t, s, "/Group<</S/Transparency>>", " Tj")
}
