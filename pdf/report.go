package pdf

import (
	"sort"
	"strings"

	"cdr2affinity/scene"
)

// Missing and outlined fonts are told through Report.Fonts only, not in doc.Warnings.

var weightNames = map[int]string{1: "Thin", 2: "ExtraLight", 3: "Light", 5: "Medium", 6: "SemiBold", 7: "Bold", 8: "ExtraBold", 9: "Black"}

// styledName is the family and style as in the drawing, such as "Arial Bold Italic".
func styledName(family string, weight int, italic bool) string {
	name := family
	add := func(style string) {
		if style != "" && !strings.Contains(strings.ToLower(family), strings.ToLower(style)) {
			name += " " + style
		}
	}
	add(weightNames[(weight+50)/100])
	if italic {
		add("Italic")
	}
	return name
}

// use notes the font of a span that shows something.
func (w *writer) use(s *scene.Span) {
	r := w.found[findKey{s.Font, s.Bold, s.Italic, s.Weight}]
	if r != nil && !r.used && strings.TrimSpace(s.Text) != "" {
		r.used = true
		w.used = append(w.used, r)
	}
}

func (w *writer) fontUses() []scene.FontUse {
	byName := map[string]*scene.FontUse{}
	put := func(u scene.FontUse) {
		o := byName[u.Name]
		if o == nil {
			byName[u.Name] = &u
			return
		}
		o.Missing, o.Outlined = o.Missing || u.Missing, o.Outlined || u.Outlined
		if o.Used == "" {
			o.Used = u.Used
		}
	}
	told := map[*pdfFont]bool{}
	for _, r := range w.used {
		u := scene.FontUse{Name: r.name, Missing: r.missing}
		if r.f != nil {
			p := w.fonts[r.f]
			u.Outlined = p != nil && p.curves
			told[p] = true
			if r.missing {
				u.Used = r.f.Full
			}
		}
		put(u)
	}
	// Fonts that only lent single characters matter when these became curves.
	for f, p := range w.fonts {
		if p.curves && !told[p] {
			put(scene.FontUse{Name: f.Full, Outlined: true})
		}
	}
	var out []scene.FontUse
	for _, u := range byName {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// measure adds the outlines of letters in a spot colour to the report.
func (w *writer) measure(lines []line, m scene.Matrix) {
	for i := range lines {
		for k := range lines[i].g {
			g := &lines[i].g[k]
			if s := g.span.Stroke; s != nil && s.Color.Kind == scene.Spot && !g.brk && g.span.Size > 0 {
				d := scene.PathData{Segs: curves(g, glyphMatrix(g, 0, 0).Then(m))}
				w.doc.Report.AddLength(s.Color, d.Length())
			}
		}
	}
}
