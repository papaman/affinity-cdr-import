package fonts

type cmapTable struct {
	b      reader
	symbol bool
}

func pickCmap(b reader) cmapTable {
	best := -1
	var out cmapTable
	for i := 0; i < b.u16(2); i++ {
		p, e := b.u16(4+8*i), b.u16(6+8*i)
		s := b.from(b.u32(8 + 8*i))
		switch s.u16(0) {
		case 0, 4, 6, 12:
		default:
			continue
		}
		r := 0
		switch {
		case p == 3 && e == 10:
			r = 6
		case p == 0 && e >= 4 && e != 5:
			r = 5
		case p == 3 && e == 1:
			r = 4
		case p == 0 && e != 5:
			r = 3
		case p == 3 && e == 0:
			r = 2
		case p == 1 && e == 0:
			r = 1
		default:
			continue
		}
		if r > best {
			best, out = r, cmapTable{s, p == 3 && e == 0}
		}
	}
	return out
}

func (t cmapTable) lookup(r rune) int {
	b, c := t.b, int(r)
	switch b.u16(0) {
	case 0:
		if c < 256 && len(b) > 0 {
			return b.u8(6 + c)
		}
	case 6:
		if i := c - b.u16(6); i >= 0 && i < b.u16(8) {
			return b.u16(10 + 2*i)
		}
	case 4:
		if c > 0xFFFF {
			return 0
		}
		n := b.u16(6) / 2
		lo, hi := 0, n
		for lo < hi {
			m := (lo + hi) / 2
			if b.u16(14+2*m) < c {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo == n {
			return 0
		}
		start := b.u16(16 + 2*n + 2*lo)
		if c < start {
			return 0
		}
		delta, ro := b.u16(16+4*n+2*lo), 16+6*n+2*lo
		if b.u16(ro) == 0 {
			return (c + delta) & 0xFFFF
		}
		if g := b.u16(ro + b.u16(ro) + 2*(c-start)); g != 0 {
			return (g + delta) & 0xFFFF
		}
	case 12:
		lo, hi := 0, b.u32(12)
		for lo < hi {
			m := (lo + hi) / 2
			if b.u32(16+12*m+4) < c {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo < b.u32(12) && c >= b.u32(16+12*lo) {
			return b.u32(16+12*lo+8) + c - b.u32(16+12*lo)
		}
	}
	return 0
}

// kerning reads pair adjustments from GPOS ("kern" feature) or, without it, from a kern table.
type kerning struct {
	lookups [][]reader // pair subtables of each lookup
	old     []reader   // format 0 subtables
}

func readKerning(gpos, kern reader) kerning {
	var k kerning
	if gpos != nil {
		feats, looks := gpos.from(gpos.u16(6)), gpos.from(gpos.u16(8))
		seen := map[int]bool{}
		for i := 0; i < feats.u16(0); i++ {
			if string(feats.sub(2+6*i, 4)) != "kern" {
				continue
			}
			f := feats.from(feats.u16(6 + 6*i))
			for j := 0; j < f.u16(2); j++ {
				seen[f.u16(4+2*j)] = true
			}
		}
		for i := 0; i < looks.u16(0); i++ {
			if !seen[i] {
				continue
			}
			l := looks.from(looks.u16(2 + 2*i))
			var subs []reader
			for j := 0; j < l.u16(4); j++ {
				s, typ := l.from(l.u16(6+2*j)), l.u16(0)
				if typ == 9 {
					typ, s = s.u16(2), s.from(s.u32(4))
				}
				if typ == 2 {
					subs = append(subs, s)
				}
			}
			if subs != nil {
				k.lookups = append(k.lookups, subs)
			}
		}
	}
	if k.lookups == nil && kern.u16(0) == 0 {
		o := 4
		for i := 0; i < kern.u16(2); i++ {
			s := kern.from(o)
			if cov := s.u16(4); cov>>8 == 0 && cov&7 == 1 {
				k.old = append(k.old, s)
			}
			if s.u16(2) == 0 {
				break
			}
			o += s.u16(2)
		}
	}
	return k
}

func bits(v int) (n int) {
	for ; v != 0; v &= v - 1 {
		n++
	}
	return
}

func coverage(b reader, g int) int {
	n := b.u16(2)
	lo, hi := 0, n
	if b.u16(0) == 1 {
		for lo < hi {
			m := (lo + hi) / 2
			if b.u16(4+2*m) < g {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo < n && b.u16(4+2*lo) == g {
			return lo
		}
		return -1
	}
	for lo < hi {
		m := (lo + hi) / 2
		if b.u16(4+6*m+2) < g {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < n && b.u16(4+6*lo) <= g {
		return b.u16(4+6*lo+4) + g - b.u16(4+6*lo)
	}
	return -1
}

func class(b reader, g int) int {
	if b.u16(0) == 1 {
		if i := g - b.u16(2); i >= 0 && i < b.u16(4) {
			return b.u16(6 + 2*i)
		}
		return 0
	}
	n := b.u16(2)
	lo, hi := 0, n
	for lo < hi {
		m := (lo + hi) / 2
		if b.u16(4+6*m+2) < g {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < n && b.u16(4+6*lo) <= g {
		return b.u16(4 + 6*lo + 4)
	}
	return 0
}

func (k kerning) pair(a, b int) int {
	sum := 0
	for _, subs := range k.lookups {
		for _, s := range subs {
			ci := coverage(s.from(s.u16(2)), a)
			if ci < 0 {
				continue
			}
			f1, f2 := s.u16(4), s.u16(6)
			size, adv := 2*(bits(f1)+bits(f2)), 2*bits(f1&3)
			value := func(o int) int {
				if f1&4 == 0 {
					return 0
				}
				return s.i16(o + adv)
			}
			if s.u16(0) == 1 {
				o := s.u16(10 + 2*ci)
				n := s.u16(o)
				lo, hi := 0, n
				for lo < hi {
					m := (lo + hi) / 2
					if s.u16(o+2+m*(2+size)) < b {
						lo = m + 1
					} else {
						hi = m
					}
				}
				if p := o + 2 + lo*(2+size); lo < n && s.u16(p) == b {
					sum += value(p + 2)
					break
				}
				continue
			}
			c1, c2 := class(s.from(s.u16(8)), a), class(s.from(s.u16(10)), b)
			sum += value(16 + (c1*s.u16(14)+c2)*size)
			break
		}
	}
	key := a<<16 | b
	for _, s := range k.old {
		n := s.u16(6)
		lo, hi := 0, n
		for lo < hi {
			m := (lo + hi) / 2
			if s.u32(14+6*m) < key {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo < n && s.u32(14+6*lo) == key {
			sum += s.i16(14 + 6*lo + 4)
		}
	}
	return sum
}
