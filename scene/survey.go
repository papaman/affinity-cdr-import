package scene

import (
	"math"
	"sort"
	"strings"
)

// Survey fills in Report.Spots. It walks the drawing once and does not look at pixels. Lengths of
// outlined text need the fonts: pdf.Write adds them afterwards.
func Survey(doc *Document) {
	s := survey{}
	for _, p := range doc.Pages {
		for _, l := range p.Layers {
			s.nodes(l.Children, l.Hidden || l.NoPrint)
		}
	}
	doc.Report.Spots = nil
	for _, u := range s {
		doc.Report.Spots = append(doc.Report.Spots, *u)
	}
	sort.Slice(doc.Report.Spots, func(i, j int) bool { return doc.Report.Spots[i].Name < doc.Report.Spots[j].Name })
}

// AddLength adds to the outline length of a spot colour that Survey has found.
func (r *Report) AddLength(c Color, length float64) {
	for i := range r.Spots {
		if c.Kind == Spot && r.Spots[i].Name == c.SpotName {
			r.Spots[i].Length += length
		}
	}
}

type survey map[string]*SpotUse

// object collects the spot colours of one object, each once.
type object struct{ lines, fills []string }

func (s survey) nodes(nodes []Node, hidden bool) {
	for _, n := range nodes {
		var o object
		length := 0.0
		switch n := n.(type) {
		case *Group:
			s.nodes(n.Children, hidden)
		case *Path:
			if len(n.Data.Segs) == 0 {
				continue
			}
			o.fill(n.Fill)
			o.stroke(n.Stroke)
			if len(o.lines) > 0 {
				length = n.Data.Length()
			}
		case *Text:
			for i := range n.Paras {
				for _, sp := range n.Paras[i].Spans {
					if strings.TrimSpace(sp.Text) != "" {
						o.fill(sp.Fill)
						o.stroke(sp.Stroke)
					}
				}
			}
		case *Image:
			if n.Data != nil && n.Data.Mask {
				add(&o.fills, n.Data.MaskColor)
			}
		}
		s.count(&o, length, hidden)
	}
}

func (s survey) count(o *object, length float64, hidden bool) {
	for _, name := range o.lines {
		u := s.use(name)
		u.Outlines++
		u.Length += length
		if hidden {
			u.Hidden++
		}
	}
	for _, name := range o.fills {
		u := s.use(name)
		u.Fills++
		if hidden && !contains(o.lines, name) {
			u.Hidden++
		}
	}
}

func (s survey) use(name string) *SpotUse {
	u := s[name]
	if u == nil {
		u = &SpotUse{Name: name, Cut: IsCutName(name)}
		s[name] = u
	}
	return u
}

func (o *object) stroke(s *Stroke) {
	if s != nil {
		add(&o.lines, s.Color)
	}
}

func (o *object) fill(f *Fill) {
	switch {
	case f == nil:
	case f.Kind == Bitmap:
		if f.Image != nil && f.Image.Mask {
			add(&o.fills, f.Image.MaskColor)
		}
	case f.Kind == Solid || len(f.Stops) == 0:
		add(&o.fills, f.Color)
	default:
		for _, s := range f.Stops {
			add(&o.fills, s.Color)
		}
	}
}

func add(l *[]string, c Color) {
	if c.Kind == Spot && c.SpotName != "" && !contains(*l, c.SpotName) {
		*l = append(*l, c.SpotName)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Length returns the length of all lines and curves, in points; dashes make no difference.
func (d *PathData) Length() float64 {
	var start, at Point
	sum := 0.0
	any := false
	for _, s := range d.Segs {
		end := s.P[0]
		switch s.Kind {
		case MoveTo:
			start, at, any = end, end, true
			continue
		case Close:
			end = start
		case CurveTo:
			end = s.P[2]
		}
		if !any { // damaged: the writer starts such a path at its first point
			start, at, any = s.P[0], s.P[0], true
		}
		l := dist(at, end)
		if s.Kind == CurveTo {
			l = curveLength(at, s.P[0], s.P[1], end, 0)
		}
		if !math.IsNaN(l) && !math.IsInf(l, 0) {
			sum += l
		}
		at = end
	}
	return sum
}

func dist(a, b Point) float64 { return math.Hypot(b.X-a.X, b.Y-a.Y) }

// curveLength halves the curve until its control polygon is hardly longer than its chord.
func curveLength(a, b, c, d Point, depth int) float64 {
	chord, poly := dist(a, d), dist(a, b)+dist(b, c)+dist(c, d)
	if depth == 12 || !(poly-chord > 1e-3*poly+1e-6) {
		return (chord + poly) / 2
	}
	mid := func(p, q Point) Point { return Point{(p.X + q.X) / 2, (p.Y + q.Y) / 2} }
	ab, bc, cd := mid(a, b), mid(b, c), mid(c, d)
	abc, bcd := mid(ab, bc), mid(bc, cd)
	m := mid(abc, bcd)
	return curveLength(a, ab, abc, m, depth+1) + curveLength(m, bcd, cd, d, depth+1)
}

// cutNames are spot colour names that RIPs, cutters and print shops use for tool paths, without
// spaces, hyphens and underscores.
var cutNames = map[string]bool{}

func init() {
	for _, s := range strings.Fields(`
		cut cutline cutlines cutpath cutlayer contour contourcut contourline
		thrucut throughcut kisscut halfcut diecut diecutline dieline dielines laser lasercut vcut bevelcut
		cutthru cutthrough perfcut perfcutcontour perf perforate perforated perforation perfline
		crease creasing creaseline creasecontour score scoring scoreline fold foldline
		route router routercut routing drill`) {
		cutNames[s] = true
	}
}

var squeeze = strings.NewReplacer(" ", "", "\u00a0", "", "-", "", "_", "")

// IsCutName reports whether a spot colour name is a usual one for a cutting, creasing or
// perforating line. The whole name must match, apart from a number at the end. Only what begins
// with CutContour may go on: Mimaki RasterLink takes CutContourHalf and the like as cut lines.
func IsCutName(name string) bool {
	s := squeeze.Replace(strings.ToLower(name))
	return strings.HasPrefix(s, "cutcontour") || cutNames[strings.TrimRight(s, "0123456789")]
}

// OddCutContour reports whether a name is CutContour in another spelling, such as "Cut Contour" or
// "cutcontour". Cutters look for the exact name. CutContour2 and the like are names of their own.
func OddCutContour(name string) bool {
	s := squeeze.Replace(strings.ToLower(name))
	return strings.HasPrefix(s, "cutcontour") && !strings.HasPrefix(name, "CutContour") || s == "cutcontour" && name != "CutContour"
}
