// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"math"

	"cdr2affinity/scene"
)

const kappa = 0.5522847498307936 // control distance for a quarter circle

type path struct{ segs []scene.Seg }

func (p *path) move(x, y float64) {
	p.segs = append(p.segs, scene.Seg{Kind: scene.MoveTo, P: [3]scene.Point{{X: x, Y: y}}})
}

func (p *path) line(x, y float64) {
	p.segs = append(p.segs, scene.Seg{Kind: scene.LineTo, P: [3]scene.Point{{X: x, Y: y}}})
}

func (p *path) curve(a, b, c scene.Point) {
	p.segs = append(p.segs, scene.Seg{Kind: scene.CurveTo, P: [3]scene.Point{a, b, c}})
}

func (p *path) close() {
	if n := len(p.segs); n > 0 && p.segs[n-1].Kind != scene.Close {
		p.segs = append(p.segs, scene.Seg{Kind: scene.Close})
	}
}

func transformSegs(s []scene.Seg, m scene.Matrix) []scene.Seg {
	out := make([]scene.Seg, len(s))
	for i, g := range s {
		switch g.Kind {
		case scene.CurveTo:
			g.P[0], g.P[1], g.P[2] = m.Apply(g.P[0]), m.Apply(g.P[1]), m.Apply(g.P[2])
		case scene.MoveTo, scene.LineTo:
			g.P[0] = m.Apply(g.P[0])
		}
		out[i] = g
	}
	return out
}

func segEnd(s scene.Seg) scene.Point {
	if s.Kind == scene.CurveTo {
		return s.P[2]
	}
	return s.P[0]
}

// subpaths splits a path at its MoveTo segments.
func subpaths(s []scene.Seg) [][]scene.Seg {
	var out [][]scene.Seg
	start := 0
	for i, g := range s {
		if g.Kind == scene.MoveTo && i > start {
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func isClosed(s []scene.Seg) bool { return len(s) > 0 && s[len(s)-1].Kind == scene.Close }

func anyClosed(s []scene.Seg) bool {
	for _, g := range s {
		if g.Kind == scene.Close {
			return true
		}
	}
	return false
}

type box struct{ x0, y0, x1, y1 float64 }

func emptyBox() box { return box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)} }

func (b *box) add(p scene.Point) {
	b.x0, b.y0 = math.Min(b.x0, p.X), math.Min(b.y0, p.Y)
	b.x1, b.y1 = math.Max(b.x1, p.X), math.Max(b.y1, p.Y)
}

func (b box) empty() bool { return !(b.x0 <= b.x1 && b.y0 <= b.y1) }

// bounds gives the exact bounding box of a path.
func bounds(s []scene.Seg) box {
	b := emptyBox()
	var cur, start scene.Point
	for _, g := range s {
		switch g.Kind {
		case scene.MoveTo:
			cur, start = g.P[0], g.P[0]
			b.add(cur)
		case scene.LineTo:
			cur = g.P[0]
			b.add(cur)
		case scene.CurveTo:
			b.add(g.P[2])
			at := func(t float64) scene.Point {
				u := 1 - t
				c0, c1, c2, c3 := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
				return scene.Point{
					X: c0*cur.X + c1*g.P[0].X + c2*g.P[1].X + c3*g.P[2].X,
					Y: c0*cur.Y + c1*g.P[0].Y + c2*g.P[1].Y + c3*g.P[2].Y}
			}
			for _, d := range [2][4]float64{
				{cur.X, g.P[0].X, g.P[1].X, g.P[2].X}, {cur.Y, g.P[0].Y, g.P[1].Y, g.P[2].Y}} {
				a := -d[0] + 3*d[1] - 3*d[2] + d[3]
				h := d[0] - 2*d[1] + d[2]
				c := d[1] - d[0]
				var ts [2]float64
				if math.Abs(a) < 1e-12 {
					if h != 0 {
						ts[0] = -c / (2 * h)
					}
				} else if q := h*h - a*c; q >= 0 {
					q = math.Sqrt(q)
					ts = [2]float64{(-h + q) / a, (-h - q) / a}
				}
				for _, t := range ts {
					if t > 0 && t < 1 {
						b.add(at(t))
					}
				}
			}
			cur = g.P[2]
		case scene.Close:
			cur = start
		}
	}
	return b
}

// readPoints reads n coordinate pairs followed by n node type bytes.
func readPoints(r *rd, n int) ([]scene.Point, []byte) {
	if n <= 0 || n > r.left()/9 {
		if n > 0 {
			r.bad = true
		}
		n = min(max(n, 0), r.left()/9)
	}
	pts := make([]scene.Point, n)
	for i := range pts {
		pts[i] = scene.Point{X: float64(r.i32()) * unit, Y: float64(r.i32()) * unit}
	}
	return pts, r.take(n)
}

// nodesToPath builds a path from CorelDRAW nodes. Bits of the type: 0x08 belongs to a closed
// path, 0x40 line, 0x80 curve, both: control point.
func nodesToPath(pts []scene.Point, types []byte) *path {
	p := &path{}
	var ctl []scene.Point
	var start, last scene.Point
	startFlag, endFlag, open := false, false, false
	finish := func() {
		if open && (endFlag || startFlag || start == last) {
			p.close()
		}
		if open && len(p.segs) > 0 && p.segs[len(p.segs)-1].Kind == scene.MoveTo {
			p.segs = p.segs[:len(p.segs)-1] // a lone point
		}
		open = false
	}
	for i, t := range types {
		if i >= len(pts) {
			break
		}
		q := pts[i]
		switch t & 0xc0 {
		case 0:
			finish()
			p.move(q.X, q.Y)
			start, startFlag, open = q, t&8 != 0, true
			ctl = ctl[:0]
			last, endFlag = q, false
		case 0x40:
			if !open {
				p.move(q.X, q.Y)
				start, startFlag, open = q, false, true
			} else {
				p.line(q.X, q.Y)
			}
			ctl = ctl[:0]
			last, endFlag = q, t&8 != 0
		case 0x80:
			switch {
			case !open:
				p.move(q.X, q.Y)
				start, startFlag, open = q, false, true
			case len(ctl) >= 2:
				p.curve(ctl[0], ctl[1], q)
			default:
				p.line(q.X, q.Y)
			}
			ctl = ctl[:0]
			last, endFlag = q, t&8 != 0
		default:
			ctl = append(ctl, q)
		}
	}
	if open && start == last && len(p.segs) > 0 && p.segs[len(p.segs)-1].Kind == scene.MoveTo {
		p.segs = p.segs[:len(p.segs)-1]
		open = false
	}
	finish()
	return p
}

func readCurve(b []byte) (*path, bool) {
	r := newRd(b)
	n := int(r.u32())
	if n < 0 || n > r.left()/9 {
		n &= 0xffff
	}
	pts, types := readPoints(r, n)
	return nodesToPath(pts, types), !r.bad
}

// readPathObject reads the geometry of object type 0x25.
func readPathObject(b []byte) (*path, bool) {
	r := newRd(b)
	r.skip(4)
	n := int(r.u16()) + int(r.u16())
	r.skip(16)
	pts, types := readPoints(r, n)
	return nodesToPath(pts, types), !r.bad
}

func readRectangle(b []byte) (*path, bool) {
	r := newRd(b)
	w, h := r.f64()*unit, r.f64()*unit
	sx, sy := r.f64(), r.f64()
	if sx == 0 {
		sx = 1
	}
	if sy == 0 {
		sy = 1
	}
	sx, sy = math.Abs(sx), math.Abs(sy)
	relative := r.u8() == 0
	r.skip(7)
	if r.bad {
		return &path{}, false
	}
	// stored: right-top, right-bottom, left-bottom, left-top
	var rad [4]float64
	var kind [4]byte
	for i := range rad {
		rad[i] = r.f64()
		kind[i] = r.u8()
		r.skip(15)
	}
	short := math.Min(math.Abs(w*sx), math.Abs(h*sy)) / 2
	for i := range rad {
		if relative {
			rad[i] *= short
		} else {
			rad[i] *= unit
		}
		if !(rad[i] > 0) {
			rad[i] = 0
		}
	}
	return roundRect(w, h, sx, sy, rad, kind), true
}

// roundRect draws a rectangle from 0,0 to w,h. rad: corners at (w,0), (w,h), (0,h), (0,0) before
// the scaling sx, sy that the object transform adds later.
func roundRect(w, h, sx, sy float64, rad [4]float64, kind [4]byte) *path {
	p := &path{}
	// going round: 0,0 -> 0,h -> w,h -> w,0
	corner := [4]scene.Point{{X: 0, Y: 0}, {X: 0, Y: h}, {X: w, Y: h}, {X: w, Y: 0}}
	order := [4]int{3, 2, 1, 0}
	dir := func(a, b scene.Point) scene.Point {
		return scene.Point{X: sign(b.X - a.X), Y: sign(b.Y - a.Y)}
	}
	for i := 0; i < 4; i++ {
		c, prev, next := corner[i], corner[(i+3)%4], corner[(i+1)%4]
		k := order[i]
		dx, dy := rad[k]/sx, rad[k]/sy
		dx, dy = math.Min(dx, math.Abs(w)), math.Min(dy, math.Abs(h))
		at := func(d scene.Point, f float64) scene.Point {
			return scene.Point{X: c.X + d.X*dx*f, Y: c.Y + d.Y*dy*f}
		}
		dp, dn := dir(c, prev), dir(c, next)
		a, b := at(dp, 1), at(dn, 1)
		if i == 0 {
			p.move(a.X, a.Y)
		} else {
			p.line(a.X, a.Y)
		}
		if rad[k] == 0 {
			continue
		}
		switch kind[k] {
		case 1: // scallop: a quarter circle round the corner itself
			p.curve(
				scene.Point{X: a.X + dn.X*dx*kappa, Y: a.Y + dn.Y*dy*kappa},
				scene.Point{X: b.X + dp.X*dx*kappa, Y: b.Y + dp.Y*dy*kappa}, b)
		case 2:
			p.line(b.X, b.Y)
		default:
			p.curve(at(dp, 1-kappa), at(dn, 1-kappa), b)
		}
	}
	p.close()
	return p
}

func sign(v float64) float64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

func readEllipse(b []byte) (*path, bool) {
	r := newRd(b)
	w, h := float64(r.i32())*unit, float64(r.i32())*unit
	a1 := float64(r.i32()) / 1e6 * math.Pi / 180
	a2 := float64(r.i32()) / 1e6 * math.Pi / 180
	pie := r.u32() != 0
	if r.bad {
		return &path{}, false
	}
	return arc(w, h, a1, a2, pie), true
}

// arc draws an ellipse in the box from 0,0 to w,h. Equal angles give the whole ellipse.
func arc(w, h, a1, a2 float64, pie bool) *path {
	cx, cy, rx, ry := w/2, h/2, math.Abs(w)/2, math.Abs(h)/2
	norm := func(a float64) float64 {
		a = math.Mod(a, 2*math.Pi)
		if a < 0 {
			a += 2 * math.Pi
		}
		return a
	}
	a1, a2 = norm(a1), norm(a2)
	full := math.Abs(a1-a2) < 1e-6
	if full {
		a2 = a1 + 2*math.Pi
	} else if a2 < a1 {
		a2 += 2 * math.Pi
	}
	p := &path{}
	n := int(math.Ceil((a2-a1)/(math.Pi/2) - 1e-9))
	step := (a2 - a1) / float64(n)
	k := 4.0 / 3 * math.Tan(step/4)
	at := func(a float64) (pt, tan scene.Point) {
		s, c := math.Sincos(a)
		// CorelDRAW counts the angle against the y axis of the object
		return scene.Point{X: cx + rx*c, Y: cy - ry*s}, scene.Point{X: -rx * s, Y: -ry * c}
	}
	p0, t0 := at(a1)
	p.move(p0.X, p0.Y)
	for i := 1; i <= n; i++ {
		p1, t1 := at(a1 + step*float64(i))
		if full && i == n {
			p1 = p.segs[0].P[0]
		}
		p.curve(scene.Point{X: p0.X + k*t0.X, Y: p0.Y + k*t0.Y}, scene.Point{X: p1.X - k*t1.X, Y: p1.Y - k*t1.Y}, p1)
		p0, t0 = p1, t1
	}
	if full {
		p.close()
	} else if pie {
		p.line(cx, cy)
		p.close()
	}
	return p
}

// readPolygon reads object type 0x14: one side of the polygon in geom, repeated as args 0x2af8 says.
func readPolygon(geom, tr []byte) (*path, bool) {
	r := newRd(geom)
	n := int(r.u32())
	if n < 0 || n > r.left()/9 {
		n &= 0xffff
	}
	pts, types := readPoints(r, n)
	side := nodesToPath(pts, types)
	if r.bad || len(side.segs) == 0 {
		return side, false
	}
	t := newRd(tr)
	angles := int(t.u32())
	next := int(t.u32())
	if next <= 1 {
		next = int(t.u32())
	} else {
		t.skip(4)
	}
	t.skip(4)
	rx, ry := t.f64(), t.f64()
	cx, cy := float64(t.i32())*unit, float64(t.i32())*unit
	if t.bad {
		return side, tr == nil
	}
	if angles <= 0 || angles > 5000 || angles*len(side.segs) > 2_000_000 || next < 0 || next > angles {
		return side, false
	}
	return repeatSide(side.segs, angles, next, scene.Matrix{A: rx, D: ry, E: cx, F: cy}), true
}

func repeatSide(side []scene.Seg, angles, next int, m scene.Matrix) *path {
	if isClosed(side) {
		side = side[:len(side)-1]
	}
	out := &path{}
	step := 2 * math.Pi / float64(angles)
	rot := func(k int) []scene.Seg {
		s, c := math.Sincos(float64(k) * step)
		return transformSegs(side, scene.Matrix{A: c, B: -s, C: s, D: c}.Then(m))
	}
	rounds, per := 1, angles
	if next == 0 {
		per = 1
	} else if angles%next == 0 {
		rounds, per = next, angles/next
	}
	for i := 0; i < rounds; i++ {
		first := true
		for j := 0; j < per; j++ {
			for q, g := range rot(i + j*next) {
				if q == 0 && !first && g.Kind == scene.MoveTo {
					// joined to the end of the side before
					if e := segEnd(out.segs[len(out.segs)-1]); math.Hypot(e.X-g.P[0].X, e.Y-g.P[0].Y) < 0.02 {
						continue
					}
					g.Kind = scene.LineTo
				}
				out.segs = append(out.segs, g)
			}
			first = false
		}
		out.close()
	}
	return out
}

// readSpline reads a ppdt record: the control points of a cubic B-spline. An open one starts and
// ends in its first and last point, a closed one runs round. Points with a mark split it.
func readSpline(b []byte, p *path) bool {
	r := newRd(b)
	n := int(r.u16())
	closed := r.u32() == 1
	if n > r.left()/12 {
		return false
	}
	pts := make([]scene.Point, n)
	for i := range pts {
		pts[i] = scene.Point{X: float64(r.i32()) * unit, Y: float64(r.i32()) * unit}
	}
	if n < 2 {
		return n > 0
	}
	if closed && n > 2 {
		closedSpline(p, pts)
		return true
	}
	p.move(pts[0].X, pts[0].Y)
	from := 0
	for i := 0; i < n; i++ {
		if mark := r.u32(); (mark != 0 && i > 0) || i == n-1 {
			bspline(p, pts[from:i+1])
			from = i
		}
	}
	if pts[0] == pts[n-1] {
		p.close()
	}
	return true
}

// closedSpline draws the uniform cubic B-spline that runs round through all control points.
func closedSpline(p *path, c []scene.Point) {
	mix := func(a scene.Point, u float64, b scene.Point, v float64) scene.Point {
		return scene.Point{X: a.X*u + b.X*v, Y: a.Y*u + b.Y*v}
	}
	n := len(c)
	knot := func(i int) scene.Point { // on the curve, next to control point i
		return mix(mix(c[(i+n-1)%n], 1, c[(i+1)%n], 1), 1.0/6, c[i%n], 4.0/6)
	}
	start := knot(0)
	p.move(start.X, start.Y)
	for i := 0; i < n; i++ {
		a, b := c[i], c[(i+1)%n]
		end := start
		if i < n-1 {
			end = knot(i + 1)
		}
		p.curve(mix(a, 2.0/3, b, 1.0/3), mix(a, 1.0/3, b, 2.0/3), end)
	}
	p.close()
}

func bspline(p *path, c []scene.Point) {
	switch n := len(c); {
	case n < 2:
	case n == 2:
		p.line(c[1].X, c[1].Y)
	case n == 3:
		third := func(a, b scene.Point) scene.Point {
			return scene.Point{X: (a.X + 2*b.X) / 3, Y: (a.Y + 2*b.Y) / 3}
		}
		p.curve(third(c[0], c[1]), third(c[2], c[1]), c[2])
	default:
		knot := func(i int) float64 { return float64(min(max(i-3, 0), n-3)) }
		// blossom of the segment between knots k and k+1
		blossom := func(k int, t [3]float64) scene.Point {
			var d [4]scene.Point
			copy(d[:], c[k-3:k+1])
			for r := 1; r <= 3; r++ {
				for j := 3; j >= r; j-- {
					lo, hi := knot(j+k-3), knot(j+1+k-r)
					a := (t[r-1] - lo) / (hi - lo)
					d[j] = scene.Point{X: (1-a)*d[j-1].X + a*d[j].X, Y: (1-a)*d[j-1].Y + a*d[j].Y}
				}
			}
			return d[3]
		}
		for k := 3; k < n; k++ {
			u, v := knot(k), knot(k+1)
			p.curve(blossom(k, [3]float64{u, u, v}), blossom(k, [3]float64{u, v, v}), blossom(k, [3]float64{v, v, v}))
		}
	}
}

// readArrow reads an arrow head. Its y axis points along the line, the tip is at 0.
func readArrow(b []byte) (id uint32, segs []scene.Seg, ok bool) {
	r := newRd(b)
	id = r.u32()
	r.skip(4)
	n := int(r.u16())
	r.skip(4)
	if n == 0 || n > (r.left()-1)/9 {
		return id, nil, false
	}
	types := r.take(n)
	r.skip(1)
	pts := make([]scene.Point, n)
	for i := range pts {
		y, x := float64(r.i32())/254000, float64(r.i32())/254000
		pts[i] = scene.Point{X: x, Y: y}
	}
	return id, nodesToPath(pts, types).segs, !r.bad
}

// lineEnds finds the first and last point of the open parts of a path and the directions that
// point out of the line there.
func lineEnds(s []scene.Seg) (start, startDir, end, endDir scene.Point, ok bool) {
	subs := subpaths(s)
	if len(subs) == 0 {
		return
	}
	first, last := subs[0], subs[len(subs)-1]
	if isClosed(first) || isClosed(last) || len(first) < 2 || len(last) < 2 {
		return
	}
	away := func(p scene.Point, cand []scene.Point) scene.Point {
		for _, q := range cand {
			if d := math.Hypot(p.X-q.X, p.Y-q.Y); d > 1e-6 {
				return scene.Point{X: (p.X - q.X) / d, Y: (p.Y - q.Y) / d}
			}
		}
		return scene.Point{X: 1}
	}
	start = first[0].P[0]
	g := first[1]
	startDir = away(start, []scene.Point{g.P[0], g.P[1], segEnd(g)})
	n := len(last)
	g = last[n-1]
	end = segEnd(g)
	prev := segEnd(last[n-2])
	if g.Kind == scene.CurveTo {
		endDir = away(end, []scene.Point{g.P[1], g.P[0], prev})
	} else {
		endDir = away(end, []scene.Point{prev})
	}
	return start, startDir, end, endDir, true
}

func placeArrow(a []scene.Seg, at, dir scene.Point, size float64, mirror bool) scene.PathData {
	x := scene.Point{X: dir.Y, Y: -dir.X}
	if mirror {
		x = scene.Point{X: -x.X, Y: -x.Y}
	}
	m := scene.Matrix{A: x.X * size, B: x.Y * size, C: dir.X * size, D: dir.Y * size, E: at.X, F: at.Y}
	return scene.PathData{Segs: transformSegs(a, m), NonZero: true}
}
