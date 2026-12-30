package fonts

import (
	"os"
	"path/filepath"
	"testing"
)

func dirs(t *testing.T) *Dir {
	d := NewDir("/usr/share/fonts", `C:\Windows\Fonts`)
	if len(d.Fonts()) == 0 {
		t.Skip("no fonts")
	}
	return d
}

func TestFind(t *testing.T) {
	d := dirs(t)
	for _, f := range d.Fonts() {
		if f.Width != 5 || f.Variable {
			continue
		}
		g, ok := d.Find(f.Family, f.Weight >= 600, f.Italic, 0)
		if !ok || g.Family != f.Family && fold(g.Typo) != fold(f.Family) || g.Italic != f.Italic {
			t.Errorf("%s: found %v %v", f.Full, g.Full, ok)
		}
	}
	if f, ok := d.Find("No Such Font", true, false, 0); f == nil || ok {
		t.Error("a missing font needs a substitute that is not exact")
	}
}

// The subset must keep the glyph numbers and outlines of the used glyphs and drop the others.
func TestSubset(t *testing.T) {
	d := dirs(t)
	n := 0
	for _, f := range d.Fonts() {
		if n > 60 || f.Load() != nil || f.Kind() != TrueType {
			continue
		}
		n++
		a, b := f.GlyphID('ή'), f.GlyphID('W')
		sub := f.Program(map[uint16]bool{a: true})
		p := filepath.Join(t.TempDir(), "s.ttf")
		if err := os.WriteFile(p, sub, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Open(p)
		if err != nil {
			t.Fatal(f.Full, err)
		}
		if err := s[0].Load(); err != nil {
			t.Fatal(err)
		}
		if len(s[0].Outline(a)) != len(f.Outline(a)) || s[0].Advance(b) != f.Advance(b) {
			t.Error(f.Full, "glyph changed")
		}
		if b != a && b != 0 && len(s[0].Outline(b)) != 0 {
			t.Error(f.Full, "unused glyph kept")
		}
	}
}

func TestSubsetCFF(t *testing.T) {
	for _, f := range dirs(t).Fonts() {
		if f.Load() != nil || f.Kind() != CFF {
			continue
		}
		a, b := f.GlyphID('e'), f.GlyphID('W')
		if a == 0 || b == 0 {
			continue
		}
		c, err := parseCFF(f.Program(map[uint16]bool{a: true}), false)
		if err != nil {
			t.Fatal(err)
		}
		var p, q pen
		p.k, q.k = 1, 1
		c.outline(int(a), &p)
		c.outline(int(b), &q)
		if len(p.segs) == 0 || len(q.segs) != 0 {
			t.Error(f.Full, len(p.segs), len(q.segs))
		}
		return
	}
	t.Skip("no CFF font")
}

func TestDamagedFonts(t *testing.T) {
	for i, f := range dirs(t).Fonts() {
		if i%15 != 0 {
			continue
		}
		b, err := os.ReadFile(f.Path)
		if err != nil || len(b) > 3e6 {
			continue
		}
		for k := 1; k < 6; k++ {
			c := append([]byte(nil), b[:len(b)*k/6]...)
			for j := 100 + k; j < len(c); j += 997 {
				c[j] ^= 0xA5
			}
			p := filepath.Join(t.TempDir(), "d.ttf")
			os.WriteFile(p, c, 0o600)
			l, _ := Open(p)
			for _, g := range l {
				for _, r := range "Aφ g" {
					g.Outline(g.GlyphID(r))
					g.Kern(g.GlyphID(r), g.GlyphID('A'))
				}
				if g.Load() == nil {
					g.Program(map[uint16]bool{1: true})
				}
			}
		}
	}
}

func TestCache(t *testing.T) {
	d := NewDir("/usr/share/fonts")
	d.Cache = filepath.Join(t.TempDir(), "x", "c.json")
	n := len(d.Fonts())
	e := NewDir("/usr/share/fonts")
	e.Cache = d.Cache
	if len(e.Fonts()) != n {
		t.Error("cache lost fonts")
	}
}
