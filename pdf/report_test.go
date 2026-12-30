package pdf

import (
	"bytes"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"cdr2affinity/fonts"
	"cdr2affinity/scene"
)

func TestFontReport(t *testing.T) {
	d := system(t)
	arial, ok := d.Find("Arial", false, false, 0)
	if arial == nil {
		t.Skip("no font for Arial")
	}
	span := func(font string, bold bool, s string) scene.Span {
		return scene.Span{Text: s, Font: font, Bold: bold, Size: 10, Fill: &scene.Fill{}}
	}
	n := &scene.Text{M: scene.Identity, Opacity: 1, Paras: []scene.Paragraph{{Spans: []scene.Span{
		span("Zz No Such Font", false, "b"), span("Zz No Such Font", true, "c"), span("Arial", false, "a"),
		span("Zz No Such Font", false, "d"), span("Zz Unseen", false, " "),
		{Text: "e", Font: "Zz No Such Font", Weight: 700, Size: 10, Fill: &scene.Fill{}}}}}}
	_, doc := render(t, d, n)
	got := doc.Report.Fonts
	if len(got) != 3 || got[0].Name != "Arial" || got[1].Name != "Zz No Such Font" || got[2].Name != "Zz No Such Font Bold" {
		t.Fatalf("%+v", got)
	}
	if got[0].Missing == ok || !got[1].Missing || !got[2].Missing || got[1].Used == "" || got[1].Outlined {
		t.Errorf("%+v", got)
	}
	if len(doc.Warnings) != 0 {
		t.Error("told twice:", doc.Warnings)
	}
	_, again := render(t, d, n)
	if !reflect.DeepEqual(got, again.Report.Fonts) {
		t.Error("not the same twice")
	}
	_, doc = render(t, nil, n)
	if f := doc.Report.Fonts; len(f) != 3 || !f[0].Missing || f[0].Used != "" || !strings.Contains(strings.Join(doc.Warnings, "\n"), "text is missing") {
		t.Errorf("%+v %q", f, doc.Warnings)
	}
}

// noStyles has a family with one upright style only.
type noStyles struct{ f *fonts.Font }

func (n noStyles) Find(string, bool, bool, int) (*fonts.Font, bool) { return n.f, true }

func TestMissingStyle(t *testing.T) {
	f, _ := system(t).Find("Arial", false, false, 0)
	n := textNode(0, scene.Left, "abc")
	n.Paras[0].Spans[0].Italic = true
	_, doc := render(t, noStyles{f}, n)
	if want := []scene.FontUse{{Name: "Arial Italic", Missing: true, Used: f.Full}}; !reflect.DeepEqual(doc.Report.Fonts, want) {
		t.Errorf("%+v", doc.Report.Fonts)
	}
}

func TestOutlinedTextLength(t *testing.T) {
	cut := scene.Color{Kind: scene.Spot, SpotName: "CutContour", Tint: 1}
	n := textNode(0, scene.Left, "l l") // the matrix makes it twice as large
	n.Paras[0].Spans[0].Stroke = &scene.Stroke{Color: cut}
	doc := &scene.Document{Pages: []*scene.Page{{Width: 9, Height: 9, Layers: []*scene.Layer{{Children: []scene.Node{n}}}}}}
	scene.Survey(doc)
	d := system(t)
	if err := Write(new(strings.Builder), doc, d); err != nil {
		t.Fatal(err)
	}
	f, _ := d.Find("Arial", false, false, 0)
	l := scene.PathData{Segs: f.Outline(f.GlyphID('l'))}
	if u := doc.Report.Spots; len(u) != 1 || u[0].Outlines != 1 || u[0].Length == 0 || math.Abs(u[0].Length-2*20*l.Length()) > 1e-6 {
		t.Errorf("%+v, letter %v em", u, l.Length())
	}
}

// Every way to write a text counts it once, and what can be live text stays live.
func TestTextCountedOnce(t *testing.T) {
	d := system(t)
	cut := scene.Color{Kind: scene.Spot, SpotName: "CutContour", V: [4]float64{0, 1}, Tint: 1}
	write := func(n scene.Node) (string, float64) {
		t.Helper()
		doc := &scene.Document{Pages: []*scene.Page{{Width: 9, Height: 9, Layers: []*scene.Layer{{Children: []scene.Node{n}}}}}}
		scene.Survey(doc)
		var b bytes.Buffer
		if err := Write(&b, doc, d); err != nil {
			t.Fatal(err)
		}
		if f := doc.Report.Fonts; len(f) != 1 || f[0].Name != "Arial" {
			t.Errorf("fonts %+v", f)
		}
		if u := doc.Report.Spots; len(u) != 1 || u[0].Outlines != 1 {
			t.Fatalf("spots %+v", u)
		}
		return inflate(t, b.Bytes()), doc.Report.Spots[0].Length
	}
	text := func(o float64, f *scene.Fill, under bool) *scene.Text {
		n := textNode(0, scene.Left, "l l")
		s := &n.Paras[0].Spans[0]
		n.Opacity, s.Fill, s.Stroke, s.Underline = o, f, &scene.Stroke{Width: 1, Color: cut}, under
		return n
	}
	clip := square(0, 0, 90, 90)
	uneven := &scene.Fill{Kind: scene.Linear, P1: scene.Point{X: 9}, Stops: []scene.Stop{{Opacity: 1}, {Offset: 1}}}
	for _, under := range []bool{false, true} {
		_, want := write(text(1, &scene.Fill{}, under))
		for _, f := range []*scene.Fill{{}, nil, uneven} {
			for _, o := range []float64{1, .5} {
				n := text(o, f, under)
				for i, x := range []scene.Node{n, &scene.Group{Opacity: .5, Children: []scene.Node{n}},
					&scene.Group{Opacity: 1, Clip: &clip, Children: []scene.Node{n}},
					&scene.Group{Opacity: .5, Clip: &clip, Children: []scene.Node{&scene.Group{Opacity: .5, Children: []scene.Node{n}}}}} {
					s, l := write(x)
					if want == 0 || math.Abs(l-want) > 1e-6 {
						t.Error("length", l, "want", want, under, f, o, i)
					}
					live := 1
					if f == uneven {
						live = 0
					}
					if got := strings.Count(s, "\nBT\n"); got != live {
						t.Error("live texts", got, under, f, o, i)
					}
					if strings.Count(s, "/Separation/CutContour") != 1 {
						t.Error("cut colour", under, f, o, i)
					}
				}
			}
		}
	}
}

// Arrow heads belong to the outline: they overprint when it does, not when the fill does.
func TestArrowOverprint(t *testing.T) {
	p := &scene.Path{Data: square(0, 0, 9, 9), Opacity: 1, OverprintLine: true,
		Stroke: &scene.Stroke{Width: 1, Arrows: []scene.PathData{square(20, 0, 2, 2)}}}
	s, _ := render(t, nil, p)
	m := regexp.MustCompile(`/(G\d+) gs\n(?:[^\n/]*\n)*20 0 2 2 re\nf`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("no graphics state for the arrow head")
	}
	id := regexp.MustCompile(`/` + m[1] + ` (\d+) 0 R`).FindStringSubmatch(s)[1]
	if o := regexp.MustCompile(`(?m)^` + id + ` 0 obj\n(.*)`).FindStringSubmatch(s)[1]; !strings.Contains(o, "/op true") {
		t.Error(o)
	}
}
