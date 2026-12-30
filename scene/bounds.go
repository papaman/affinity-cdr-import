package scene

import "math"

// Rect is an axis-parallel box; it is empty when X0 > X1.
type Rect struct{ X0, Y0, X1, Y1 float64 }

func emptyRect() Rect {
	return Rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
}

func (r Rect) Empty() bool { return !(r.X0 <= r.X1 && r.Y0 <= r.Y1) }

func (r *Rect) add(p Point, by float64) {
	if math.IsNaN(p.X+p.Y) || math.IsInf(p.X+p.Y, 0) {
		return
	}
	r.X0, r.Y0 = min(r.X0, p.X-by), min(r.Y0, p.Y-by)
	r.X1, r.Y1 = max(r.X1, p.X+by), max(r.Y1, p.Y+by)
}

func (r *Rect) union(o Rect) {
	if !o.Empty() {
		r.X0, r.Y0 = min(r.X0, o.X0), min(r.Y0, o.Y0)
		r.X1, r.Y1 = max(r.X1, o.X1), max(r.Y1, o.Y1)
	}
}

func (r Rect) intersect(o Rect) Rect {
	return Rect{max(r.X0, o.X0), max(r.Y0, o.Y0), min(r.X1, o.X1), min(r.Y1, o.Y1)}
}

func (d *PathData) bounds(by float64) Rect {
	r := emptyRect()
	for _, s := range d.Segs {
		n := 1
		switch s.Kind {
		case CurveTo:
			n = 3
		case Close:
			n = 0
		}
		for _, p := range s.P[:n] {
			r.add(p, by)
		}
	}
	return r
}

// Bounds returns the box around the nodes. Texts are estimated, a little generously.
func Bounds(nodes []Node) Rect {
	r := emptyRect()
	for _, n := range nodes {
		switch n := n.(type) {
		case *Group:
			b := Bounds(n.Children)
			if n.Clip != nil {
				b = b.intersect(n.Clip.bounds(0))
			}
			r.union(b)
		case *Path:
			by := 0.0
			if n.Stroke != nil {
				by = n.Stroke.Width / 2
				for i := range n.Stroke.Arrows {
					r.union(n.Stroke.Arrows[i].bounds(0))
				}
			}
			if n.Fill != nil || n.Stroke != nil {
				r.union(n.Data.bounds(by))
			}
		case *Image:
			b := emptyRect()
			for _, p := range []Point{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				b.add(n.M.Apply(p), 0)
			}
			if n.Clip != nil {
				b = b.intersect(n.Clip.bounds(0))
			}
			r.union(b)
		case *Text:
			r.union(n.bounds())
		}
	}
	return r
}

func (t *Text) bounds() Rect {
	r := emptyRect()
	if t.Path != nil {
		size := 0.0
		for _, p := range t.Paras {
			for _, s := range p.Spans {
				size = max(size, s.Size)
			}
		}
		return t.Path.bounds(size * math.Sqrt(math.Abs(t.M.A*t.M.D-t.M.B*t.M.C)))
	}
	if t.W > 0 && t.H > 0 {
		for _, p := range []Point{{0, 0}, {t.W, 0}, {0, -t.H}, {t.W, -t.H}} {
			r.add(t.M.Apply(p), 0)
		}
		return r
	}
	y := 0.0
	for _, p := range t.Paras {
		w, size := 0.0, 0.0
		for _, s := range p.Spans {
			w += 0.62 * s.Size * float64(len([]rune(s.Text)))
			size = max(size, s.Size)
		}
		x := 0.0
		switch p.Align {
		case Center:
			x = -w / 2
		case Right:
			x = -w
		}
		if w > 0 {
			for _, c := range []Point{{x, y + size}, {x + w, y + size}, {x, y - size*0.3}, {x + w, y - size*0.3}} {
				r.add(t.M.Apply(c), 0)
			}
		}
		lh := p.LineHeight
		if lh <= 0 {
			lh = 1.2
		}
		y -= size*lh + p.SpaceBefore + p.SpaceAfter
	}
	return r
}

// ShowAll enlarges every page that has artwork outside it, so that all of it can be seen: Affinity
// hides what lies outside the page, CorelDRAW does not. The original page is kept as an outline on
// a hidden layer.
func ShowAll(doc *Document) {
	for _, p := range doc.Pages {
		r := emptyRect()
		for _, l := range p.Layers {
			if !l.Hidden {
				r.union(Bounds(l.Children))
			}
		}
		const slack = 1.5 // an outline or a rounding error over the edge is no artwork outside
		if r.Empty() || r.X0 >= -slack && r.Y0 >= -slack && r.X1 <= p.Width+slack && r.Y1 <= p.Height+slack {
			continue
		}
		m := 0.01 * max(r.X1-r.X0, r.Y1-r.Y0)
		r = Rect{min(r.X0-m, 0), min(r.Y0-m, 0), max(r.X1+m, p.Width), max(r.Y1+m, p.Height)}
		p.View = &r
		at := func(k SegKind, x, y float64) Seg { return Seg{Kind: k, P: [3]Point{{x, y}}} }
		p.Layers = append(p.Layers, &Layer{Name: "CorelDRAW page", Hidden: true, NoPrint: true, Children: []Node{&Path{
			Name: "CorelDRAW page", Opacity: 1,
			Data: PathData{Segs: []Seg{at(MoveTo, 0, 0), at(LineTo, p.Width, 0), at(LineTo, p.Width, p.Height),
				at(LineTo, 0, p.Height), {Kind: Close}}},
			Stroke: &Stroke{Width: 1, Color: Color{Kind: Gray, V: [4]float64{0.5}}, NibScale: 1, MiterLimit: 10},
		}}})
	}
}
