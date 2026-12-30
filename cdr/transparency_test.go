// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"math"
	"slices"
	"strings"
	"testing"

	"cdr2affinity/scene"
)

// transparencyArg builds argument 0x1f40.
func transparencyArg(kind, mode, target uint32, start, end float64, fill uint32) []byte {
	b := make([]byte, 125)
	binary.LittleEndian.PutUint32(b, 0x514)
	binary.LittleEndian.PutUint32(b[4:], 117)
	b[8] = 5
	binary.LittleEndian.PutUint32(b[8+tpType:], kind)
	binary.LittleEndian.PutUint64(b[8+tpStart:], math.Float64bits(start))
	binary.LittleEndian.PutUint64(b[8+tpEnd:], math.Float64bits(end))
	binary.LittleEndian.PutUint32(b[8+tpMode:], mode)
	binary.LittleEndian.PutUint32(b[8+tpTarget:], target)
	binary.LittleEndian.PutUint32(b[8+tpFill:], fill)
	return b
}

func TestDecodeTransparency(t *testing.T) {
	ramp := func(a, b scene.Color) *fillStyle {
		return &fillStyle{typ: 2, grad: gradient{kind: 1, stops: []gradStop{{c: a, alpha: 1}, {off: 1, c: b, alpha: 1}}}}
	}
	fills := map[uint32]*fillStyle{3: ramp(cmyk(0, 0, 0, 1), gray(1)), 4: ramp(rgb(1, 0, 0), rgb(0, 0, 1))}
	greys := &jsonTransparency{Fill: jsonFill{Type: "2", Kind: "1", Primary: "RGB255,USER,255,255,255,100", Secondary: "RGB255,USER,0,0,0,100"}}
	lens := transparencyArg(0, 0, 2, 0, 0, 0)
	lens[8] = 1
	for _, c := range []struct {
		name    string
		arg     []byte
		js      *jsonTransparency
		opacity float64
		blend   string
		target  int
		note    string // part of the note, "" = no note
	}{
		{"multiply", transparencyArg(0, 9, 2, 0, 0, 0), nil, 1, "Multiply", 2, ""},
		{"uniform", transparencyArg(0, 0, 2, 40, 0, 0), nil, .6, "", 2, ""},
		{"one percent", transparencyArg(0, 0, 2, 1, 0, 0), nil, .99, "", 2, ""},
		{"clear", transparencyArg(0, 0, 2, 100, 0, 0), nil, 0, "", 2, ""},
		{"no percentage", transparencyArg(0, 0, 2, 140, 0, 0), nil, 1, "", 2, "drawn opaque"},
		{"denormal", transparencyArg(0, 0, 2, 5e-324, 0, 0), nil, 1, "", 2, "drawn opaque"},
		{"mode without equal", transparencyArg(0, 7, 2, 0, 0, 0), nil, 1, "", 2, "Add"},
		{"fill only", transparencyArg(0, 0, 0, 50, 0, 0), nil, .5, "", 0, "only the fill"},
		{"outline only", transparencyArg(0, 0, 1, 50, 0, 0), nil, .5, "", 1, "only the outline"},
		{"unknown target", transparencyArg(0, 0, 9, 50, 0, 0), nil, .5, "", 2, "please check"},
		{"greys by id", transparencyArg(1, 0, 2, 0, 0, 3), nil, .5, "", 2, "even one"},
		{"greys in the style", nil, greys, .5, "", 2, "even one"},
		{"greys in the style win", transparencyArg(0, 0, 2, 0, 0, 3), greys, .5, "", 2, "even one"},
		{"colours are no mask", transparencyArg(1, 0, 2, 0, 0, 4), nil, 1, "", 2, "drawn opaque"},
		{"start and end only", transparencyArg(1, 0, 2, 0, 50, 0), nil, .75, "", 2, "even one"},
		{"pattern", transparencyArg(9, 0, 2, 20, 60, 0), nil, .6, "", 2, "even one"},
		{"unknown type", transparencyArg(77, 0, 2, 20, 60, 0), nil, 1, "", 2, "drawn opaque"},
		{"lens", lens, nil, 1, "", 2, "lens"},
		{"mode in the style", nil, &jsonTransparency{Mode: "9"}, 1, "Multiply", 2, ""},
		{"no amount", nil, &jsonTransparency{Fill: jsonFill{Type: "1"}}, 1, "", 2, "drawn opaque"},
	} {
		got := decodeTransparency(c.arg, c.js, fills, nil)
		if math.Abs(got.Opacity-c.opacity) > 1e-9 || got.Blend != c.blend || got.Target != c.target ||
			(c.note == "") != (got.Note == "") || !strings.Contains(got.Note, c.note) || got.Gradient != nil {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	got := decodeTransparency(transparencyArg(1, 0, 2, 0, 0, 3), nil, fills, func(f *fillStyle) *scene.Fill {
		return &scene.Fill{Kind: scene.Linear, Stops: gradientStops(f.grad.stops)}
	})
	if g := got.Gradient; g == nil || g.Stops[0].Opacity != 0 || g.Stops[1].Opacity != 1 {
		t.Errorf("gradient: %+v", got)
	}
}

const styleMultiply = `{"style":{"~graphic~":{"outline":{"width":"0"},"transparency":{"mode":"9"}}}}`

// transparentRoot is a page of 8 x 6 inch with a grey bar behind one object for each kind of
// transparency. Fill 1 is cyan, 3 a gradient of greys, 4 one of colours; outline 1 is CutContour,
// 2 a thick black line.
func transparentRoot(objects ...[]byte) []byte {
	ramp := func(a, b uint32) []byte {
		return put(byte(1), make([]byte, 17), int16(0), 0, 0, 0, uint16(256), 0, byte(50), byte(0), uint16(2),
			plainColor(5, a), uint16(0), plainColor(5, b), uint16(100))
	}
	pix := slices.Repeat([]byte{0, 0, 255}, 4*4)
	bmp := put(5, make([]byte, 50), 1, 1, 4, 4, 1, 24, 12, len(pix), make([]byte, 32), pix)
	return root(2510,
		list("doc ", rec("mcfg", put(make([]byte, 12), 8*inch, 6*inch)),
			list("fnt ", fildRec(1, 1, plainColor(2, 0x00000064)), fildRec(3, 2, ramp(0xffffff, 0)), fildRec(4, 2, ramp(0xff, 0xff00))),
			outlRec(1, 2, inch/10, nil, spotList("CutContour", 100, 0x00006400)),
			outlRec(2, 2, inch/10, nil, plainColor(2, 0x64000000)),
			rec("bmp ", bmp)),
		list("page", list("gobj", list("layr", append([][]byte{list("lgob", lodaRec(0))}, objects...)...))))
}

func clearArg(b []byte) arg { return arg{0x1f40, b} }

func square(col, row float64, args ...arg) []byte {
	rect := arg{0x1e, put(float64(inch), float64(inch), 1.0, 1.0, byte(0), make([]byte, 7), make([]byte, 96))}
	return objRec(1, [6]float64{1, 0, (col*1.5 - 3.5) * inch, 0, 1, (2.5 - row*1.5) * inch}, append([]arg{rect}, args...)...)
}

func bmpObject(col, row float64, args ...arg) []byte {
	pic := arg{0x1e, put(0, 0, inch, inch, make([]byte, 32), 5, make([]byte, 20), 0)}
	return objRec(5, [6]float64{1, 0, (col*1.5 - 3.5) * inch, 0, 1, (1.5 - row*1.5) * inch}, append([]arg{pic}, args...)...)
}

func openStyled(t *testing.T, rootDat []byte) *scene.Document {
	t.Helper()
	d, err := Open(writeCDR(t, map[string][]byte{"content/root.dat": rootDat, "styles/document.cdss": []byte(styleMultiply)}))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// one opens a drawing with a single object and gives its nodes and the notes.
func one(t *testing.T, object []byte) (scene.Node, []string) {
	t.Helper()
	d := openStyled(t, transparentRoot(object))
	ns := d.Pages[0].Layers[0].Children
	if len(ns) != 1 {
		t.Fatalf("%d nodes", len(ns))
	}
	return ns[0], d.Warnings
}

func countCuts(ns []scene.Node) (n int, faded bool) {
	for _, x := range ns {
		switch x := x.(type) {
		case *scene.Group:
			k, f := countCuts(x.Children)
			n, faded = n+k, faded || f || k > 0 && x.Opacity < 1
		case *scene.Path:
			if spotLine(x) {
				n, faded = n+1, faded || x.Opacity < 1
			}
		}
	}
	return n, faded
}

func TestTransparentShapes(t *testing.T) {
	fill, cut, black := arg{0x14, put(1)}, arg{0x0a, put(1)}, arg{0x0a, put(2)}
	half := func(target uint32) arg { return clearArg(transparencyArg(0, 0, target, 50, 0, 0)) }

	n, notes := one(t, square(0, 0, fill, black, half(2)))
	if p, ok := n.(*scene.Path); !ok || p.Opacity != .5 || p.Fill == nil || p.Stroke == nil || len(notes) != 0 {
		t.Errorf("both: %+v %q", n, notes)
	}
	// fill and outline with different opacity become two paths in a group
	for _, c := range []struct {
		name       string
		line       arg
		target     uint32
		fill, edge float64
	}{
		{"fill only", black, 0, .5, 1}, {"outline only", black, 1, 1, .5},
		{"cut line, both", cut, 2, .5, 1}, {"cut line, fill only", cut, 0, .5, 1}, {"cut line, outline only", cut, 1, 1, 1},
	} {
		n, notes = one(t, square(0, 0, fill, c.line, half(c.target)))
		g, ok := n.(*scene.Group)
		if !ok || len(g.Children) != 2 || g.Opacity != 1 || len(notes) == 0 {
			t.Errorf("%s: %+v %q", c.name, n, notes)
			continue
		}
		f, l := g.Children[0].(*scene.Path), g.Children[1].(*scene.Path)
		if f.Fill == nil || f.Stroke != nil || l.Fill != nil || l.Stroke == nil || f.Opacity != c.fill || l.Opacity != c.edge {
			t.Errorf("%s: %+v %+v", c.name, f, l)
		}
		if n, faded := countCuts(g.Children); c.line.d[0] == 1 && (n != 1 || faded) {
			t.Errorf("%s: %d cut lines, faded %v", c.name, n, faded)
		}
	}
	n, _ = one(t, square(0, 0, cut, half(2)))
	if p, ok := n.(*scene.Path); !ok || p.Opacity != 1 || !spotLine(p) {
		t.Errorf("cut line without fill: %+v", n)
	}
	n, notes = one(t, square(0, 0, fill, cut, clearArg(transparencyArg(0, 9, 2, 0, 0, 0))))
	if p, ok := n.(*scene.Path); !ok || p.Opacity != 1 || p.Blend != "Multiply" || len(notes) != 0 {
		t.Errorf("multiply: %+v %q", n, notes)
	}
	// the default style of the drawing has Multiply, an object without a transparency does not
	n, _ = one(t, square(0, 0, fill, styleArg(`{"transparency":{}}`)))
	if p, ok := n.(*scene.Path); !ok || p.Opacity != 1 || p.Blend != "" {
		t.Errorf("plain object: %+v", n)
	}
}

const jsonFade = `{"transparency":{"mode":"9","fill":{"type":"2","fountainType":"1","angle":"0","primaryColor":"RGB255,USER,255,255,255,100","secondaryColor":"RGB255,USER,0,0,0,100"}}}`

func TestTransparentGradients(t *testing.T) {
	fill, cut := arg{0x14, put(1)}, arg{0x0a, put(1)}
	for name, a := range map[string]arg{"by id": clearArg(transparencyArg(1, 9, 2, 0, 0, 3)), "in the style": styleArg(jsonFade)} {
		n, notes := one(t, square(0, 0, fill, cut, a))
		var f *scene.Path
		switch n := n.(type) {
		case *scene.Path:
			f = n
		case *scene.Group:
			f = n.Children[0].(*scene.Path)
		}
		if k, faded := countCuts([]scene.Node{n}); k != 1 || faded || len(notes) != 1 {
			t.Errorf("%s: %d cut lines, faded %v, %q", name, k, faded, notes)
		}
		if g := f.Fill; f.Blend != "Multiply" || f.Opacity != 1 || g == nil || g.Kind != scene.Linear || g.P1.X <= g.P0.X ||
			g.Stops[0].Opacity != 1 || g.Stops[1].Opacity != 0 || g.Stops[0].Color != g.Stops[1].Color {
			t.Errorf("%s: %+v %+v", name, f, f.Fill)
		}
	}
	n, notes := one(t, square(0, 0, arg{0x14, put(4)}, clearArg(transparencyArg(1, 0, 2, 0, 0, 3))))
	if p := n.(*scene.Path); !close2(p.Opacity, .5) || len(notes) != 1 {
		t.Errorf("gradient on a gradient: %+v %q", p, notes)
	}
}

func TestTransparentGroup(t *testing.T) {
	half := clearArg(transparencyArg(0, 0, 2, 50, 0, 0))
	n, notes := one(t, list("grp ", list("lgob", lodaRec(10, half)), square(0, 0, arg{0x14, put(1)}), square(.3, .3, arg{0x14, put(4)})))
	g := n.(*scene.Group)
	if g.Opacity != .5 || len(g.Children) != 2 || g.Children[0].(*scene.Path).Opacity != 1 || len(notes) != 0 {
		t.Errorf("group: %+v %q", g, notes)
	}
	_, notes = one(t, list("grp ", list("lgob", lodaRec(10, half)), square(0, 0, arg{0x0a, put(1)})))
	if len(notes) != 1 {
		t.Errorf("group with a cut line: %q", notes)
	}
}

func TestTransparentPictures(t *testing.T) {
	half := clearArg(transparencyArg(0, 0, 2, 50, 0, 0))
	n, notes := one(t, bmpObject(0, 0, half))
	if p := n.(*scene.Image); p.Opacity != .5 || len(notes) != 0 {
		t.Errorf("picture: %+v %q", p, notes)
	}
	n, _ = one(t, bmpObject(0, 0, arg{0x0a, put(2)}, half))
	if g := n.(*scene.Group); g.Opacity != .5 || len(g.Children) != 2 || g.Children[0].(*scene.Image).Opacity != 1 {
		t.Errorf("picture with outline: %+v", g)
	}
	n, _ = one(t, bmpObject(0, 0, arg{0x0a, put(1)}, half))
	if g := n.(*scene.Group); g.Opacity != 1 || g.Children[0].(*scene.Image).Opacity != .5 || g.Children[1].(*scene.Path).Opacity != 1 {
		t.Errorf("picture with cut line: %+v", g)
	}
	d := openStyled(t, transparentRoot(bmpObject(0, 0, clearArg(transparencyArg(1, 0, 2, 0, 0, 3))), bmpObject(2, 0)))
	plain, faded := d.Pages[0].Layers[0].Children[0].(*scene.Image), d.Pages[0].Layers[0].Children[1].(*scene.Image)
	if a := faded.Data.Alpha; len(a) != 16 || a[0] != 223 || a[3] != 32 || a[12] != 223 || plain.Data.Alpha != nil {
		t.Errorf("faded picture: %v, plain %v", a, plain.Data.Alpha)
	}
}

func TestTransparentText(t *testing.T) {
	b := newBuilder(&container{})
	text := func(s *scene.Stroke) *scene.Text {
		return &scene.Text{Name: "t", Opacity: 1, Paras: []scene.Paragraph{{Spans: []scene.Span{{Text: "A", Fill: &scene.Fill{}, Stroke: s}}}}}
	}
	ns := b.fadeText(text(nil), false, transparency{Opacity: .5, Target: targetBoth})
	if len(ns) != 1 || ns[0].(*scene.Text).Opacity != .5 {
		t.Errorf("text: %+v", ns)
	}
	if ns = b.fadeText(text(nil), false, transparency{Opacity: .5, Target: targetOutline}); ns[0].(*scene.Text).Opacity != 1 {
		t.Errorf("text without outline: %+v", ns)
	}
	cut := &scene.Stroke{Color: scene.Color{Kind: scene.Spot, SpotName: "CutContour"}}
	ns = b.fadeText(text(cut), false, transparency{Opacity: .5, Target: targetBoth})
	g, ok := ns[0].(*scene.Group)
	if !ok || len(g.Children) != 2 {
		t.Fatalf("text with cut line: %+v", ns)
	}
	f, l := g.Children[0].(*scene.Text), g.Children[1].(*scene.Text)
	if f.Opacity != .5 || spotText(f) || l.Opacity != 1 || !spotText(l) || l.Paras[0].Spans[0].Fill != nil {
		t.Errorf("split text: %+v %+v", f, l)
	}
}

func TestTransparentPowerClip(t *testing.T) {
	b := newBuilder(&container{})
	in := &scene.Group{Opacity: 1, Clip: &scene.PathData{}}
	line := &scene.Path{Stroke: &scene.Stroke{Color: scene.Color{Kind: scene.Spot}}, Opacity: 1}
	g := b.combine("clip", []scene.Node{&scene.Path{Fill: &scene.Fill{}, Opacity: 1}, in}, line, true, false,
		transparency{Opacity: .5, Target: targetBoth})[0].(*scene.Group)
	if g.Opacity != 1 || g.Children[0].(*scene.Group).Opacity != .5 || g.Children[1] != scene.Node(line) || line.Opacity != 1 {
		t.Errorf("%+v", g)
	}
}
