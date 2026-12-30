// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdr2affinity/scene"
)

// ---- builders for small files

// put writes values in little-endian order.
func put(v ...any) []byte {
	var b bytes.Buffer
	for _, x := range v {
		switch x := x.(type) {
		case string:
			b.WriteString(x)
		case int:
			binary.Write(&b, binary.LittleEndian, int32(x))
		default:
			binary.Write(&b, binary.LittleEndian, x)
		}
	}
	return b.Bytes()
}

func wide(s string) []byte {
	var b []byte
	for _, r := range s {
		b = append(b, byte(r), byte(r>>8))
	}
	return b
}

func rec(id string, d []byte) []byte { // record with its data inside
	b := append(put(id, len(d)), d...)
	return b
}

func list(id string, parts ...[]byte) []byte {
	return rec("LIST", append([]byte(id), bytes.Join(parts, nil)...))
}

func inline(id string, v uint32) []byte { return rec(id, put(-1, 4, v, 0)) }

type arg struct {
	id uint32
	d  []byte
}

func lodaRec(kind int, args ...arg) []byte {
	n := len(args)
	var data []byte
	var off []uint32
	pos := 20
	for _, a := range args {
		off = append(off, uint32(pos))
		data = append(data, a.d...)
		pos += len(a.d)
	}
	b := put(pos+8*n, n, pos, pos+4*n, kind)
	b = append(b, data...)
	b = append(b, put(off)...)
	for i := n - 1; i >= 0; i-- {
		b = append(b, put(args[i].id)...)
	}
	return rec("loda", b)
}

func trfdRec(m [6]float64) []byte {
	return rec("trfd", put(0, 1, 12, 16, make([]byte, 8), uint16(8), make([]byte, 6), m))
}

func objRec(kind int, m [6]float64, args ...arg) []byte {
	return list("obj ", list("lgob", lodaRec(kind, args...), list("trfl", trfdRec(m))))
}

func tlv(tag byte, d []byte) []byte { return append(put(tag, len(d)), d...) }

func plainColor(model uint16, v uint32) []byte {
	return append(tlv(1, put(model, uint16(0), 0, v)), tlv(0, nil)...)
}

func spotList(name string, tint uint16, alt uint32) []byte {
	sub := plainColor(2, alt)
	b := tlv(1, put(uint16(modelSpot), uint16(0), 0, uint32(tint)<<16|1))
	b = append(b, tlv(0x0c, put(len(name), wide(name)))...)
	b = append(b, tlv(8, put(make([]byte, 16), 4, wide("long"), byte(0), tint, 1, sub))...)
	return append(b, tlv(0, nil)...)
}

func block(tag uint32, d []byte) []byte { return append(put(tag, len(d)), d...) }

func fildRec(id int, typ uint16, body []byte, more ...[]byte) []byte {
	in := append(put(typ), block(block1300, body)...)
	in = append(in, bytes.Join(more, nil)...)
	return rec("fild", append(put(id), block(block1300, in)...))
}

func outlRec(id int, typ uint16, width int, dash []uint16, color []byte) []byte {
	d := put(typ, uint16(1), uint16(2), width, uint16(100), 0, make([]byte, 48),
		uint16(2), make([]byte, 6), uint32(0x64000000), make([]byte, 14), uint16(len(dash)), dash,
		make([]byte, 20-2*len(dash)), 0, 0, make([]byte, 10))
	b := append(put(id), block(3, put(45000000))...)
	b = append(b, block(1, d)...)
	return rec("outl", append(b, block(2, color)...))
}

func writeCDR(t testing.TB, files map[string][]byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.cdr")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for n, d := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(d)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

func root(version uint32, parts ...[]byte) []byte {
	head := rec("vrsn", put(-1, 2, version, 0))
	return rec("RIFF", append([]byte("CDRP"), append(head, bytes.Join(parts, nil)...)...))
}

const inch = 254000

// sampleRoot is a drawing with one page of 4 x 2 inch and a few objects.
func sampleRoot(version uint32) []byte {
	rect := arg{0x1e, put(float64(inch), float64(inch/2), 1.0, 1.0, byte(0), make([]byte, 7), make([]byte, 96))}
	ell := arg{0x1e, put(inch, inch, 0, 0, 0)}
	line := arg{0x1e, put(2, 0, 0, inch, 0, []byte{0, 0x40})}
	pic := arg{0x1e, put(0, 0, inch, inch, make([]byte, 32), 5, make([]byte, 20), 0)}
	fill := func(id int) arg { return arg{0x14, put(id)} }
	out := func(id int) arg { return arg{0x0a, put(id)} }
	name := func(s string) arg { return arg{0x3e8, append(wide(s), 0, 0)} }
	at := func(x, y float64) [6]float64 { return [6]float64{1, 0, x * inch, 0, 1, y * inch} }
	// 2 x 2 pixels, bottom row first, blue green red, rows of 8 bytes, with transparency
	pix := []byte{1, 2, 3, 4, 5, 6, 0, 0, 7, 8, 9, 10, 11, 12, 0, 0}
	bmp := put(5, make([]byte, 50), 1, 1, 2, 2, 1, 24, 8, len(pix), make([]byte, 32), pix,
		"RI", make([]byte, 12), 5, 1, 2, 2, 1, 8, 4, 8, make([]byte, 32), []byte{255, 0, 0, 0, 128, 255, 0, 0}, make([]byte, 40))

	layer := list("layr", list("lgob", lodaRec(0, name("Cut"))), inline("flgs", flagLocked),
		objRec(1, at(0, 0), rect, fill(1), out(1), name("front")),
		list("grp ", list("lgob", lodaRec(10)),
			objRec(2, at(0, 0), ell, fill(2)),
			objRec(3, at(-1, 0), line, fill(1), out(2))),
		objRec(5, at(1, 0), pic),
	)
	guides := list("layr", list("lgob", lodaRec(12, name("Guides"))), objRec(1, at(0, 0), rect, fill(1)))
	grad := put(byte(1), make([]byte, 17), int16(0), 0, 0, 0, uint16(256), 0, byte(50), byte(0), uint16(2),
		plainColor(5, 0xff0000), uint16(0), plainColor(5, 0x0000ff), uint16(100))
	return root(version,
		list("doc ", rec("mcfg", put(make([]byte, 12), 4*inch, 2*inch)),
			list("fnt ", fildRec(1, 1, plainColor(2, 0x00006400)), fildRec(2, 2, grad)),
			outlRec(1, 2, 2540, nil, spotList("CutContour", 100, 0x00006400)),
			outlRec(2, 4, 25400, []uint16{2, 1}, plainColor(2, 0x64000000)),
			rec("bmp ", bmp)),
		list("page", list("gobj", guides, layer)))
}

func openBytes(t testing.TB, rootDat []byte) (*scene.Document, error) {
	return Open(writeCDR(t, map[string][]byte{"content/root.dat": rootDat}))
}

func close2(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

// ---- tests

func TestOpenSmallFile(t *testing.T) {
	d, err := openBytes(t, sampleRoot(2510))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Warnings) != 0 {
		t.Errorf("warnings: %q", d.Warnings)
	}
	if len(d.Pages) != 1 || !close2(d.Pages[0].Width, 288) || !close2(d.Pages[0].Height, 144) {
		t.Fatalf("pages: %+v", d.Pages)
	}
	if n := len(d.Pages[0].Layers); n != 1 {
		t.Fatalf("%d layers, the guides must be left out", n)
	}
	l := d.Pages[0].Layers[0]
	if l.Name != "Cut" || !l.Locked || l.Hidden || l.NoPrint {
		t.Errorf("layer %+v", l)
	}
	if len(l.Children) != 3 {
		t.Fatalf("%d objects", len(l.Children))
	}
	// the file lists the front object first
	im, ok := l.Children[0].(*scene.Image)
	if !ok {
		t.Fatalf("back object is %T", l.Children[0])
	}
	if want := []byte{9, 8, 7, 12, 11, 10, 3, 2, 1, 6, 5, 4}; !bytes.Equal(im.Data.Pix, want) {
		t.Errorf("pixels %v", im.Data.Pix)
	}
	if want := []byte{128, 255, 255, 0}; !bytes.Equal(im.Data.Alpha, want) {
		t.Errorf("alpha %v", im.Data.Alpha)
	}
	if p := im.M.Apply(scene.Point{}); !close2(p.X, 144+72) || !close2(p.Y, 72) || im.Clip != nil {
		t.Errorf("image at %v, clip %v", p, im.Clip)
	}
	g, ok := l.Children[1].(*scene.Group)
	if !ok || len(g.Children) != 2 {
		t.Fatalf("group: %+v", l.Children[1])
	}
	line, ell := g.Children[0].(*scene.Path), g.Children[1].(*scene.Path)
	if line.Fill != nil {
		t.Error("an open line is filled")
	}
	if s := line.Stroke; s == nil || !close2(s.Width, 7.2) || len(s.Dash) != 2 || !close2(s.Dash[0], 14.4) || s.Cap != 1 || s.Join != 2 {
		t.Errorf("dashed line %+v", s)
	}
	if f := ell.Fill; f == nil || f.Kind != scene.Linear || !close2(f.P0.X, 144) || !close2(f.P1.X, 216) || !close2(f.P0.Y, f.P1.Y) ||
		f.Stops[0].Color != rgb(1, 0, 0) || f.Stops[1].Color != rgb(0, 0, 1) {
		t.Errorf("gradient %+v", f)
	}
	p := l.Children[2].(*scene.Path)
	want := scene.Color{Kind: scene.Spot, SpotName: "CutContour", Tint: 1, V: [4]float64{0, 1, 0, 0}}
	if p.Name != "front" || p.Stroke == nil || p.Stroke.Color != want || !close2(p.Stroke.Width, 0.72) {
		t.Errorf("cut line %+v", p.Stroke)
	}
	if p.Fill == nil || p.Fill.Color != cmyk(0, 1, 0, 0) {
		t.Errorf("fill %+v", p.Fill)
	}
	if b := bounds(p.Data.Segs); !close2(b.x0, 144) || !close2(b.y0, 72) || !close2(b.x1, 216) || !close2(b.y1, 108) {
		t.Errorf("box %+v", b)
	}
}

func TestVersions(t *testing.T) {
	if _, err := openBytes(t, sampleRoot(1500)); err == nil || !strings.Contains(err.Error(), "X5") {
		t.Errorf("old version: %v", err)
	}
	for _, v := range []uint32{1700, 3000} {
		if d, err := openBytes(t, sampleRoot(v)); err != nil || len(d.Warnings) != 1 {
			t.Errorf("version %d: %v", v, err)
		}
	}
	if _, err := Open(writeCDR(t, map[string][]byte{"content/riffData.cdr": {1}})); err == nil || !strings.Contains(err.Error(), "saved by") {
		t.Errorf("X4 file: %v", err)
	}
	p := filepath.Join(t.TempDir(), "x.cdr")
	for _, s := range []string{"", "RIFF\x00\x00\x00\x00CDRC", "PK\x03\x04 cut off", "hello"} {
		os.WriteFile(p, []byte(s), 0o600)
		if _, err := Open(p); err == nil {
			t.Errorf("%q was opened", s)
		}
	}
	if _, err := Open(p + "none"); err == nil {
		t.Error("missing file was opened")
	}
}

// Damaged files must give an error or a result, never a panic. Open hides panics, so the parts are
// called without it.
func TestDamagedRoot(t *testing.T) {
	good := sampleRoot(2510)
	try := func(b []byte) {
		c := &container{root: b}
		newBuilder(c).run()
	}
	for i := 0; i < len(good); i++ {
		try(good[:i])
	}
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 20000; i++ {
		b := bytes.Clone(good)
		for k := r.Intn(4); k >= 0; k-- {
			p := r.Intn(len(b))
			if r.Intn(2) == 0 {
				b[p] = byte(r.Intn(256))
			} else {
				b[p] = []byte{0, 1, 0x7f, 0x80, 0xff}[r.Intn(5)]
			}
		}
		try(b)
	}
}

func TestRedirect(t *testing.T) {
	d := []byte("0123456789")
	p := writeCDR(t, map[string][]byte{"content/root.dat": sampleRoot(2510),
		"content/dataFileList.dat": []byte("data1.dat\nBitmaps.dat\nmissing.dat\n"), "content/data/data1.dat": d, "content/data/bitmaps.dat": d})
	c, err := openContainer(p)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	for s := 0; s < 2; s++ { // in memory and piece by piece, also backwards
		for _, o := range []int{6, 2} {
			b, err := c.data(chunk{body: put(s, 3, o, 0)})
			if err != nil || string(b) != string(d[o:o+3]) {
				t.Errorf("stream %d: %q %v", s, b, err)
			}
		}
	}
	for _, k := range [][4]int{{2, 1, 0, 0}, {9, 1, 0, 0}, {0, 5, 8, 0}, {1, -1, 0, 0}} {
		if _, err := c.data(chunk{body: put(k[0], k[1], k[2], k[3])}); err == nil {
			t.Errorf("%v was read", k)
		}
	}
}

func TestColors(t *testing.T) {
	spot := func(n string, tint float64, alt scene.Color) scene.Color {
		return scene.Color{Kind: scene.Spot, SpotName: n, Tint: tint, V: alt.V}
	}
	for s, want := range map[string]scene.Color{
		"CMYK,USER,10,20,30,40,100,0000":  cmyk(.1, .2, .3, .4),
		"CMYK255,USER,255,0,51,0,100,000": cmyk(1, 0, .2, 0),
		"RGB255,USER,255,0,51,100,000":    rgb(1, 0, .2),
		"GRAY255,USER,51,100,000":         gray(.2),
		"SPOT,USER,1,50,00-11,~,CutContour : 0 255 0 0,1,CMYK255,USER,0,255,0,0,100,00,~,00-11,CutContour": spot("CutContour", .5, cmyk(0, 1, 0, 0)),
	} {
		if c, ok := parseColorString(s); !ok || c != want {
			t.Errorf("%s: %+v", s, c)
		}
	}
	for _, s := range []string{"", ",", "CMYK", "CMYK,USER,1", "SPOT", "SPOT,1,2,3,4,5", "XYZ,1,2,3"} {
		if c, ok := parseColorString(s); ok && c.SpotName == "" {
			t.Errorf("%q gave %+v", s, c)
		}
	}
	c, ok := readColorList(newRd(spotList("CutContour2", 40, 0x00640000)), 0).color(nil)
	if !ok || c != spot("CutContour2", .4, cmyk(0, 0, 1, 0)) {
		t.Errorf("binary spot %+v", c)
	}
	pal := parseDocPalette([]byte(`<palette><colorspaces><cs name="Gold" fixedID="7"><color cs="LAB" tints="1,.5,.5"/><color cs="CMYK" tints="0,.5,1,0"/></cs></colorspaces></palette>`))
	l := colorList{index: -1, tint: -1, has: true, model: modelSpot, value: 100<<16 | 7}
	if c, ok := l.color(pal); !ok || c != spot("Gold", 1, cmyk(0, .5, 1, 0)) {
		t.Errorf("palette spot %+v", c)
	}
}

func boxOf(t *testing.T, p *path, x0, y0, x1, y1 float64) {
	t.Helper()
	if b := bounds(p.segs); !close2(b.x0, x0) || !close2(b.y0, y0) || !close2(b.x1, x1) || !close2(b.y1, y1) {
		t.Errorf("box %+v, want %v %v %v %v", b, x0, y0, x1, y1)
	}
}

// area of a closed path, curves cut into short lines.
func area(s []scene.Seg) float64 {
	var pts []scene.Point
	var c scene.Point
	for _, g := range s {
		switch g.Kind {
		case scene.CurveTo:
			for i := 1; i <= 64; i++ {
				t := float64(i) / 64
				u := 1 - t
				f := func(a, b, d, e float64) float64 { return u*u*u*a + 3*u*u*t*b + 3*u*t*t*d + t*t*t*e }
				pts = append(pts, scene.Point{X: f(c.X, g.P[0].X, g.P[1].X, g.P[2].X), Y: f(c.Y, g.P[0].Y, g.P[1].Y, g.P[2].Y)})
			}
			c = g.P[2]
		case scene.MoveTo, scene.LineTo:
			c = g.P[0]
			pts = append(pts, c)
		}
	}
	a := 0.0
	for i, p := range pts {
		q := pts[(i+1)%len(pts)]
		a += p.X*q.Y - q.X*p.Y
	}
	return math.Abs(a) / 2
}

func TestShapes(t *testing.T) {
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 0.002*math.Abs(want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	q := math.Pi / 4 * 100 // a quarter circle of radius 10
	for k, want := range map[byte]float64{0: 5000 - 4*(100-q), 1: 5000 - 4*q, 2: 5000 - 4*50} {
		p := roundRect(100, -50, 1, 1, [4]float64{10, 10, 10, 10}, [4]byte{k, k, k, k})
		boxOf(t, p, 0, -50, 100, 0)
		near(fmt.Sprint("corner kind ", k), area(p.segs), want)
	}
	boxOf(t, arc(20, 10, 0, 0, false), 0, 0, 20, 10)
	near("ellipse", area(arc(20, 10, 1, 1, false).segs), math.Pi*50)
	pie := arc(20, 20, 0, math.Pi/2, true)
	near("pie", area(pie.segs), q)
	if !isClosed(pie.segs) || isClosed(arc(20, 20, 0, 1, false).segs) {
		t.Error("a pie is closed, an arc is open")
	}
	side := &path{}
	a := math.Pi / 6
	side.move(math.Cos(a), math.Sin(a))
	side.line(math.Cos(a-math.Pi/3), math.Sin(a-math.Pi/3))
	hex := repeatSide(side.segs, 6, 1, scene.Matrix{A: 10, D: 10})
	near("hexagon", area(hex.segs), 1.5*math.Sqrt(3)*100)
	if len(subpaths(hex.segs)) != 1 {
		t.Error("the hexagon has more than one part")
	}

	// a spline of four points is one curve with these control points
	sp := &path{}
	pts := []scene.Point{{X: 0, Y: 0}, {X: 1, Y: 5}, {X: 4, Y: 5}, {X: 9, Y: 0}}
	sp.move(0, 0)
	bspline(sp, pts)
	if len(sp.segs) != 2 || !close2(sp.segs[1].P[0].X, 1) || !close2(sp.segs[1].P[1].X, 4) || !close2(sp.segs[1].P[2].X, 9) {
		t.Errorf("spline %+v", sp.segs)
	}
	round := &path{}
	closedSpline(round, []scene.Point{{X: 1, Y: 1}, {X: -1, Y: 1}, {X: -1, Y: -1}, {X: 1, Y: -1}})
	if !isClosed(round.segs) || len(round.segs) != 6 {
		t.Errorf("closed spline %+v", round.segs)
	}
	boxOf(t, round, -11.0/12, -11.0/12, 11.0/12, 11.0/12)
}

func TestGradientPlacement(t *testing.T) {
	b := newBuilder(&container{})
	g := &gradient{kind: 1, stops: []gradStop{{off: 0, mid: .25, alpha: 1, c: gray(0)}, {off: 1, mid: .5, alpha: 1, c: gray(1)}}}
	lb := box{0, 0, 10, 20}
	g.edge = .1
	f := b.gradient(g, lb, scene.Identity)
	if !close2(f.P0.X, 1) || !close2(f.P1.X, 9) || !close2(f.P0.Y, 10) || !close2(f.P1.Y, 10) {
		t.Errorf("edge offset: %v %v", f.P0, f.P1)
	}
	if len(f.Stops) != 3 || !close2(f.Stops[1].Offset, .25) || f.Stops[1].Color != gray(.5) {
		t.Errorf("midpoint: %+v", f.Stops)
	}
	// slanted object: the axis stays at right angles to the lines of equal colour
	m := scene.Matrix{A: 1, C: 1, D: 1}
	g.edge = 0
	f = b.gradient(g, lb, m)
	at := func(p scene.Point) float64 {
		dx, dy := f.P1.X-f.P0.X, f.P1.Y-f.P0.Y
		return ((p.X-f.P0.X)*dx + (p.Y-f.P0.Y)*dy) / (dx*dx + dy*dy)
	}
	for _, y := range []float64{0, 20} {
		if !close2(at(m.Apply(scene.Point{X: 0, Y: y})), 0) || !close2(at(m.Apply(scene.Point{X: 10, Y: y})), 1) {
			t.Errorf("slanted gradient %v %v", f.P0, f.P1)
		}
	}
	g.kind = 2
	f = b.gradient(g, lb, scene.Identity)
	if f.Kind != scene.Radial || !close2(math.Hypot(f.P1.X-f.P0.X, f.P1.Y-f.P0.Y), math.Hypot(5, 10)) || f.Stops[0].Color != gray(1) {
		t.Errorf("radial %+v", f)
	}
}

func TestBitmaps(t *testing.T) {
	head := func(model, w, h, bpp int, extra, pix []byte) []byte {
		return put(make([]byte, 50), model, 1, w, h, 1, bpp, len(pix)/h, len(pix), make([]byte, 32), extra, pix)
	}
	for _, c := range []struct {
		name        string
		b           []byte
		comps, bits int
		mono        bool
		pix         []byte
	}{
		{"cmyk", head(3, 1, 2, 32, nil, []byte{1, 2, 3, 4, 5, 6, 7, 8}), 4, 8, false, []byte{5, 6, 7, 8, 1, 2, 3, 4}},
		{"gray", head(5, 3, 1, 8, nil, []byte{1, 2, 3, 0}), 1, 8, false, []byte{1, 2, 3}},
		{"mono", head(6, 3, 1, 1, nil, []byte{0x5f, 0, 0, 0}), 1, 1, true, []byte{0xa0}},
		{"palette", head(1, 2, 1, 4, []byte{0, 0, 2, 0, 1, 2, 3, 4, 5, 6}, []byte{0x10, 0, 0, 0}), 3, 8, false, []byte{6, 5, 4, 3, 2, 1}},
	} {
		img := &scene.ImageData{}
		mono, _, err := decodeBitmap(c.b, img)
		if err != nil || mono != c.mono || img.Comps != c.comps || img.Bits != c.bits || !bytes.Equal(img.Pix, c.pix) {
			t.Errorf("%s: %v %v %+v", c.name, mono, err, img)
		}
		for i := range c.b {
			decodeBitmap(c.b[:i], &scene.ImageData{})
		}
	}
	if _, _, err := decodeBitmap(head(1, 100000, 100000, 24, nil, make([]byte, 400000)), &scene.ImageData{}); err == nil {
		t.Error("a cut off picture was read")
	}
}

func TestStyleSheet(t *testing.T) {
	b := newBuilder(&container{})
	b.sheet = parseStyleSheet([]byte(`{"style":{"~graphic~":{"outline":{"width":"0","color":"CMYK,USER,0,0,0,100"}},
		"Cut":{"fill":{"type":"1","primaryColor":"RGB255,USER,255,0,0,100"},"outline":{"width":"2540","behindFill":"1"}}}}`))
	s := b.objectStyle(object{args: map[uint32][]byte{0xc8: append(wide("Cut"), 0, 0)}})
	if s.fill == nil || s.fill.c1 != rgb(1, 0, 0) || !s.line.visible() || !close2(s.line.width, .72) || s.line.color != black || s.line.typ&0x10 == 0 {
		t.Errorf("style %+v %+v", s.fill, s.line)
	}
	js := `{"outline":{"type":"0","width":"0"}}`
	s = b.objectStyle(object{args: map[uint32][]byte{0xc9: append(put(1, len(js)), js...)}})
	if s.line.visible() {
		t.Error("width 0 means no outline")
	}
}

// TestSampleFiles uses private drawings that are not part of this repository. It runs only when
// CDR_SAMPLES names the folder that holds them.
func TestSampleFiles(t *testing.T) {
	dir := os.Getenv("CDR_SAMPLES")
	if dir == "" {
		t.Skip("CDR_SAMPLES is not set")
	}
	for _, c := range []struct {
		file string
		cut  map[string]int
	}{
		{filepath.Join(dir, "a.cdr"), map[string]int{"CutContour": 1456}},
		{filepath.Join(dir, "b.cdr"), map[string]int{"CutContour": 12, "CutContour2": 25}},
	} {
		if _, err := os.Stat(c.file); err != nil {
			t.Skip("sample files are missing")
		}
		d, err := Open(c.file)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Warnings) > 0 {
			t.Errorf("%s: %d warnings", c.file, len(d.Warnings))
		}
		got := map[string]int{}
		var walk func([]scene.Node)
		walk = func(ns []scene.Node) {
			for _, n := range ns {
				switch x := n.(type) {
				case *scene.Group:
					walk(x.Children)
				case *scene.Path:
					if x.Stroke != nil && x.Stroke.Color.Kind == scene.Spot && strings.HasPrefix(x.Stroke.Color.SpotName, "Cut") {
						got[x.Stroke.Color.SpotName]++
					}
				case *scene.Image:
					if x.Data.W == 0 || len(x.Data.Pix) == 0 {
						t.Error("a picture is empty")
					}
				}
			}
		}
		for _, p := range d.Pages {
			for _, l := range p.Layers {
				walk(l.Children)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(c.cut) {
			t.Errorf("%s: cut lines %v, want %v", c.file, got, c.cut)
		}
		checkBoxes(t, c.file)
	}
}

// checkBoxes compares each object with the box that CorelDRAW stored for it.
func checkBoxes(t *testing.T, file string) {
	c, err := openContainer(file)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	b := newBuilder(c)
	if err := b.run(); err != nil {
		t.Fatal(err)
	}
	seen, bad := 0, 0
	var walk func(cs []chunk)
	walk = func(cs []chunk) {
		for _, k := range cs {
			if !k.list {
				continue
			}
			parts := k.children()
			if k.id != "obj " {
				walk(parts)
				continue
			}
			ob, ok := find(parts, "obbx")
			d, err := c.data(ob)
			if !ok || err != nil || len(d) < 16 {
				continue
			}
			want, have := emptyBox(), emptyBox()
			for r := newRd(d[:16]); r.left() > 0; {
				p := scene.Point{X: float64(r.i32()) * unit, Y: float64(r.i32()) * unit}
				want.add(b.page.Apply(p))
			}
			add := func(q box) {
				have.add(scene.Point{X: q.x0, Y: q.y0})
				have.add(scene.Point{X: q.x1, Y: q.y1})
			}
			for _, n := range b.object(k) {
				switch x := n.(type) {
				case *scene.Path:
					add(bounds(x.Data.Segs))
				case holder:
					im := x.Children[0].(*scene.Image)
					if im.Clip != nil {
						add(bounds(im.Clip.Segs))
						break
					}
					for _, p := range []scene.Point{{}, {X: 1}, {Y: 1}, {X: 1, Y: 1}} {
						have.add(im.M.Apply(p))
					}
				}
			}
			if have.empty() {
				continue
			}
			seen++
			if math.Abs(have.x0-want.x0)+math.Abs(have.y0-want.y0)+math.Abs(have.x1-want.x1)+math.Abs(have.y1-want.y1) > 0.1 {
				bad++
			}
		}
	}
	walk(b.root)
	if seen == 0 || bad > 0 {
		t.Errorf("%s: %d of %d objects do not fit their box", file, bad, seen)
	}
	t.Logf("%s: %d objects fit their box", file, seen-bad)
}
