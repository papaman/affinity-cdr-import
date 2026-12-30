package fonts

import (
	"errors"
	"math"

	"cdr2affinity/scene"
)

type cffFont struct {
	data  reader
	v2    bool
	chars index
	gsubr index
	lsubr []index // for each font dict
	fdsel func(gid int) int
	cids  []uint16 // CID-keyed fonts only
	regs  []int    // CFF2: number of regions for each vsindex
}

type index struct {
	b     reader // whole table
	n     int
	size  int
	offs  int // position of the offset array
	data  int // position that offset 0 refers to
	after int
}

func readIndex(b reader, o int, v2 bool) index {
	x := index{b: b}
	h := 2
	if v2 {
		x.n, h = b.u32(o), 4
	} else {
		x.n = b.u16(o)
	}
	if x.n == 0 {
		x.after = o + h
		return x
	}
	x.size = b.u8(o + h)
	x.offs = o + h + 1
	if x.size < 1 || x.size > 4 || x.n > len(b) {
		x.n = 0
		x.after = len(b)
		return x
	}
	x.data = x.offs + (x.n+1)*x.size - 1
	x.after = x.data + x.off(x.n)
	return x
}

func (x index) off(i int) int {
	v := 0
	for k := 0; k < x.size; k++ {
		v = v<<8 | x.b.u8(x.offs+i*x.size+k)
	}
	return v
}

func (x index) get(i int) reader {
	if i < 0 || i >= x.n {
		return nil
	}
	a := x.off(i)
	return x.b.sub(x.data+a, x.off(i+1)-a)
}

func readDict(b reader) map[int][]float64 {
	d := map[int][]float64{}
	var st []float64
	for i := 0; i < len(b); {
		c := int(b[i])
		i++
		switch {
		case c <= 27:
			if c == 12 {
				c = 1200 + b.u8(i)
				i++
			}
			if c == 23 { // CFF2 blend: keep the default values; not needed for our keys
				continue
			}
			d[c] = st
			st = nil
		case c == 28:
			st = append(st, float64(b.i16(i)))
			i += 2
		case c == 29:
			st = append(st, float64(int32(b.u32(i))))
			i += 4
		case c == 30:
			for i < len(b) && b[i]&0xF != 0xF && b[i]>>4 != 0xF {
				i++
			}
			i++
			st = append(st, 0) // real numbers are not needed
		case c >= 32 && c <= 246:
			st = append(st, float64(c-139))
		case c >= 247 && c <= 250:
			st = append(st, float64((c-247)*256+b.u8(i)+108))
			i++
		case c >= 251 && c <= 254:
			st = append(st, float64(-(c-251)*256-b.u8(i)-108))
			i++
		}
	}
	return d
}

func parseCFF(b reader, v2 bool) (*cffFont, error) {
	c := &cffFont{data: b, v2: v2}
	var top map[int][]float64
	if v2 {
		n := b.u16(3)
		top = readDict(b.sub(b.u8(2), n))
		c.gsubr = readIndex(b, b.u8(2)+n, true)
	} else {
		tops := readIndex(b, readIndex(b, b.u8(2), false).after, false)
		top = readDict(tops.get(0))
		c.gsubr = readIndex(b, readIndex(b, tops.after, false).after, false)
	}
	num := func(d map[int][]float64, k, i int) int {
		if v := d[k]; i < len(v) {
			return int(v[i])
		}
		return 0
	}
	c.chars = readIndex(b, num(top, 17, 0), v2)
	if num(top, 17, 0) == 0 || c.chars.n == 0 {
		return nil, errors.New("CFF without glyphs")
	}
	local := func(d map[int][]float64) index {
		size, off := num(d, 18, 0), num(d, 18, 1)
		if s := num(readDict(b.sub(off, size)), 19, 0); s != 0 {
			return readIndex(b, off+s, v2)
		}
		return index{}
	}
	c.fdsel = func(int) int { return 0 }
	_, ros := top[1230]
	if fda := num(top, 1236, 0); fda != 0 {
		x := readIndex(b, fda, v2)
		for i := 0; i < x.n; i++ {
			c.lsubr = append(c.lsubr, local(readDict(x.get(i))))
		}
		if o := num(top, 1237, 0); o != 0 {
			s := b.from(o)
			c.fdsel = func(g int) int {
				if s.u8(0) == 0 {
					return s.u8(1 + g)
				}
				lo, hi := 0, s.u16(1)
				for lo < hi {
					m := (lo + hi) / 2
					if s.u16(3+3*(m+1)) <= g {
						lo = m + 1
					} else {
						hi = m
					}
				}
				return s.u8(3 + 3*lo + 2)
			}
		}
	} else {
		c.lsubr = []index{local(top)}
	}
	if ros {
		c.cids = make([]uint16, c.chars.n)
		o := num(top, 15, 0)
		s := b.from(o)
		switch {
		case o <= 2:
			for g := range c.cids {
				c.cids[g] = uint16(g)
			}
		case s.u8(0) == 0:
			for g := 1; g < c.chars.n; g++ {
				c.cids[g] = uint16(s.u16(1 + 2*(g-1)))
			}
		default:
			w := 2 + s.u8(0)
			for g, p := 1, 1; g < c.chars.n && p < len(s); p += w {
				first, left := s.u16(p), s.u8(p+2)
				if w == 4 {
					left = s.u16(p + 2)
				}
				for k := 0; k <= left && g < c.chars.n; k++ {
					c.cids[g] = uint16(first + k)
					g++
				}
			}
		}
	}
	if v2 {
		if o := num(top, 24, 0); o != 0 {
			s := b.from(o + 2)
			for i := 0; i < s.u16(6); i++ {
				c.regs = append(c.regs, s.u16(s.u32(8+4*i)+4))
			}
		}
	}
	return c, nil
}

// program returns the CFF table with the charstrings of unused glyphs overwritten by "endchar".
// No offset changes, and the repeated bytes compress to almost nothing.
func (c *cffFont) program(used map[uint16]bool) []byte {
	if used == nil {
		return c.data
	}
	out := append(reader(nil), c.data...)
	x := c.chars
	x.b = out
	for g := 1; g < x.n; g++ {
		if !used[uint16(g)] {
			for i, s := 0, x.get(g); i < len(s); i++ {
				s[i] = 14
			}
		}
	}
	return out
}

func (c *cffFont) outline(gid int, p *pen) {
	code := c.chars.get(gid)
	if code == nil {
		return
	}
	var ls index
	if fd := c.fdsel(gid); fd < len(c.lsubr) {
		ls = c.lsubr[fd]
	}
	var (
		st     []float64
		stems  int
		width  = c.v2 // the optional width was already read
		trans  [32]float64
		vs     int
		budget = 200000
	)
	arg := func(i int) float64 {
		if i < len(st) {
			return st[i]
		}
		return 0
	}
	odd := func(n int) { // drops the width in front of n arguments
		if !width {
			if len(st) > n {
				st = st[1:]
			}
			width = true
		}
	}
	hint := func() {
		if !width && len(st)%2 == 1 {
			st = st[1:]
		}
		width = true
		stems += len(st) / 2
		st = st[:0]
	}
	rel := func(dx, dy float64) scene.Point { return scene.Point{X: p.cur.X + dx, Y: p.cur.Y + dy} }
	line := func(dx, dy float64) { p.line(rel(dx, dy)) }
	curve := func(a, b, c, d, e, f float64) {
		p1 := rel(a, b)
		p2 := scene.Point{X: p1.X + c, Y: p1.Y + d}
		p.curve(p1, p2, scene.Point{X: p2.X + e, Y: p2.Y + f})
	}
	pop := func() float64 {
		if len(st) == 0 {
			return 0
		}
		v := st[len(st)-1]
		st = st[:len(st)-1]
		return v
	}
	var run func(b reader, depth int) bool // true = endchar
	run = func(b reader, depth int) bool {
		for i := 0; i < len(b); {
			if budget--; budget < 0 {
				return true
			}
			op := int(b[i])
			i++
			if op >= 32 || op == 28 {
				switch {
				case op == 28:
					st = append(st, float64(b.i16(i)))
					i += 2
				case op <= 246:
					st = append(st, float64(op-139))
				case op <= 250:
					st = append(st, float64((op-247)*256+b.u8(i)+108))
					i++
				case op <= 254:
					st = append(st, float64(-(op-251)*256-b.u8(i)-108))
					i++
				default:
					st = append(st, float64(int32(b.u32(i)))/65536)
					i += 4
				}
				continue
			}
			switch op {
			case 1, 3, 18, 23:
				hint()
			case 19, 20:
				hint()
				i += (stems + 7) / 8
			case 21:
				odd(2)
				p.move(rel(arg(0), arg(1)))
				st = st[:0]
			case 22:
				odd(1)
				p.move(rel(arg(0), 0))
				st = st[:0]
			case 4:
				odd(1)
				p.move(rel(0, arg(0)))
				st = st[:0]
			case 5:
				for k := 0; k+1 < len(st); k += 2 {
					line(st[k], st[k+1])
				}
				st = st[:0]
			case 6, 7:
				h := op == 6
				for _, v := range st {
					if h {
						line(v, 0)
					} else {
						line(0, v)
					}
					h = !h
				}
				st = st[:0]
			case 8, 24, 25:
				k := 0
				if op == 25 {
					for ; k+7 < len(st); k += 2 {
						line(st[k], st[k+1])
					}
				}
				for ; k+5 < len(st); k += 6 {
					curve(st[k], st[k+1], st[k+2], st[k+3], st[k+4], st[k+5])
				}
				if op == 24 && k+1 < len(st) {
					line(st[k], st[k+1])
				}
				st = st[:0]
			case 26, 27:
				k, d := 0, 0.0
				if len(st)%4 == 1 {
					d, k = st[0], 1
				}
				for ; k+3 < len(st); k += 4 {
					if op == 26 {
						curve(d, st[k], st[k+1], st[k+2], 0, st[k+3])
					} else {
						curve(st[k], d, st[k+1], st[k+2], st[k+3], 0)
					}
					d = 0
				}
				st = st[:0]
			case 30, 31:
				h := op == 31
				for k := 0; k+3 < len(st); k += 4 {
					last := 0.0
					if len(st)-k == 5 {
						last = st[k+4]
					}
					if h {
						curve(st[k], 0, st[k+1], st[k+2], last, st[k+3])
					} else {
						curve(0, st[k], st[k+1], st[k+2], st[k+3], last)
					}
					h = !h
				}
				st = st[:0]
			case 10, 29:
				x := ls
				if op == 29 {
					x = c.gsubr
				}
				bias := 107
				if x.n >= 33900 {
					bias = 32768
				} else if x.n >= 1240 {
					bias = 1131
				}
				if depth < 12 {
					if run(x.get(int(pop())+bias), depth+1) {
						return true
					}
				}
			case 11:
				return false
			case 14:
				return true
			case 15:
				vs = int(pop())
			case 16: // CFF2 blend: keep the default values
				n, k := int(pop()), 0
				if vs >= 0 && vs < len(c.regs) {
					k = c.regs[vs]
				}
				if d := n * k; n >= 0 && d >= 0 && d <= len(st) {
					st = st[:len(st)-d]
				}
			case 12:
				op = b.u8(i)
				i++
				switch op {
				case 34:
					curve(arg(0), 0, arg(1), arg(2), arg(3), 0)
					curve(arg(4), 0, arg(5), -arg(2), arg(6), 0)
					st = st[:0]
				case 35:
					curve(arg(0), arg(1), arg(2), arg(3), arg(4), arg(5))
					curve(arg(6), arg(7), arg(8), arg(9), arg(10), arg(11))
					st = st[:0]
				case 36:
					curve(arg(0), arg(1), arg(2), arg(3), arg(4), 0)
					curve(arg(5), 0, arg(6), arg(7), arg(8), -(arg(1) + arg(3) + arg(7)))
					st = st[:0]
				case 37:
					dx := arg(0) + arg(2) + arg(4) + arg(6) + arg(8)
					dy := arg(1) + arg(3) + arg(5) + arg(7) + arg(9)
					ex, ey := arg(10), -dy
					if math.Abs(dx) <= math.Abs(dy) {
						ex, ey = -dx, arg(10)
					}
					curve(arg(0), arg(1), arg(2), arg(3), arg(4), arg(5))
					curve(arg(6), arg(7), arg(8), arg(9), ex, ey)
					st = st[:0]
				case 9:
					st = append(st, math.Abs(pop()))
				case 10, 11, 12, 24:
					y, x := pop(), pop()
					switch op {
					case 10:
						x += y
					case 11:
						x -= y
					case 12:
						if y != 0 {
							x /= y
						}
					case 24:
						x *= y
					}
					st = append(st, x)
				case 14:
					st = append(st, -pop())
				case 18:
					pop()
				case 20:
					k := int(pop())
					v := pop()
					if k >= 0 && k < 32 {
						trans[k] = v
					}
				case 21:
					v := 0.0
					if k := int(pop()); k >= 0 && k < 32 {
						v = trans[k]
					}
					st = append(st, v)
				case 26:
					st = append(st, math.Sqrt(math.Abs(pop())))
				case 27:
					v := pop()
					st = append(st, v, v)
				case 28:
					y, x := pop(), pop()
					st = append(st, y, x)
				default:
					st = st[:0]
				}
			default:
				st = st[:0]
			}
		}
		return false
	}
	run(code, 0)
}
