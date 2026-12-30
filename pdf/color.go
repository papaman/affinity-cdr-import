package pdf

import (
	"fmt"
	"math"
	"strings"

	"cdr2affinity/scene"
)

func clamp(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), 1)
}

const labSpace = "[/Lab<</WhitePoint[.9642 1 .8249]/Range[-128 127 -128 127]>>]"

// separation returns the resource name of a spot colour. A name has one definition in the whole
// file, so that it is one global colour in Affinity.
func (c *content) separation(col scene.Color) string {
	name, alt := col.SpotName, col.V
	if col.Kind == scene.Registration {
		name, alt = "All", [4]float64{1, 1, 1, 1}
	}
	if name == "" || name == "None" { // "None" is reserved: it never prints
		name += "Spot"
	}
	body, ok := c.w.spots[name]
	if !ok {
		body = fmt.Sprintf("[/Separation%s/DeviceCMYK<</FunctionType 2/Domain[0 1]/C0[0 0 0 0]/C1[%s]/N 1>>]",
			pdfName(name), nums(4, clamp(alt[0]), clamp(alt[1]), clamp(alt[2]), clamp(alt[3])))
		c.w.spots[name] = body
	}
	return c.intern("ColorSpace", "CS", body)
}

// color returns the operators that select a colour.
func (c *content) color(col scene.Color, stroke bool) string {
	v := col.V
	for i := range v {
		if col.Kind != scene.Lab {
			v[i] = clamp(v[i])
		}
	}
	var s string
	switch col.Kind {
	case scene.CMYK:
		s = nums(4, v[:]...) + " k"
	case scene.RGB:
		s = nums(4, v[:3]...) + " rg"
	case scene.Gray:
		s = nums(4, v[0]) + " g"
	case scene.Lab:
		s = "/" + c.intern("ColorSpace", "CS", labSpace) + " cs " + nums(3, v[:3]...) + " sc"
	default:
		t := clamp(col.Tint)
		if col.Kind == scene.Registration {
			t = 1
		}
		s = "/" + c.separation(col) + " cs " + dec(t, 4) + " scn"
	}
	if stroke {
		f := strings.Fields(s)
		for i, x := range f {
			switch x {
			case "k", "rg", "g", "cs", "sc", "scn":
				f[i] = strings.ToUpper(x)
			}
		}
		s = strings.Join(f, " ")
	}
	return s
}

// toCMYK is only used where a gradient mixes colour models.
func toCMYK(c scene.Color) [4]float64 {
	v := c.V
	switch c.Kind {
	case scene.CMYK:
		return v
	case scene.Spot:
		for i := range v {
			v[i] *= clamp(c.Tint)
		}
		return v
	case scene.Registration:
		return [4]float64{1, 1, 1, 1}
	case scene.Gray:
		return [4]float64{0, 0, 0, 1 - v[0]}
	}
	r := toRGB(c)
	k := 1 - max(r[0], r[1], r[2])
	if k >= 1 {
		return [4]float64{0, 0, 0, 1}
	}
	return [4]float64{(1 - r[0] - k) / (1 - k), (1 - r[1] - k) / (1 - k), (1 - r[2] - k) / (1 - k), k}
}

func toRGB(c scene.Color) [3]float64 {
	v := c.V
	switch c.Kind {
	case scene.RGB:
		return [3]float64{v[0], v[1], v[2]}
	case scene.Gray:
		return [3]float64{v[0], v[0], v[0]}
	case scene.Lab:
		fy := (v[0] + 16) / 116
		g := func(t float64) float64 {
			if t > 6.0/29 {
				return t * t * t
			}
			return 3 * 36.0 / 841 * (t - 4.0/29)
		}
		x, y, z := .9642*g(fy+v[1]/500), g(fy), .8249*g(fy-v[2]/200)
		e := func(l float64) float64 {
			if l <= .0031308 {
				return clamp(12.92 * l)
			}
			return clamp(1.055*math.Pow(l, 1/2.4) - .055)
		}
		return [3]float64{e(3.1339*x - 1.6169*y - .4906*z), e(-.9785*x + 1.9160*y + .0333*z), e(.0720*x - .2290*y + 1.4057*z)}
	}
	k := toCMYK(c)
	return [3]float64{(1 - k[0]) * (1 - k[3]), (1 - k[1]) * (1 - k[3]), (1 - k[2]) * (1 - k[3])}
}

func noInk(c scene.Color) bool {
	switch c.Kind {
	case scene.CMYK:
		return c.V == [4]float64{}
	case scene.RGB:
		return c.V[0] == 1 && c.V[1] == 1 && c.V[2] == 1
	case scene.Gray:
		return c.V[0] == 1
	case scene.Spot:
		return c.Tint == 0
	}
	return false
}

// common brings all stops to one colour model: the spot colour when all stops are tints of one
// spot (or white), the shared process model, or else CMYK.
func common(stops []scene.Stop) []scene.Stop {
	out := append([]scene.Stop(nil), stops...)
	var spot *scene.Color
	same, spots := true, true
	for i := range out {
		c := &out[i].Color
		same = same && c.Kind == out[0].Color.Kind
		if c.Kind == scene.Spot && (spot == nil || spot.SpotName == c.SpotName) {
			if spot == nil {
				spot = c
			}
		} else if !noInk(*c) {
			spots = false
		}
	}
	if spot != nil && spots {
		s := *spot
		for i := range out {
			t := out[i].Color.Tint
			if out[i].Color.Kind != scene.Spot {
				t = 0
			}
			out[i].Color = s
			out[i].Color.Tint = t
		}
		return out
	}
	if same && out[0].Color.Kind != scene.Spot {
		return out
	}
	for i := range out {
		out[i].Color = scene.Color{Kind: scene.CMYK, V: toCMYK(out[i].Color)}
	}
	return out
}

func values(c scene.Color) []float64 {
	switch c.Kind {
	case scene.RGB, scene.Lab:
		return c.V[:3]
	case scene.Gray:
		return c.V[:1]
	case scene.Spot:
		return []float64{clamp(c.Tint)}
	case scene.Registration:
		return []float64{1}
	}
	return c.V[:]
}

func at(stops []scene.Stop, t float64) scene.Color {
	for i, s := range stops {
		if t <= s.Offset {
			if i == 0 {
				return s.Color
			}
			p := stops[i-1]
			k := (t - p.Offset) / max(s.Offset-p.Offset, 1e-9)
			c := s.Color
			for j := range c.V {
				c.V[j] = p.Color.V[j]*(1-k) + s.Color.V[j]*k
			}
			if c.Kind == scene.Spot {
				c.V = s.Color.V
				c.Tint = p.Color.Tint*(1-k) + s.Color.Tint*k
			}
			return c
		}
	}
	return stops[len(stops)-1].Color
}

// function is a stitching function through (offset, values) pairs; equal offsets give a hard step.
func function(n int, get func(i int) (float64, []float64)) string {
	type seg struct {
		t    float64
		a, b []float64
	}
	var segs []seg
	t0, v0 := get(0)
	if t0 > 1e-6 {
		segs = append(segs, seg{t0, v0, v0})
	}
	for i := 1; i < n; i++ {
		t1, v1 := get(i)
		t1 = min(t1, 1)
		if t1-t0 > 1e-6 {
			segs = append(segs, seg{t1, v0, v1})
			t0 = t1
		}
		v0 = v1
	}
	if len(segs) == 0 || t0 < 1-1e-6 {
		segs = append(segs, seg{1, v0, v0})
	}
	one := func(s seg) string {
		return "<</FunctionType 2/Domain[0 1]/C0[" + nums(4, s.a...) + "]/C1[" + nums(4, s.b...) + "]/N 1>>"
	}
	if len(segs) == 1 {
		return one(segs[0])
	}
	var f, b, e strings.Builder
	for i, s := range segs {
		f.WriteString(one(s))
		e.WriteString(" 0 1")
		if i < len(segs)-1 {
			b.WriteString(" " + dec(s.t, 6))
		}
	}
	return "<</FunctionType 3/Domain[0 1]/Functions[" + f.String() + "]/Bounds[" + b.String()[1:] + "]/Encode[" + e.String()[1:] + "]>>"
}

// shading returns the shading dictionary of a linear or radial fill; mask = opacity as gray.
func (c *content) shading(f *scene.Fill, mask bool) string {
	stops := common(f.Stops)
	space := "/DeviceGray"
	if !mask {
		switch stops[0].Color.Kind {
		case scene.CMYK:
			space = "/DeviceCMYK"
		case scene.RGB:
			space = "/DeviceRGB"
		case scene.Lab:
			space = labSpace
		case scene.Spot, scene.Registration:
			c.separation(stops[0].Color)
			name := stops[0].Color.SpotName
			if stops[0].Color.Kind == scene.Registration {
				name = "All"
			} else if name == "" || name == "None" {
				name += "Spot"
			}
			space = c.w.spots[name]
		}
	}
	fn := function(len(stops), func(i int) (float64, []float64) {
		if mask {
			return stops[i].Offset, []float64{clamp(stops[i].Opacity)}
		}
		return stops[i].Offset, values(stops[i].Color)
	})
	typ, co := 2, nums(3, f.P0.X, f.P0.Y, f.P1.X, f.P1.Y)
	if f.Kind == scene.Radial {
		typ, co = 3, nums(3, f.P0.X, f.P0.Y, 0, f.P0.X, f.P0.Y, math.Hypot(f.P1.X-f.P0.X, f.P1.Y-f.P0.Y))
	}
	return fmt.Sprintf("<</ShadingType %d/ColorSpace%s/Coords[%s]/Extend[true true]/Function%s>>", typ, space, co, fn)
}

// paint returns the operators that select a solid, linear or radial fill.
func (c *content) paint(f *scene.Fill) string {
	if f.Kind == scene.Solid {
		return c.color(f.Color, false)
	}
	return "/Pattern cs /" + c.intern("Pattern", "P", "<</PatternType 2/Shading"+c.shading(f, false)+">>") + " scn"
}
