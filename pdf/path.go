package pdf

import (
	"fmt"
	"math"
	"strings"

	"cdr2affinity/scene"
)

func finite(p scene.Point) scene.Point {
	if math.IsNaN(p.X) || math.IsInf(p.X, 0) {
		p.X = 0
	}
	if math.IsNaN(p.Y) || math.IsInf(p.Y, 0) {
		p.Y = 0
	}
	return p
}

// rect returns the "re" operands of a closed axis-parallel rectangle that keep its first point
// and its direction.
func rect(d *scene.PathData, strict bool) (string, bool) {
	s := d.Segs
	if len(s) < 5 || s[0].Kind != scene.MoveTo || s[len(s)-1].Kind != scene.Close {
		return "", false
	}
	p := []scene.Point{s[0].P[0]}
	for _, x := range s[1 : len(s)-1] {
		if x.Kind != scene.LineTo {
			return "", false
		}
		p = append(p, x.P[0])
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 5e-4 }
	if len(p) == 5 && near(p[4].X, p[0].X) && near(p[4].Y, p[0].Y) {
		p = p[:4]
	}
	if len(p) != 4 {
		return "", false
	}
	a, b := p[0], p[2]
	horizontal := near(p[1].Y, a.Y) && near(p[1].X, b.X) && near(p[3].X, a.X) && near(p[3].Y, b.Y)
	vertical := near(p[1].X, a.X) && near(p[1].Y, b.Y) && near(p[3].Y, a.Y) && near(p[3].X, b.X)
	if !horizontal && (!vertical || strict) || near(a.X, b.X) || near(a.Y, b.Y) {
		return "", false
	}
	return nums(3, a.X, a.Y, b.X-a.X, b.Y-a.Y) + " re", true
}

func (c *content) build(d *scene.PathData, m *scene.Matrix, strict bool) {
	if m == nil {
		if r, ok := rect(d, strict); ok {
			c.op(r)
			return
		}
	}
	f := func(p scene.Point) string {
		if m != nil {
			return nums(4, m.Apply(finite(p)).X, m.Apply(finite(p)).Y)
		}
		return num(p.X) + " " + num(p.Y)
	}
	var start scene.Point
	open := false
	any := false
	for _, s := range d.Segs {
		if s.Kind == scene.MoveTo {
			start, open, any = s.P[0], true, true
			c.op(f(start) + " m")
			continue
		}
		if s.Kind == scene.Close {
			if open {
				c.op("h")
			}
			open = false
			continue
		}
		if !open {
			if !any {
				start = s.P[0]
			}
			c.op(f(start) + " m")
			open, any = true, true
		}
		if s.Kind == scene.LineTo {
			c.op(f(s.P[0]) + " l")
		} else {
			c.op(f(s.P[0]) + " " + f(s.P[1]) + " " + f(s.P[2]) + " c")
		}
	}
	if !any {
		c.op("0 0 0 0 re")
	}
}

func star(d *scene.PathData) string {
	if d.NonZero {
		return ""
	}
	return "*"
}

func (c *content) clip(d *scene.PathData) {
	c.build(d, nil, false)
	c.op("W" + star(d) + " n")
}

// strokeState returns the graphics state with the outline properties set.
func (c *content) strokeState(s *scene.Stroke) gstate {
	st := c.st
	w := s.Width
	if !(w > 0) {
		w = HairlineWidth
	}
	st.stroke = c.color(s.Color, true)
	st.width = dec(max(w, .001), 4) + " w"
	st.cap = fmt.Sprint(min(max(s.Cap, 0), 2), " J")
	st.join = fmt.Sprint(min(max(s.Join, 0), 2), " j")
	if s.Join == 0 {
		m := s.MiterLimit
		if !(m >= 1) {
			m = 10
		}
		st.miter = dec(m, 3) + " M"
	}
	var sum float64
	d := s.Dash
	for _, v := range d {
		if v < 0 || math.IsNaN(v) {
			sum = 0
			break
		}
		sum += v
	}
	if !(sum > 0) {
		d = nil
	}
	st.dash = "[" + nums(3, d...) + "] 0 d"
	return st
}

func (c *content) stroke(s *scene.Stroke) {
	n := c.strokeState(s)
	c.set(&c.st.stroke, n.stroke)
	c.set(&c.st.width, n.width)
	c.set(&c.st.cap, n.cap)
	c.set(&c.st.join, n.join)
	c.set(&c.st.miter, n.miter)
	c.set(&c.st.dash, n.dash)
}

// nib returns the matrix of an elliptical pen.
func nib(s *scene.Stroke) (scene.Matrix, bool) {
	k := s.NibScale
	if !(k > 0) || math.Abs(k-1) < 1e-3 || !(s.Width > 0) {
		return scene.Identity, false
	}
	k = min(max(k, .02), 50)
	sn, cs := math.Sincos(s.NibAngle * math.Pi / 180)
	r := scene.Matrix{A: cs, B: sn, C: -sn, D: cs}
	return scene.Matrix{A: cs, B: -sn, C: sn, D: cs}.Then(scene.Matrix{A: 1, D: k}).Then(r), true
}

func invert(m scene.Matrix) (scene.Matrix, bool) {
	d := m.A*m.D - m.B*m.C
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return m, false
	}
	return scene.Matrix{A: m.D / d, B: -m.B / d, C: -m.C / d, D: m.A / d,
		E: (m.C*m.F - m.D*m.E) / d, F: (m.B*m.E - m.A*m.F) / d}, true
}

// simplify turns degenerate gradients into solid fills.
func simplify(f *scene.Fill) *scene.Fill {
	if f == nil || f.Kind == scene.Solid {
		return f
	}
	if f.Kind == scene.Bitmap {
		if _, ok := invert(f.TileM); f.Image == nil || !ok {
			return nil
		}
		return f
	}
	if len(f.Stops) == 0 {
		return &scene.Fill{Color: f.Color}
	}
	last := f.Stops[len(f.Stops)-1]
	same := true
	for _, s := range f.Stops {
		same = same && s.Color == last.Color && s.Opacity == last.Opacity
	}
	point := math.Hypot(f.P1.X-f.P0.X, f.P1.Y-f.P0.Y) < 1e-6
	if (same || point) && last.Opacity == 1 {
		return &scene.Fill{Color: last.Color}
	}
	if len(f.Stops) == 1 || point {
		g := *f
		g.Stops = []scene.Stop{last, last}
		g.Stops[0].Offset, g.Stops[1].Offset = 0, 1
		return &g
	}
	return f
}

// opacities returns the shared opacity of all stops, or varies = true.
func opacities(f *scene.Fill) (o float64, varies bool) {
	if f == nil || f.Kind == scene.Solid || f.Kind == scene.Bitmap {
		return 1, false
	}
	o = clamp(f.Stops[0].Opacity)
	for _, s := range f.Stops {
		if clamp(s.Opacity) != o {
			return 1, true
		}
	}
	return o, false
}

// flat returns a solid fill when all stops have the same colour and differ in opacity at most.
func flat(f *scene.Fill) *scene.Fill {
	if f == nil || f.Kind == scene.Solid || f.Kind == scene.Bitmap {
		return f
	}
	for _, s := range f.Stops {
		if s.Color != f.Stops[0].Color {
			return f
		}
	}
	return &scene.Fill{Color: f.Stops[0].Color}
}

func (c *content) path(p *scene.Path) {
	fade, stroke := simplify(p.Fill), p.Stroke
	fo, varies := opacities(fade)
	fill := flat(fade) // fade keeps the opacities
	key := alpha(p.Opacity, p.Blend)
	seeThrough := key != gsKey{}
	key.opF, key.opS = p.OverprintFill, p.OverprintLine
	// Fills that are painted as several objects.
	special := fill != nil && fill.Kind > scene.Radial || fill != nil && fill.Kind != scene.Solid && Gradients == GradientClip
	both := fill != nil && stroke != nil
	behind := p.StrokeBehind && both && stroke.Width > StrokeBehindMax
	arrows := stroke != nil && len(stroke.Arrows) > 0
	split := both && (behind || varies || fo != 1)
	if !special && !split && !arrows && !varies && !(both && seeThrough && UnitForm) {
		if fo != 1 {
			key.opacity = alpha((1-key.opacity)*fo, "").opacity
		}
		c.gs(key)
		c.simple(&p.Data, fill, stroke)
		return
	}
	heads := func(c *content) {
		if len(stroke.Arrows) > 0 { // filled, but part of the outline
			c.gs(gsKey{opF: p.OverprintLine, opS: p.OverprintLine})
		}
		for i := range stroke.Arrows {
			c.simple(&stroke.Arrows[i], &scene.Fill{Color: stroke.Color}, nil)
		}
	}
	inside := func(c *content, k gsKey) {
		k.opacity = alpha((1-k.opacity)*fo, "").opacity
		if varies {
			b := area(&p.Data)
			b = scene.Rect{X0: b.X0 - 1, Y0: b.Y0 - 1, X1: b.X1 + 1, Y1: b.Y1 + 1}
			c.push()
			defer c.pop()
			// The mask takes the place of the object's own opacity in one graphics state.
			k.smask = ref(c.w.form("/S/Transparency/CS/DeviceGray", b, func(m *content) { m.maskFill(fade, b) }))
		}
		// The parts of a special fill overlap: they get opacity and blend mode together.
		if special && (stroke == nil || varies || fo != 1) {
			over := gsKey{opF: k.opF, opS: k.opS}
			k.opF, k.opS = false, false
			c.group(k, func(g *content) { g.gs(over); g.fill(&p.Data, fill) })
			return
		}
		c.gs(k)
		c.fill(&p.Data, fill)
	}
	if stroke == nil {
		inside(c, key)
		return
	}
	// More than one object: keep them together in a group that carries opacity and blend mode.
	base := gsKey{opF: key.opF, opS: key.opS}
	key.opF, key.opS = false, false
	c.group(key, func(g *content) {
		switch {
		case fill == nil || !special && !split:
			g.gs(base)
			g.simple(&p.Data, fill, stroke)
			heads(g)
		case behind:
			g.gs(base)
			g.simple(&p.Data, nil, stroke)
			heads(g)
			inside(g, base)
		default:
			inside(g, base)
			g.gs(base)
			g.simple(&p.Data, nil, stroke)
			heads(g)
		}
	})
}

// maskFill paints the opacity of a gradient as gray over the box.
func (c *content) maskFill(f *scene.Fill, b scene.Rect) {
	g := *f
	g.Stops = nil
	for _, s := range f.Stops {
		g.Stops = append(g.Stops, scene.Stop{Offset: s.Offset, Opacity: 1,
			Color: scene.Color{Kind: scene.Gray, V: [4]float64{clamp(s.Opacity)}}})
	}
	c.fill(box(b.X0, b.Y0, b.X1, b.Y1), &g)
}

func box(x0, y0, x1, y1 float64) *scene.PathData {
	return polygon(scene.Point{X: x0, Y: y0}, scene.Point{X: x1, Y: y0}, scene.Point{X: x1, Y: y1}, scene.Point{X: x0, Y: y1})
}

func polygon(p ...scene.Point) *scene.PathData {
	d := &scene.PathData{NonZero: true}
	for i, q := range p {
		k := scene.LineTo
		if i == 0 {
			k = scene.MoveTo
		}
		d.Segs = append(d.Segs, scene.Seg{Kind: k, P: [3]scene.Point{q}})
	}
	d.Segs = append(d.Segs, scene.Seg{Kind: scene.Close})
	return d
}

// simple paints one object: fill (solid, linear or radial) and stroke together.
func (c *content) simple(d *scene.PathData, f *scene.Fill, s *scene.Stroke) {
	op := "n"
	var inv *scene.Matrix
	if s != nil {
		op = "S"
		if m, ok := nib(s); ok {
			if NibTransform {
				i, _ := invert(m)
				inv = &i
				c.push()
				c.op(matrix(m) + " cm")
			} else {
				t := *s
				t.Width *= math.Sqrt(min(s.NibScale, 50))
				s = &t
			}
		}
		c.stroke(s)
	}
	if f != nil {
		c.set(&c.st.fill, c.paint(f))
		op = "f" + star(d)
		if s != nil {
			op = "B" + star(d)
		}
	}
	c.build(d, inv, s != nil && len(s.Dash) > 0)
	c.op(op)
	if inv != nil {
		c.pop()
	}
}

func dir(a, b scene.Point) (ux, uy, r float64) {
	dx, dy := b.X-a.X, b.Y-a.Y
	r = math.Hypot(dx, dy)
	return dx / r, dy / r, r
}

// fill paints every kind of fill, if needed as more than one object.
func (c *content) fill(d *scene.PathData, f *scene.Fill) {
	switch f.Kind {
	case scene.Linear, scene.Radial:
		if Gradients == GradientPattern {
			break
		}
		c.push()
		c.clip(d)
		c.op("/" + c.intern("Shading", "S", c.shading(f)) + " sh")
		c.pop()
		return
	case scene.Square:
		c.square(d, f)
		return
	case scene.Conical:
		c.conical(d, f)
		return
	case scene.Bitmap:
		c.tiles(d, f)
		return
	}
	c.simple(d, f, nil)
}

// square is exact: the object gets a mirrored linear gradient, and a clipped bow tie on top of it
// gets the same gradient turned by 90 degrees.
func (c *content) square(d *scene.PathData, f *scene.Fill) {
	ux, uy, r := dir(f.P0, f.P1)
	half := func(x, y float64) *scene.Fill {
		g := &scene.Fill{Kind: scene.Linear, P0: scene.Point{X: f.P0.X - x*r, Y: f.P0.Y - y*r}, P1: scene.Point{X: f.P0.X + x*r, Y: f.P0.Y + y*r}}
		for i := len(f.Stops) - 1; i >= 0; i-- {
			s := f.Stops[i]
			s.Offset = (1 - s.Offset) / 2
			g.Stops = append(g.Stops, s)
		}
		for _, s := range f.Stops {
			s.Offset = (1 + s.Offset) / 2
			g.Stops = append(g.Stops, s)
		}
		return g
	}
	c.fill(d, half(ux, uy))
	l := reach(d, f.P0) * 1.5
	at := func(a, b float64) scene.Point {
		return scene.Point{X: f.P0.X + l*(a*ux-b*uy), Y: f.P0.Y + l*(a*uy+b*ux)}
	}
	t := polygon(f.P0, at(1, 1), at(-1, 1))
	t.Segs = append(t.Segs, polygon(f.P0, at(-1, -1), at(1, -1)).Segs...)
	c.push()
	c.clip(d)
	c.fill(t, half(-uy, ux))
	c.pop()
}

// reach is the distance from p to the farthest point of the path.
func reach(d *scene.PathData, p scene.Point) float64 {
	r := 1.0
	for _, s := range d.Segs {
		n := 1
		if s.Kind == scene.CurveTo {
			n = 3
		} else if s.Kind == scene.Close {
			n = 0
		}
		for _, q := range s.P[:n] {
			r = max(r, math.Hypot(q.X-p.X, q.Y-p.Y))
		}
	}
	return r
}

// conical: P1 lies in the direction of offset 1, the opposite direction has offset 0, and both
// sides are mirrored, as in CorelDRAW. It is a stack of solid fans, each a bit narrower than the
// one below, so that no gaps show between the steps.
func (c *content) conical(d *scene.PathData, f *scene.Fill) {
	stops := common(f.Stops)
	n := max(ConicSteps, 2)
	c.simple(d, &scene.Fill{Color: at(stops, .5/float64(n))}, nil)
	ux, uy, _ := dir(f.P0, f.P1)
	l := reach(d, f.P0) * 1.5
	c.push()
	c.clip(d)
	prev := ""
	for i := 1; i < n; i++ {
		col := c.color(at(stops, (float64(i)+.5)/float64(n)), false)
		if col == prev {
			continue
		}
		prev = col
		a := math.Pi * (1 - float64(i)/float64(n)) // half angle of the fan around P1
		k := int(a/(math.Pi/4)) + 1
		pts := []scene.Point{f.P0}
		for j := -k; j <= k; j++ {
			sn, cs := math.Sincos(a * float64(j) / float64(k))
			pts = append(pts, scene.Point{X: f.P0.X + l*(cs*ux-sn*uy), Y: f.P0.Y + l*(cs*uy+sn*ux)})
		}
		c.set(&c.st.fill, col)
		c.build(polygon(pts...), nil, false)
		c.op("f")
	}
	c.pop()
}

func (c *content) tiles(d *scene.PathData, f *scene.Fill) {
	inv, _ := invert(f.TileM)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range d.Segs {
		n := map[scene.SegKind]int{scene.MoveTo: 1, scene.LineTo: 1, scene.CurveTo: 3}[s.Kind]
		for _, p := range s.P[:n] {
			q := inv.Apply(p)
			x0, y0, x1, y1 = min(x0, q.X), min(y0, q.Y), max(x1, q.X), max(y1, q.Y)
		}
	}
	if !(x1 >= x0) {
		return
	}
	x0, y0, x1, y1 = math.Floor(x0+1e-6), math.Floor(y0+1e-6), math.Ceil(x1-1e-6), math.Ceil(y1-1e-6)
	im := f.Image
	// with huge numbers x++ would change nothing and the loops would not end
	if (x1-x0)*(y1-y0) <= float64(TileImages) && max(-x0, -y0, x1, y1) < 1e9 {
		c.push()
		c.clip(d)
		if im.Mask {
			c.set(&c.st.fill, c.color(im.MaskColor, false))
		}
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				c.put(im, scene.Matrix{A: 1, D: 1, E: x, F: y}.Then(f.TileM))
			}
		}
		c.pop()
		return
	}
	var body strings.Builder
	t := c.w.newContent()
	if im.Mask {
		t.set(&t.st.fill, t.color(im.MaskColor, false))
	}
	t.put(im, scene.Identity)
	data := t.finish()
	id := c.w.alloc()
	fmt.Fprintf(&body, "/PatternType 1/PaintType 1/TilingType 1/BBox[0 0 1 1]/XStep 1/YStep 1/Matrix[%s]/Resources%s/Filter/FlateDecode",
		matrix(f.TileM), t.resources())
	c.w.stream(id, body.String(), data)
	n := c.w.name("P")
	c.use("Pattern", n, ref(id))
	c.set(&c.st.fill, "/Pattern cs /"+n+" scn")
	c.build(d, nil, false)
	c.op("f" + star(d))
}
