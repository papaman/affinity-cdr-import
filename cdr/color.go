// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/xml"
	"math"
	"strconv"
	"strings"

	"cdr2affinity/scene"
)

func clamp01(v float64) float64 {
	if !(v > 0) { // also NaN
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func cmyk(c, m, y, k float64) scene.Color {
	return scene.Color{Kind: scene.CMYK, V: [4]float64{clamp01(c), clamp01(m), clamp01(y), clamp01(k)}}
}

func rgb(r, g, b float64) scene.Color {
	return scene.Color{Kind: scene.RGB, V: [4]float64{clamp01(r), clamp01(g), clamp01(b)}}
}

func gray(v float64) scene.Color {
	return scene.Color{Kind: scene.Gray, V: [4]float64{clamp01(v)}}
}

func lab(l, a, b float64) scene.Color {
	return scene.Color{Kind: scene.Lab, V: [4]float64{l, a, b}}
}

var black = cmyk(0, 0, 0, 1)

// paletteEntry is a named colour of color/docPalette.xml.
type paletteEntry struct {
	name string
	alt  scene.Color
}

// Colour models of the 12-byte colour record.
const (
	modelRegistration = 0x14
	modelSpotCMYK     = 0x15
	modelSpot         = 0x19
)

// modelColor converts a colour value of one of the plain models. ok is false for models that need
// a palette or are unknown.
func modelColor(model uint16, v uint32) (c scene.Color, ok bool) {
	b := [4]float64{float64(v & 0xff), float64(v >> 8 & 0xff), float64(v >> 16 & 0xff), float64(v >> 24)}
	switch model {
	case 1, 2: // CMYK in percent
		return cmyk(b[0]/100, b[1]/100, b[2]/100, b[3]/100), true
	case 3, 0x11: // CMYK, 0..255
		return cmyk(b[0]/255, b[1]/255, b[2]/255, b[3]/255), true
	case 4: // CMY
		return cmyk(b[0]/255, b[1]/255, b[2]/255, 0), true
	case 5: // RGB, blue first
		return rgb(b[2]/255, b[1]/255, b[0]/255), true
	case 6: // HSB
		return hsb(float64(v&0xffff), b[2]/255, b[3]/255), true
	case 7: // HLS
		l, s := b[2]/255, b[3]/255
		val := l + s*math.Min(l, 1-l)
		sat := 0.0
		if val > 0 {
			sat = 2 * (1 - l/val)
		}
		return hsb(float64(v&0xffff), sat, val), true
	case 8: // black and white
		if b[0] != 0 {
			return gray(0), true
		}
		return gray(1), true
	case 9:
		return gray(b[0] / 255), true
	case 0x0b: // YIQ
		n := func(x float64) float64 {
			if x < 100 {
				return (x - 100) / 100
			}
			return (x - 100) / 155
		}
		y, i, q := n(b[0])*0.5+0.5, n(b[1])*0.5957, n(b[2])*0.5226
		return rgb(y+0.9563*i+0.6210*q, y-0.2127*i-0.6474*q, y-1.1070*i+1.7046*q), true
	case 0x0c:
		return lab(b[0]*100/255, float64(int8(v>>8)), float64(int8(v>>16))), true
	case 0x12:
		return lab(b[0]*100/255, b[1]-128, b[2]-128), true
	case modelRegistration:
		return scene.Color{Kind: scene.Registration, Tint: 1, V: [4]float64{1, 1, 1, 1}}, true
	}
	return scene.Color{}, false
}

func hsb(h, s, v float64) scene.Color {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	f := func(n float64) float64 {
		k := math.Mod(n+h/60, 6)
		return v - v*s*math.Max(0, math.Min(math.Min(k, 4-k), 1))
	}
	return rgb(f(5), f(3), f(1))
}

// toRGB converts without colour management; only used for approximations.
func toRGB(c scene.Color) (r, g, b float64) {
	switch c.Kind {
	case scene.RGB:
		return c.V[0], c.V[1], c.V[2]
	case scene.Gray:
		return c.V[0], c.V[0], c.V[0]
	case scene.Lab:
		fy := (c.V[0] + 16) / 116
		fx, fz := fy+c.V[1]/500, fy-c.V[2]/200
		g3 := func(t float64) float64 {
			if t > 6.0/29 {
				return t * t * t
			}
			return 3 * 36.0 / 841 * (t - 4.0/29)
		}
		x, y, z := 0.9642*g3(fx), g3(fy), 0.8251*g3(fz) // D50
		lin := [3]float64{
			3.1338561*x - 1.6168667*y - 0.4906146*z,
			-0.9787684*x + 1.9161415*y + 0.0334540*z,
			0.0719453*x - 0.2289914*y + 1.4052427*z,
		}
		for i, v := range lin {
			if v <= 0.0031308 {
				v *= 12.92
			} else {
				v = 1.055*math.Pow(v, 1/2.4) - 0.055
			}
			lin[i] = clamp01(v)
		}
		return lin[0], lin[1], lin[2]
	default:
		t := 1.0
		if c.Kind == scene.Spot {
			t = c.Tint
		}
		k := 1 - t*c.V[3]
		return (1 - t*c.V[0]) * k, (1 - t*c.V[1]) * k, (1 - t*c.V[2]) * k
	}
}

// toCMYK gives the CMYK alternate of a colour.
func toCMYK(c scene.Color) [4]float64 {
	switch c.Kind {
	case scene.CMYK, scene.Spot, scene.Registration:
		return c.V
	case scene.Gray:
		return [4]float64{0, 0, 0, 1 - c.V[0]}
	}
	r, g, b := toRGB(c)
	k := 1 - math.Max(r, math.Max(g, b))
	if k >= 1 {
		return [4]float64{0, 0, 0, 1}
	}
	return [4]float64{(1 - r - k) / (1 - k), (1 - g - k) / (1 - k), (1 - b - k) / (1 - k), k}
}

func spotColor(name string, tint float64, alt scene.Color) scene.Color {
	if strings.EqualFold(name, "registration") || strings.EqualFold(name, "all") {
		return scene.Color{Kind: scene.Registration, Tint: clamp01(tint), V: [4]float64{1, 1, 1, 1}}
	}
	return scene.Color{Kind: scene.Spot, SpotName: name, Tint: clamp01(tint), V: toCMYK(alt)}
}

// colorList is what a tagged colour list holds.
type colorList struct {
	model   uint16
	palette uint16
	value   uint32
	has     bool // a plain colour record was present
	name    string
	index   int // palette index of a spot, -1 = none
	tint    float64
	alts    []scene.Color
}

// readColorList reads the tagged colour data of CorelDRAW 2024: entries of a tag byte, a u32
// length and the data, ended by tag 0 with length 0.
//
//	1  the colour record (12 bytes)      6  its Lab value (12 bytes)   7  palette GUID
//	0b palette index (u16)               0c spot name
//	8  palette, long name, tint, alternates       3  name, count, alternates
func readColorList(r *rd, depth int) colorList {
	l := colorList{index: -1, tint: -1}
	for r.left() >= 5 && depth < 8 {
		tag, n := r.u8(), r.u32()
		if tag == 0 && n == 0 {
			break
		}
		if int64(n) > int64(r.left()) {
			r.bad = true
			break
		}
		d := newRd(r.take(int(n)))
		switch tag {
		case 1:
			l.model, l.palette = d.u16(), d.u16()
			d.skip(4)
			l.value, l.has = d.u32(), !d.bad
			if l.model == 0x1e { // written by CorelDRAW X7
				l.model, l.palette = modelSpot, 0x1e
			}
		case 6:
			m := d.u16()
			d.skip(6)
			if c, ok := modelColor(m, d.u32()); ok && !d.bad {
				l.alts = append(l.alts, c)
			}
		case 0x0b:
			if len(d.b) >= 2 {
				l.index = int(d.u16())
			}
		case 0x0c:
			if s := d.str16(); s != "" {
				l.name = s
			}
		case 8, 3:
			var s string
			if tag == 8 {
				d.skip(16)
				s = d.str16()
				d.skip(1)
				if t := d.u16(); !d.bad {
					l.tint = float64(t) / 100
				}
			} else {
				s = d.str16()
			}
			if l.name == "" {
				l.name = s
			}
			count := d.u32()
			for i := uint32(0); i < count && i < 16 && d.left() > 5; i++ {
				if sub := readColorList(d, depth+1); sub.has {
					if c, ok := modelColor(sub.model, sub.value); ok {
						// the alternate the document was made with counts more than the Lab value
						if tag == 8 {
							l.alts = append([]scene.Color{c}, l.alts...)
						} else {
							l.alts = append(l.alts, c)
						}
					}
				}
			}
		}
	}
	return l
}

func bestAlternate(alts []scene.Color) (scene.Color, bool) {
	for _, a := range alts {
		if a.Kind == scene.CMYK {
			return a, true
		}
	}
	if len(alts) > 0 {
		return alts[0], true
	}
	return scene.Color{}, false
}

// color turns a colour list into a scene colour. ok is false when nothing usable was found; the
// result is then black.
func (l colorList) color(palette map[int]paletteEntry) (c scene.Color, ok bool) {
	spot := l.name != "" || l.model == modelSpotCMYK || l.model == modelSpot
	if !spot {
		if !l.has {
			return black, false
		}
		if l.model == 0 && l.value == 0 {
			return black, true
		}
		if c, ok := modelColor(l.model, l.value); ok {
			return c, true
		}
		return black, false
	}
	name, alt := l.name, black
	a, haveAlt := bestAlternate(l.alts)
	if haveAlt {
		alt = a
	}
	ix := l.index
	if ix < 0 && l.model == modelSpot {
		ix = int(l.value & 0xffff)
	}
	if e, found := palette[ix]; found {
		if name == "" {
			name = e.name
		}
		if !haveAlt {
			alt, haveAlt = e.alt, true
		}
	}
	tint := l.tint
	if tint < 0 {
		switch l.model {
		case modelSpotCMYK:
			tint = float64(l.value>>24) / 100
		case modelSpot:
			tint = float64(l.value>>16) / 100
		default:
			tint = 1
		}
	}
	if name == "" {
		if l.model == modelSpotCMYK && !haveAlt {
			c, _ := modelColor(2, l.value)
			return c, true
		}
		name = "Spot " + strconv.Itoa(ix)
	}
	return spotColor(name, tint, alt), haveAlt
}

// parseColorString decodes a colour of the JSON styles, for example
//
//	CMYK,USER,0,0,0,100,100,<guid>
//	SPOT,USER,1,100,<guid>,~,<palette name>,1,CMYK255,USER,0,252,0,0,100,<guid>,~,<guid>,<name>
func parseColorString(s string) (scene.Color, bool) {
	s = strings.TrimSpace(s)
	model, _, _ := strings.Cut(s, ",")
	model = strings.ToUpper(strings.TrimSpace(model))
	if strings.HasPrefix(model, "SPOT") {
		return parseSpotString(s)
	}
	if strings.HasPrefix(model, "REG") {
		return scene.Color{Kind: scene.Registration, Tint: 1, V: [4]float64{1, 1, 1, 1}}, true
	}
	f := strings.Split(s, ",")
	i := 1
	if i < len(f) {
		if _, err := strconv.ParseFloat(strings.TrimSpace(f[i]), 64); err != nil {
			i++ // palette name: "USER"
		}
	}
	var v [4]float64
	n := 0
	for ; n < 4 && i < len(f); n, i = n+1, i+1 {
		x, err := strconv.ParseFloat(strings.TrimSpace(f[i]), 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			break
		}
		v[n] = x
	}
	switch {
	case model == "CMYK" && n == 4:
		return cmyk(v[0]/100, v[1]/100, v[2]/100, v[3]/100), true
	case strings.HasPrefix(model, "CMYK") && n == 4: // CMYK255 and CMYK100 both count to 255
		return cmyk(v[0]/255, v[1]/255, v[2]/255, v[3]/255), true
	case strings.HasPrefix(model, "CMY") && n >= 3:
		return cmyk(v[0]/255, v[1]/255, v[2]/255, 0), true
	case strings.HasPrefix(model, "RGB") && n >= 3:
		return rgb(v[0]/255, v[1]/255, v[2]/255), true
	case strings.HasPrefix(model, "GRAY") && n >= 1:
		return gray(v[0] / 255), true
	case strings.HasPrefix(model, "LAB") && n >= 3:
		return lab(v[0]*100/255, v[1]-128, v[2]-128), true
	case strings.HasPrefix(model, "HSB") && n >= 3:
		return hsb(v[0], v[1]/255, v[2]/255), true
	case strings.HasPrefix(model, "HLS") && n >= 3:
		c, ok := modelColor(7, uint32(clamp01(v[0]/360)*360)|uint32(clamp01(v[1]/255)*255)<<16|uint32(clamp01(v[2]/255)*255)<<24)
		return c, ok
	case (model == "BW" || strings.HasPrefix(model, "BLACK")) && n >= 1:
		if v[0] != 0 {
			return gray(0), true
		}
		return gray(1), true
	}
	return scene.Color{}, false
}

func parseSpotString(s string) (scene.Color, bool) {
	part := strings.Split(s, ",~,")
	head := strings.Split(part[0], ",")
	tint := 1.0
	if len(head) >= 4 {
		if t, err := strconv.ParseFloat(strings.TrimSpace(head[3]), 64); err == nil {
			tint = t / 100
		}
	}
	name := ""
	var alts []scene.Color
	if len(part) >= 2 {
		// name, count, then the alternates; the name itself may hold commas
		f := strings.Split(part[1], ",")
		k := len(f)
		for i := 1; i < len(f); i++ {
			if isModelName(f[i]) {
				if k == len(f) {
					k = i
				}
				if c, ok := parseColorString(strings.Join(f[i:], ",")); ok {
					alts = append(alts, c)
				}
			}
		}
		if k < len(f) {
			k-- // the count
		}
		name = strings.Join(f[:max(k, 1)], ",")
	}
	if len(part) >= 3 {
		last := part[len(part)-1]
		if _, n, ok := strings.Cut(last, ","); ok && n != "" {
			name = n
		}
	}
	if name == "" {
		return scene.Color{}, false
	}
	alt, ok := bestAlternate(alts)
	if !ok {
		alt = black
	}
	return spotColor(name, tint, alt), true
}

func isModelName(s string) bool {
	for _, p := range []string{"CMYK", "RGB", "LAB", "GRAY", "HSB", "HLS"} {
		if rest, ok := strings.CutPrefix(s, p); ok && strings.Trim(rest, "0123456789") == "" {
			return true
		}
	}
	return false
}

// parseDocPalette reads color/docPalette.xml: the named colours by their index.
func parseDocPalette(b []byte) map[int]paletteEntry {
	var x struct {
		CS []struct {
			Name  string `xml:"name,attr"`
			ID    string `xml:"fixedID,attr"`
			Color []struct {
				CS    string `xml:"cs,attr"`
				Tints string `xml:"tints,attr"`
			} `xml:"color"`
		} `xml:"colorspaces>cs"`
	}
	if xml.Unmarshal(b, &x) != nil {
		return nil
	}
	out := map[int]paletteEntry{}
	for _, cs := range x.CS {
		id, err := strconv.Atoi(cs.ID)
		if err != nil {
			continue
		}
		var alts []scene.Color
		for _, c := range cs.Color {
			var v [4]float64
			for i, s := range strings.Split(c.Tints, ",") {
				if i < 4 {
					v[i], _ = strconv.ParseFloat(strings.TrimSpace(s), 64)
				}
			}
			switch strings.ToUpper(c.CS) {
			case "CMYK":
				alts = append(alts, cmyk(v[0], v[1], v[2], v[3]))
			case "RGB":
				alts = append(alts, rgb(v[0], v[1], v[2]))
			case "GRAY":
				alts = append(alts, gray(v[0]))
			case "LAB":
				alts = append(alts, lab(v[0]*100, v[1]*255-128, v[2]*255-128))
			}
		}
		e := paletteEntry{name: cs.Name, alt: black}
		if a, ok := bestAlternate(alts); ok {
			e.alt = a
		}
		out[id] = e
	}
	return out
}
