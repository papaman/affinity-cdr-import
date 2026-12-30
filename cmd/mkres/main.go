// Command mkres draws the program icon and writes the Windows resources (icon, version,
// manifest) as a COFF object, which "go build" links into the exe because of its .syso name.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"sort"
	"unicode/utf16"

	"cdr2affinity/shell"
)

const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="CDRtoAffinity" version="` + shell.AppVersion + `.0" processorArchitecture="*"/>
  <description>CDR to Affinity</description>
  <dependency><dependentAssembly>
    <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
  </dependentAssembly></dependency>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges>
    <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
  </requestedPrivileges></security></trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application>
    <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
  </application></compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
    <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
    <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
    <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
    <activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>
  </windowsSettings></application>
</assembly>
`

var le = binary.LittleEndian

type resource struct {
	typ, id int
	data    []byte
}

func main() {
	out := flag.String("o", "rsrc_windows_amd64.syso", "object file")
	ico := flag.String("ico", "", "also write the icon as an .ico file")
	flag.Parse()
	log.SetFlags(0)

	var res []resource
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	group := []byte{0, 0, 1, 0, byte(len(sizes)), 0}
	file := bytes.Clone(group)
	offset := len(group) + 16*len(sizes)
	var images []byte
	for i, n := range sizes {
		b := iconImage(n)
		dir := []byte{byte(n), byte(n), 0, 0, 1, 0, 32, 0} // 256 is written as 0
		dir = le.AppendUint32(dir, uint32(len(b)))
		group = le.AppendUint16(append(group, dir...), uint16(i+1))
		file = le.AppendUint32(append(file, dir...), uint32(offset+len(images)))
		images = append(images, b...)
		res = append(res, resource{3, i + 1, b})
	}
	res = append(res, resource{14, 1, group}, resource{16, 1, version()}, resource{24, 1, []byte(manifest)})
	check(os.WriteFile(*out, coff(res), 0o644))
	if *ico != "" {
		check(os.WriteFile(*ico, append(file, images...), 0o644))
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// ---- icon: a pen curve with its nodes and handles on a dark tile, with an arrow head ----

type pt struct{ x, y float64 }

func iconImage(n int) []byte {
	img := draw(n)
	if n > 64 {
		var b bytes.Buffer
		check(png.Encode(&b, img))
		return b.Bytes()
	}
	b := le.AppendUint32(nil, 40)
	b = le.AppendUint32(b, uint32(n))
	b = le.AppendUint32(b, uint32(2*n))
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, 32)
	b = append(b, make([]byte, 24)...)
	for y := n - 1; y >= 0; y-- {
		for x := 0; x < n; x++ {
			c := img.NRGBAAt(x, y)
			b = append(b, c.B, c.G, c.R, c.A)
		}
	}
	return append(b, make([]byte, (n+31)/32*4*n)...) // the old 1-bit mask; alpha is used instead
}

func draw(n int) *image.NRGBA {
	const ss = 8
	small := n < 32 // fewer details, thicker lines
	curve := func(t float64) pt {
		p := [4]pt{{.20, .74}, {.24, .20}, {.60, .98}, {.74, .36}}
		u := 1 - t
		a, b, c, d := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
		return pt{a*p[0].x + b*p[1].x + c*p[2].x + d*p[3].x, a*p[0].y + b*p[1].y + c*p[2].y + d*p[3].y}
	}
	var line []pt
	for i := 0; i <= 48; i++ {
		line = append(line, curve(float64(i)/48))
	}
	width, node := .045, .075
	if small {
		width, node = .065, .11
	}
	seg := func(p, a, b pt) float64 {
		dx, dy := b.x-a.x, b.y-a.y
		t := math.Max(0, math.Min(1, ((p.x-a.x)*dx+(p.y-a.y)*dy)/(dx*dx+dy*dy)))
		return math.Hypot(p.x-a.x-t*dx, p.y-a.y-t*dy)
	}
	at := func(p pt) (r, g, b, a float64) {
		const m, rad = .03, .20
		dx, dy := math.Max(math.Abs(p.x-.5)-(.5-m-rad), 0), math.Max(math.Abs(p.y-.5)-(.5-m-rad), 0)
		if math.Hypot(dx, dy) > rad {
			return 0, 0, 0, 0
		}
		// arrow head at the end of the curve
		tip, l, rr := pt{.80, .13}, pt{.60, .37}, pt{.88, .43}
		side := func(a, b pt) float64 { return (b.x-a.x)*(p.y-a.y) - (b.y-a.y)*(p.x-a.x) }
		if s1, s2, s3 := side(tip, rr), side(rr, l), side(l, tip); s1 >= 0 && s2 >= 0 && s3 >= 0 {
			return 1, .72, .20, 1
		}
		if math.Abs(p.x-line[0].x) < node && math.Abs(p.y-line[0].y) < node {
			return 1, 1, 1, 1
		}
		for i := 1; i < len(line); i++ {
			if seg(p, line[i-1], line[i]) < width {
				return 1, 1, 1, 1
			}
		}
		if !small {
			h := pt{.27, .22}
			if math.Hypot(p.x-h.x, p.y-h.y) < .05 || seg(p, line[0], h) < .014 {
				return .45, .85, .80, 1
			}
		}
		return .07 + .03*p.y, .33 - .12*p.y, .38 - .08*p.y, 1
	}
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a float64
			for i := 0; i < ss*ss; i++ {
				cr, cg, cb, ca := at(pt{(float64(x) + (float64(i%ss)+.5)/ss) / float64(n), (float64(y) + (float64(i/ss)+.5)/ss) / float64(n)})
				r, g, b, a = r+cr*ca, g+cg*ca, b+cb*ca, a+ca
			}
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r/a*255 + .5), uint8(g/a*255 + .5), uint8(b/a*255 + .5), uint8(a/(ss*ss)*255 + .5)})
			}
		}
	}
	return img
}

// ---- VERSIONINFO ----

func utf16z(s string) (b []byte) {
	for _, c := range append(utf16.Encode([]rune(s)), 0) {
		b = le.AppendUint16(b, c)
	}
	return b
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// block is one node of the tree: length, value length, type, key, value, children.
func block(key string, text bool, valueLen int, value []byte, children ...[]byte) []byte {
	b := []byte{0, 0, 0, 0, 0, 0}
	le.PutUint16(b[2:], uint16(valueLen))
	if text {
		b[4] = 1
	}
	b = append(pad4(append(b, utf16z(key)...)), value...)
	for _, c := range children {
		b = append(pad4(b), c...)
	}
	le.PutUint16(b, uint16(len(b)))
	return b
}

func version() []byte {
	var v [4]uint32
	i := 0
	for _, c := range shell.AppVersion {
		if c == '.' {
			i++
		} else {
			v[i] = v[i]*10 + uint32(c-'0')
		}
	}
	hi, lo := v[0]<<16|v[1], v[2]<<16|v[3]
	var fixed []byte
	for _, x := range []uint32{0xFEEF04BD, 0x10000, hi, lo, hi, lo, 0x3F, 0, 0x40004, 1, 0, 0, 0} {
		fixed = le.AppendUint32(fixed, x)
	}
	var strs [][]byte
	for _, s := range [][2]string{
		{"CompanyName", shell.AppName},
		{"FileDescription", shell.AppName},
		{"FileVersion", shell.AppVersion},
		{"InternalName", "cdr2affinity"},
		{"LegalCopyright", "Not a product of Corel, Canva or Serif"},
		{"OriginalFilename", shell.ExeName},
		{"ProductName", shell.AppName},
		{"ProductVersion", shell.AppVersion},
	} {
		val := utf16z(s[1])
		strs = append(strs, block(s[0], true, len(val)/2, val))
	}
	return block("VS_VERSION_INFO", false, len(fixed), fixed,
		block("StringFileInfo", true, 0, nil, block("040904B0", true, 0, nil, strs...)),
		block("VarFileInfo", true, 0, nil, block("Translation", false, 4, []byte{9, 4, 0xB0, 4})))
}

// ---- COFF object with one .rsrc section ----

func coff(res []resource) []byte {
	sort.SliceStable(res, func(i, j int) bool {
		if res[i].typ != res[j].typ {
			return res[i].typ < res[j].typ
		}
		return res[i].id < res[j].id
	})
	var types []int
	byType := map[int][]int{}
	for i, r := range res {
		if byType[r.typ] == nil {
			types = append(types, r.typ)
		}
		byType[r.typ] = append(byType[r.typ], i)
	}
	// Order: root directory, type directories, language directories, data entries, data.
	typeAt := 16 + 8*len(types)
	langAt := typeAt + 16*len(types) + 8*len(res)
	entryAt := langAt + 24*len(res)
	dataAt := (entryAt + 16*len(res) + 7) &^ 7

	dir := func(b []byte, n int) []byte {
		b = append(b, make([]byte, 14)...)
		return le.AppendUint16(b, uint16(n))
	}
	pair := func(b []byte, id, off int) []byte {
		return le.AppendUint32(le.AppendUint32(b, uint32(id)), uint32(off))
	}
	const sub = 1 << 31
	s := dir(nil, len(types))
	at := typeAt
	for _, t := range types {
		s = pair(s, t, sub|at)
		at += 16 + 8*len(byType[t])
	}
	for _, t := range types {
		s = dir(s, len(byType[t]))
		for _, i := range byType[t] {
			s = pair(s, res[i].id, sub|(langAt+24*i))
		}
	}
	for i := range res {
		s = pair(dir(s, 1), 0x409, entryAt+16*i)
	}
	var data []byte
	var relocs []int
	for _, r := range res {
		relocs = append(relocs, len(s))
		s = pair(s, dataAt+len(data), len(r.data))
		s = append(s, make([]byte, 8)...)
		data = append(data, r.data...)
		for len(data)%8 != 0 {
			data = append(data, 0)
		}
	}
	for len(s) < dataAt {
		s = append(s, 0)
	}
	s = append(s, data...)

	const head = 20 + 40
	b := le.AppendUint16(nil, 0x8664)
	b = le.AppendUint16(b, 1) // sections
	b = le.AppendUint32(b, 0)
	b = le.AppendUint32(b, uint32(head+len(s)+10*len(relocs))) // symbol table
	b = le.AppendUint32(b, 1)
	b = le.AppendUint32(b, 0)
	b = append(b, ".rsrc\x00\x00\x00"...)
	b = append(b, make([]byte, 8)...)
	b = le.AppendUint32(b, uint32(len(s)))
	b = le.AppendUint32(b, head)
	b = le.AppendUint32(b, uint32(head+len(s)))
	b = le.AppendUint32(b, 0)
	b = le.AppendUint16(b, uint16(len(relocs)))
	b = le.AppendUint16(b, 0)
	b = le.AppendUint32(b, 0x40000040) // initialised data, readable
	b = append(b, s...)
	for _, r := range relocs {
		b = le.AppendUint32(b, uint32(r))
		b = le.AppendUint32(b, 0)
		b = le.AppendUint16(b, 3) // IMAGE_REL_AMD64_ADDR32NB
	}
	b = append(b, ".rsrc\x00\x00\x00"...)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, 0)
	b = append(b, 3, 0)          // static, no auxiliary records
	return le.AppendUint32(b, 4) // empty string table
}
