package fonts

import (
	"encoding/binary"
	"sort"

	"cdr2affinity/scene"
)

func (f *Font) glyph(gid int) reader {
	loca, glyf := f.t("loca"), f.t("glyf")
	if gid < 0 || gid >= f.NumGlyphs {
		return nil
	}
	var a, b int
	if f.longLoc {
		a, b = loca.u32(4*gid), loca.u32(4*gid+4)
	} else {
		a, b = 2*loca.u16(2*gid), 2*loca.u16(2*gid+2)
	}
	if b <= a {
		return nil
	}
	if b > len(glyf) {
		b = len(glyf)
	}
	return glyf.sub(a, b-a)
}

type component struct {
	gid int
	m   scene.Matrix
}

func components(g reader) []component {
	var out []component
	o := 10
	for o+4 <= len(g) {
		fl := g.u16(o)
		c := component{gid: g.u16(o + 2), m: scene.Identity}
		o += 4
		if fl&1 != 0 {
			if fl&2 != 0 {
				c.m.E, c.m.F = float64(g.i16(o)), float64(g.i16(o+2))
			}
			o += 4
		} else {
			if fl&2 != 0 {
				c.m.E, c.m.F = float64(int8(g.u8(o))), float64(int8(g.u8(o+1)))
			}
			o += 2
		}
		f := func() float64 { v := float64(g.i16(o)) / 16384; o += 2; return v }
		switch {
		case fl&8 != 0:
			c.m.A = f()
			c.m.D = c.m.A
		case fl&0x40 != 0:
			c.m.A = f()
			c.m.D = f()
		case fl&0x80 != 0:
			c.m.A = f()
			c.m.B = f()
			c.m.C = f()
			c.m.D = f()
		}
		out = append(out, c)
		if fl&0x20 == 0 {
			break
		}
	}
	return out
}

func (f *Font) glyf(gid int, m scene.Matrix, p *pen, depth int) {
	g := f.glyph(gid)
	if len(g) < 10 || depth > 8 {
		return
	}
	n := g.i16(0)
	if n < 0 {
		for _, c := range components(g) {
			f.glyf(c.gid, c.m.Then(m), p, depth+1)
		}
		return
	}
	if n == 0 {
		return
	}
	np := g.u16(10+2*(n-1)) + 1
	o := 10 + 2*n
	o += 2 + g.u16(o)
	if np > len(g)*256 {
		return
	}
	flags := make([]byte, 0, np)
	for len(flags) < np {
		if o >= len(g) {
			return
		}
		fl := g[o]
		o++
		flags = append(flags, fl)
		if fl&8 != 0 {
			for r := g.u8(o); r > 0 && len(flags) < np; r-- {
				flags = append(flags, fl)
			}
			o++
		}
	}
	pts := make([]scene.Point, np)
	read := func(short, same byte, set func(i int, v float64)) {
		v := 0
		for i, fl := range flags {
			switch {
			case fl&short != 0:
				if fl&same != 0 {
					v += g.u8(o)
				} else {
					v -= g.u8(o)
				}
				o++
			case fl&same == 0:
				v += g.i16(o)
				o += 2
			}
			set(i, float64(v))
		}
	}
	read(2, 16, func(i int, v float64) { pts[i].X = v })
	read(4, 32, func(i int, v float64) { pts[i].Y = v })
	for i := range pts {
		pts[i] = m.Apply(pts[i])
	}
	mid := func(a, b scene.Point) scene.Point { return scene.Point{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2} }
	start := 0
	for c := 0; c < n; c++ {
		end := g.u16(10+2*c) + 1
		if end > np || end-start < 2 {
			if end > start {
				start = end
			}
			continue
		}
		ps, fs := pts[start:end], flags[start:end]
		start = end
		k := len(ps)
		first := 0
		var s scene.Point
		switch {
		case fs[0]&1 != 0:
			s, first = ps[0], 1
		case fs[k-1]&1 != 0:
			s, k = ps[k-1], k-1
		default:
			s = mid(ps[0], ps[k-1])
		}
		p.move(s)
		var q *scene.Point
		for i := first; i < k; i++ {
			a := ps[i]
			if fs[i]&1 != 0 {
				if q != nil {
					p.quad(*q, a)
				} else {
					p.line(a)
				}
				q = nil
			} else {
				if q != nil {
					p.quad(*q, mid(*q, a))
				}
				q = &ps[i]
			}
		}
		if q != nil {
			p.quad(*q, s)
		}
		p.close()
	}
}

// ProgramKind tells how a font program is embedded.
type ProgramKind int

const (
	TrueType  ProgramKind = iota // FontFile2
	CFF                          // FontFile3 /CIDFontType0C
	NoProgram                    // cannot be embedded: draw outlines
)

// Kind returns how the font can be embedded.
func (f *Font) Kind() ProgramKind {
	switch {
	case f.Load() != nil || f.cff != nil && f.cff.v2:
		return NoProgram
	case f.cff != nil:
		return CFF
	}
	return TrueType
}

// CID is the character identifier for a glyph in the embedded program (not the glyph number in
// CFF fonts that are CID-keyed).
func (f *Font) CID(gid uint16) uint16 {
	if f.cff != nil && f.cff.cids != nil && int(gid) < len(f.cff.cids) {
		return f.cff.cids[gid]
	}
	return gid
}

// Program returns the font program. Glyph ids never change. With used set, the outlines of all
// other glyphs are emptied (glyph 0 is always kept).
func (f *Font) Program(used map[uint16]bool) []byte {
	if f.Load() != nil {
		return nil
	}
	if f.cff != nil {
		return f.cff.program(used)
	}
	keep := map[int]bool{0: true}
	var add func(g, depth int)
	add = func(g, depth int) {
		keep[g] = true
		if d := f.glyph(g); depth < 9 && len(d) >= 10 && d.i16(0) < 0 {
			for _, c := range components(d) {
				if !keep[c.gid] {
					add(c.gid, depth+1)
				}
			}
		}
	}
	for g := range used {
		add(int(g), 0)
	}
	var glyf []byte
	loca := make([]byte, 4*(f.NumGlyphs+1))
	for g := 0; g < f.NumGlyphs; g++ {
		binary.BigEndian.PutUint32(loca[4*g:], uint32(len(glyf)))
		if used == nil || keep[g] {
			glyf = append(glyf, f.glyph(g)...)
			for len(glyf)%4 != 0 {
				glyf = append(glyf, 0)
			}
		}
	}
	binary.BigEndian.PutUint32(loca[4*f.NumGlyphs:], uint32(len(glyf)))
	head := append([]byte(nil), f.t("head")...)
	if len(head) < 54 {
		return nil
	}
	binary.BigEndian.PutUint16(head[50:], 1)
	binary.BigEndian.PutUint32(head[8:], 0)
	tabs := map[string][]byte{"glyf": glyf, "loca": loca, "head": head}
	for _, t := range []string{"OS/2", "cvt ", "fpgm", "hhea", "hmtx", "maxp", "name", "prep"} {
		if d := f.t(t); d != nil {
			tabs[t] = d
		}
	}
	return buildSFNT(tabs)
}

func buildSFNT(tabs map[string][]byte) []byte {
	var tags []string
	for t := range tabs {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	n := len(tags)
	pow, sel := 1, 0
	for pow*2 <= n {
		pow *= 2
		sel++
	}
	be := binary.BigEndian
	out := be.AppendUint32(nil, 0x00010000)
	for _, v := range []int{n, 16 * pow, sel, 16*n - 16*pow} {
		out = be.AppendUint16(out, uint16(v))
	}
	off := 12 + 16*n
	headAt := 0
	for _, t := range tags {
		d := tabs[t]
		if t == "head" {
			headAt = off
		}
		out = append(out, t...)
		out = be.AppendUint32(out, checksum(d))
		out = be.AppendUint32(out, uint32(off))
		out = be.AppendUint32(out, uint32(len(d)))
		off += (len(d) + 3) &^ 3
	}
	for _, t := range tags {
		out = append(out, tabs[t]...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	be.PutUint32(out[headAt+8:], 0xB1B0AFBA-checksum(out))
	return out
}

func checksum(b []byte) (s uint32) {
	for ; len(b) >= 4; b = b[4:] {
		s += binary.BigEndian.Uint32(b)
	}
	var t [4]byte
	copy(t[:], b)
	return s + binary.BigEndian.Uint32(t[:])
}
