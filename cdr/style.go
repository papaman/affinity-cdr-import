// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"cdr2affinity/scene"
)

const (
	unit = 72.0 / 254000 // file coordinates to points
	// blocks inside the records start with the version that introduced them
	block1300 = 0x514
	block1600 = 0x640
	block1700 = 0x6a4
)

// fillStyle is a decoded fill, still without the object it belongs to.
type fillStyle struct {
	typ    int // 0 none, 1 solid, 2 gradient, 7 two-colour pattern, 9 bitmap, 10 vector pattern, 11 texture
	c1, c2 scene.Color
	grad   gradient
	pat    pattern
	bad    bool // could not be decoded fully
	odd    bool // newer files only: the record is not like those of 2024
}

type gradient struct {
	kind   int // 1 linear, 2 radial, 3 conical, 4 square
	angle  float64
	edge   float64 // 0..1
	cx, cy float64 // centre offset, share of the box
	stops  []gradStop
	// The gradient of CorelDRAW X7 and later: a unit gradient centred at 0,0 in a box of size 1,
	// turned and scaled by m and moved by dx, dy (y up).
	hasM   bool
	dx, dy float64
	m      [4]float64 // x axis (0,1), y axis (2,3)
	spread int
}

type gradStop struct {
	off, mid, alpha float64
	c               scene.Color
}

type pattern struct {
	id         uint32
	w, h       float64 // points
	flags      uint8
	rowOff     float64
	mirrorNote bool
}

type lineStyle struct {
	typ            int // bits: 1 none, 2 solid, 4 dashed, 0x10 behind fill, 0x20 scale with object
	cap, join      int
	width          float64 // points
	stretch, angle float64
	miter          float64 // degrees
	color          scene.Color
	dash           []float64 // in line widths
	arrow          [2]uint32
	bad            bool
	odd            bool // as for fills
}

func (l *lineStyle) visible() bool { return l != nil && l.typ&1 == 0 && l.typ&6 != 0 }

// blocks splits a list of (version, length, data) blocks.
func blocks(b []byte, f func(tag uint32, d []byte) bool) {
	r := newRd(b)
	for r.left() >= 8 {
		tag, n := r.u32(), r.u32()
		if tag == 0 && n == 0 {
			return
		}
		if int64(n) > int64(r.left()) {
			n = uint32(r.left())
		}
		if !f(tag, r.take(int(n))) {
			return
		}
	}
}

func parseFill(b []byte, pal map[int]paletteEntry) (id uint32, fs *fillStyle) {
	fs = &fillStyle{bad: true}
	if len(b) < 4 {
		return 0, fs
	}
	id = le32(b)
	blocks(b[4:], func(tag uint32, d []byte) bool {
		if tag != block1300 {
			return true
		}
		*fs = parseFillBody(d, pal)
		return false
	})
	return id, fs
}

func parseFillBody(b []byte, pal map[int]paletteEntry) (fs fillStyle) {
	r := newRd(b)
	fs.typ = int(r.u16())
	if fs.typ == 0 {
		fs.bad = r.bad
		return fs
	}
	var body []byte
	var rest []byte
	blocks(b[min(2, len(b)):], func(tag uint32, d []byte) bool {
		switch tag {
		case block1300:
			if body == nil {
				body = d
			}
		case block1700:
			rest = d
		}
		return true
	})
	if body == nil {
		fs.bad = true
		return fs
	}
	r = newRd(skipNew(body))
	ok := true
	switch fs.typ {
	case 1:
		fs.c1, ok = readColorList(r, 0).color(pal)
	case 2:
		ok = fs.grad.parse(r, rest, pal)
		if len(fs.grad.stops) > 0 {
			fs.c1 = fs.grad.stops[0].c
			fs.c2 = fs.grad.stops[len(fs.grad.stops)-1].c
		}
	case 7, 8, 9, 10, 11:
		p := &fs.pat
		p.id = r.u32()
		p.w, p.h = float64(r.i32())*unit, float64(r.i32())*unit
		r.skip(4)
		p.rowOff = float64(r.u16()) / 100
		p.flags = r.u8()
		if fs.typ <= 8 {
			r.skip(1)
			fs.c1, ok = readColorList(r, 0).color(pal)
			r.skip(5)
			if r.left() >= 5 {
				fs.c2, _ = readColorList(r, 0).color(pal)
			}
		} else {
			r.skip(17)
			if v := r.u32(); !r.bad && v != 0 {
				p.id = v
			}
			r.bad = false
			fs.c1, fs.c2 = gray(0.5), gray(0.5)
		}
	default:
		fs.bad = true
	}
	if r.bad || !ok {
		fs.bad = true
	}
	return fs
}

func (g *gradient) parse(r *rd, rest []byte, pal map[int]paletteEntry) bool {
	g.kind = int(r.u8())
	r.skip(17)
	g.edge = float64(int16(r.u16())) / 100
	g.angle = float64(r.i32()) / 1e6 * math.Pi / 180
	g.cx, g.cy = float64(r.i32())/100, float64(r.i32())/100
	r.skip(2) // steps
	r.skip(4) // colour mode: direct or around the colour wheel
	mid := float64(r.u8()) / 100
	r.skip(1)
	n := int(r.u16())
	for i := 0; i < n && !r.bad && i < 1024; i++ {
		c, _ := readColorList(r, 0).color(pal)
		off := float64(r.u16()) / 100
		if !r.bad {
			g.stops = append(g.stops, gradStop{off: clamp01(off), mid: 0.5, alpha: 1, c: c})
		}
	}
	if len(g.stops) == 0 {
		return false
	}
	if mid > 0 && mid < 1 {
		g.stops[0].mid = mid
	}
	x := newRd(rest)
	x.skip(1)
	if len(rest) >= 64 {
		x = newRd(rest)
		g.dx, g.dy = x.f64(), x.f64()
		a, b := x.f64(), x.f64()
		x.skip(8)
		c, d := x.f64(), x.f64()
		x.skip(8)
		if !x.bad && math.Abs(a*d-b*c) > 1e-12 {
			// the matrix is stored for y down
			g.m, g.hasM = [4]float64{a, -b, -c, d}, true
		}
		x.skip(16)
		for i := range g.stops {
			al := x.u8()
			x.skip(2)
			m := float64(x.u16()) / 100
			if x.bad {
				break
			}
			g.stops[i].alpha = float64(al) / 255
			if m > 0 && m < 1 && i+1 < len(g.stops) {
				g.stops[i].mid = m
			}
		}
	}
	return !r.bad
}

func parseOutline(b []byte, pal map[int]paletteEntry) (id uint32, ls *lineStyle) {
	ls = &lineStyle{bad: true, stretch: 1, miter: 45, color: black, typ: 1}
	if len(b) < 4 {
		return 0, ls
	}
	id = le32(b)
	named, known := false, false
	r := newRd(b[4:])
	for r.left() >= 8 {
		tag, n := r.u32(), r.u32()
		if int64(n) > int64(r.left()) {
			n = uint32(r.left())
		}
		d := newRd(skipNew(r.take(int(n))))
		switch tag {
		case 1:
			ls.typ, ls.cap, ls.join = int(d.u16()), int(d.u16()), int(d.u16())
			ls.width = float64(d.i32()) * unit
			ls.stretch = float64(d.u16()) / 100
			ls.angle = float64(d.i32()) / 1e6
			d.skip(48) // pen matrix
			m := d.u16()
			d.skip(6)
			v := d.u32()
			ls.bad = d.bad
			if !named {
				if c, ok := modelColor(m, v); ok {
					ls.color, known = c, true
				}
			}
			d.skip(14)
			nd := int(d.u16())
			if !d.bad && nd > 0 && nd <= 10 {
				for i := 0; i < nd; i++ {
					ls.dash = append(ls.dash, float64(d.u16()))
				}
				d.skip(2 * (10 - nd))
			} else {
				d.skip(20)
			}
			a, e := d.u32(), d.u32()
			if !d.bad {
				ls.arrow = [2]uint32{a, e}
			}
		case 2:
			l := readColorList(d, 0)
			// a spot colour with its true name counts even when the colour to show for it is missing
			if c, ok := l.color(pal); ok || l.name != "" {
				ls.color, named = c, true
			} else if c.Kind == scene.Spot && !known {
				ls.color = c
			}
		case 3:
			if v := float64(d.i32()) / 1e6; !d.bad {
				ls.miter = v
			}
		}
	}
	if !named && !known && ls.visible() {
		ls.bad = true
	}
	return id, ls
}

func miterLimit(deg float64) float64 {
	if deg <= 0.6 {
		return 200
	}
	if deg >= 180 {
		return 1
	}
	return math.Max(1, 1/math.Sin(deg*math.Pi/360))
}

// ---- JSON styles (loda argument 0xc9 and styles/document.cdss)

// jstr is a JSON string or number.
type jstr string

func (s *jstr) UnmarshalJSON(b []byte) error {
	var t string
	if json.Unmarshal(b, &t) == nil {
		*s = jstr(t)
	} else if len(b) > 0 && b[0] != '{' && b[0] != '[' {
		*s = jstr(b)
	}
	return nil
}

func (s jstr) num() float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(string(s)), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

func (s *jstr) or(o jstr) {
	if *s == "" {
		*s = o
	}
}

type jsonFill struct {
	Type       jstr            `json:"type"`
	Primary    jstr            `json:"primaryColor"`
	Secondary  jstr            `json:"secondaryColor"`
	Overprint  jstr            `json:"overprint"`
	Winding    jstr            `json:"winding"`
	Angle      jstr            `json:"angle"`
	Kind       jstr            `json:"fountainType"`
	Rate       jstr            `json:"rateValue"`
	XOff       jstr            `json:"xCenterOffset"`
	YOff       jstr            `json:"yCenterOffset"`
	XScale     jstr            `json:"xScale"`
	YScale     jstr            `json:"yScale"`
	Skew       jstr            `json:"skew"`
	Spread     jstr            `json:"spreadMethod"`
	Stops      json.RawMessage `json:"intermediateColors"`
	PrimAlpha  jstr            `json:"primaryAlpha"`
	SecondAlph jstr            `json:"secondaryAlpha"`
}

type jsonOutline struct {
	Type          jstr `json:"type"`
	Color         jstr `json:"color"`
	Width         jstr `json:"width"`
	Cap           jstr `json:"endCaps"`
	Join          jstr `json:"joinType"`
	Behind        jstr `json:"behindFill"`
	Overprint     jstr `json:"overprint"`
	Scale         jstr `json:"scaleWithObject"`
	Angle         jstr `json:"angle"`
	Aspect        jstr `json:"aspect"`
	Miter         jstr `json:"miterLimit"`
	Justification jstr `json:"justification"`
}

type jsonStyle struct {
	Fill    jsonFill    `json:"fill"`
	Outline jsonOutline `json:"outline"`
	Parent  jstr        `json:"parent"`
	Based   jstr        `json:"basedOn"`
	// Not inherited: objects without a transparency of their own have none, also when the default
	// style of the drawing has one.
	Transparency *jsonTransparency `json:"transparency"`

	// set in the object itself, not taken from a style sheet
	ownFill, ownLine, ownFillColor, ownLineColor bool
}

// inherit fills what is not set from another style.
func (s *jsonStyle) inherit(o *jsonStyle) {
	if o == nil {
		return
	}
	f, g := &s.Fill, &o.Fill
	f.Type.or(g.Type)
	f.Primary.or(g.Primary)
	f.Secondary.or(g.Secondary)
	f.Overprint.or(g.Overprint)
	f.Winding.or(g.Winding)
	f.Angle.or(g.Angle)
	f.Kind.or(g.Kind)
	f.Rate.or(g.Rate)
	f.XOff.or(g.XOff)
	f.YOff.or(g.YOff)
	f.XScale.or(g.XScale)
	f.YScale.or(g.YScale)
	f.Skew.or(g.Skew)
	f.Spread.or(g.Spread)
	if len(f.Stops) == 0 {
		f.Stops = g.Stops
	}
	f.PrimAlpha.or(g.PrimAlpha)
	f.SecondAlph.or(g.SecondAlph)
	a, b := &s.Outline, &o.Outline
	a.Type.or(b.Type)
	a.Color.or(b.Color)
	a.Width.or(b.Width)
	a.Cap.or(b.Cap)
	a.Join.or(b.Join)
	a.Behind.or(b.Behind)
	a.Overprint.or(b.Overprint)
	a.Scale.or(b.Scale)
	a.Angle.or(b.Angle)
	a.Aspect.or(b.Aspect)
	a.Miter.or(b.Miter)
	a.Justification.or(b.Justification)
}

func (f *jsonFill) style() *fillStyle {
	if f.Type == "" {
		return nil
	}
	fs := &fillStyle{typ: int(f.Type.num())}
	var ok1, ok2 bool
	fs.c1, ok1 = parseColorString(string(f.Primary))
	fs.c2, ok2 = parseColorString(string(f.Secondary))
	switch fs.typ {
	case 0:
	case 1:
		fs.bad = !ok1
	case 2:
		if !ok1 || !ok2 {
			fs.typ, fs.bad = 1, true
			break
		}
		g := &fs.grad
		g.kind = max(1, int(f.Kind.num()))
		g.angle = f.Angle.num() * math.Pi / 180
		mid := f.Rate.num() / 100
		if mid <= 0 || mid >= 1 {
			mid = 0.5
		}
		g.stops = []gradStop{{off: 0, mid: mid, alpha: 1, c: fs.c1}, {off: 1, mid: 0.5, alpha: 1, c: fs.c2}}
		if f.PrimAlpha != "" {
			g.stops[0].alpha = clamp01(f.PrimAlpha.num() / 255)
		}
		if f.SecondAlph != "" {
			g.stops[1].alpha = clamp01(f.SecondAlph.num() / 255)
		}
		g.spread = int(f.Spread.num())
		if xs := f.XScale.num(); xs != 0 {
			ys := f.YScale.num()
			if ys == 0 {
				ys = xs
			}
			sin, cos := math.Sincos(g.angle)
			g.hasM, g.dx, g.dy = true, f.XOff.num()/100, f.YOff.num()/100
			g.m = [4]float64{cos * xs, sin * xs, -sin * ys, cos * ys}
		}
		if s := strings.TrimSpace(string(f.Stops)); s != "" && s != "[]" && s != "null" {
			fs.bad = true
		}
	default:
		fs.bad = true
		if !ok1 {
			fs.c1 = gray(0.5)
		}
		fs.typ = 1
	}
	return fs
}

func (o *jsonOutline) style() *lineStyle {
	if o.Width == "" {
		return nil
	}
	ls := &lineStyle{typ: 1, stretch: 1, miter: 45, color: black}
	ls.width = o.Width.num() * unit
	if ls.width > 0 {
		ls.typ = 2
	}
	if o.Behind == "1" {
		ls.typ |= 0x10
	}
	if o.Scale == "1" {
		ls.typ |= 0x20
	}
	ls.cap, ls.join = int(o.Cap.num()), int(o.Join.num())
	if o.Aspect != "" {
		ls.stretch = o.Aspect.num() / 100
	}
	ls.angle = o.Angle.num()
	if o.Miter != "" {
		ls.miter = o.Miter.num()
	}
	if c, ok := parseColorString(string(o.Color)); ok {
		ls.color = c
	} else {
		ls.bad = ls.visible()
	}
	return ls
}

// parseStyleSheet reads styles/document.cdss.
func parseStyleSheet(b []byte) map[string]*jsonStyle {
	var x struct {
		Style map[string]json.RawMessage `json:"style"`
	}
	if !usable(json.Unmarshal(b, &x)) {
		return nil
	}
	out := map[string]*jsonStyle{}
	for k, raw := range x.Style {
		s := &jsonStyle{}
		if usable(json.Unmarshal(raw, s)) {
			out[k] = s
		}
	}
	return out
}
