package cdrtest

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// PDF is what the tests want to know about a PDF file. ReadPDF understands only files written by
// this program: one xref table, no object streams.
type PDF struct {
	Pages  []PDFPage
	Fonts  int
	Images int
}

type PDFPage struct {
	Box    [4]float64
	Layers []string // names, back to front
	// Strokes counts the painted outlines by the name of their spot colour, "" = other colours.
	Strokes map[string]int
	ByLayer map[string]int // spot outlines in each layer
	Spots   []string       // names of all Separation colours used in fills and outlines, sorted
	Clips   int
	// Content is everything painted, with the groups written out in place and the names of resources
	// replaced by what they stand for.
	Content string
}

type pdfFile struct {
	objs map[string]pdfObj // by "12 0 R"
}

type pdfObj struct {
	dict   string
	stream []byte
}

var (
	reRef    = regexp.MustCompile(`\d+ 0 R`)
	reRes    = regexp.MustCompile(`/([A-Za-z0-9]+) (\d+ 0 R)`)
	reLength = regexp.MustCompile(`/Length (\d+)( 0 R)?>>stream\n$`)
	reSep    = regexp.MustCompile(`/Separation/((?:[^/\[\]<>()% ])*)`)
	reHex    = regexp.MustCompile(`#[0-9A-F]{2}`)
)

func ReadPDF(b []byte) (*PDF, error) {
	i := bytes.LastIndex(b, []byte("startxref\n"))
	if i < 0 || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		return nil, errors.New("no end of file")
	}
	at, _ := strconv.Atoi(strings.TrimSpace(string(b[i+10 : len(b)-6])))
	if at <= 0 || at > i || !bytes.HasPrefix(b[at:], []byte("xref\n0 ")) {
		return nil, errors.New("no xref table")
	}
	f := &pdfFile{objs: map[string]pdfObj{}}
	lines := strings.Split(string(b[at:i]), "\n")
	size, _ := strconv.Atoi(strings.TrimPrefix(lines[1], "0 "))
	if size < 1 || len(lines) < size+3 {
		return nil, errors.New("short xref table")
	}
	for n := 1; n < size; n++ {
		o, err := strconv.Atoi(lines[2+n][:10])
		head := fmt.Sprintf("%d 0 obj\n", n)
		if err != nil || o >= at || !bytes.HasPrefix(b[o:], []byte(head)) {
			return nil, fmt.Errorf("object %d is not at %d", n, o)
		}
		rest := b[o+len(head) : at]
		nl := bytes.IndexByte(rest, '\n')
		if nl < 0 {
			return nil, fmt.Errorf("object %d has no end", n)
		}
		x := pdfObj{dict: string(rest[:nl+1])}
		if m := reLength.FindStringSubmatch(x.dict); m != nil && m[2] == "" {
			l, _ := strconv.Atoi(m[1])
			if l > len(rest)-nl-1 || !bytes.HasPrefix(rest[nl+1+l:], []byte("\nendstream\nendobj\n")) {
				return nil, fmt.Errorf("stream %d has a wrong length", n)
			}
			x.stream = rest[nl+1 : nl+1+l]
		}
		f.objs[fmt.Sprintf("%d 0 R", n)] = x
	}
	p := &PDF{}
	var root string
	for _, o := range f.objs {
		switch {
		case strings.HasPrefix(o.dict, "<</Type/Pages"):
			root = o.dict
		case strings.Contains(o.dict, "/Subtype/Type0"):
			p.Fonts++
		case strings.Contains(o.dict, "/Subtype/Image") && strings.Contains(o.dict, "/ColorSpace/DeviceRGB"):
			p.Images++
		}
	}
	for _, r := range reRef.FindAllString(root, -1) {
		pg, err := f.page(f.objs[r].dict)
		if err != nil {
			return nil, err
		}
		p.Pages = append(p.Pages, *pg)
	}
	return p, nil
}

func (f *pdfFile) inflate(ref string) (string, error) {
	z, err := zlib.NewReader(bytes.NewReader(f.objs[ref].stream))
	if err != nil {
		return "", fmt.Errorf("%s: %w", ref, err)
	}
	b, err := io.ReadAll(z)
	return string(b), err
}

func (f *pdfFile) page(dict string) (*PDFPage, error) {
	p := &PDFPage{Strokes: map[string]int{}, ByLayer: map[string]int{}}
	_, box, _ := strings.Cut(dict, "/MediaBox[")
	fmt.Sscan(box, &p.Box[0], &p.Box[1], &p.Box[2], &p.Box[3])
	body, _, _ := strings.Cut(dict[strings.Index(dict, "/Contents ")+10:], " 0 R")
	r := &painter{f: f, p: p, spots: map[string]bool{}}
	if err := r.run(body+" 0 R", dict, 0); err != nil {
		return nil, err
	}
	p.Spots, p.Content = sorted(r.spots), r.out.String()
	return p, nil
}

type painter struct {
	f     *pdfFile
	p     *PDFPage
	layer string
	spots map[string]bool
	out   strings.Builder
}

type paintState struct{ line, fill string }

// run follows one content stream. Forms start with the state of the place where they are used.
func (r *painter) run(ref, dict string, depth int) error {
	if depth > 1000 {
		return errors.New("forms inside themselves")
	}
	s, err := r.f.inflate(ref)
	if err != nil {
		return err
	}
	res := map[string]string{}
	if i := strings.Index(dict, "/Resources<<"); i >= 0 {
		for _, m := range reRes.FindAllStringSubmatch(dict[i+12:], -1) {
			res[m[1]] = m[2]
		}
	}
	st := paintState{}
	var stack []paintState
	for l := range strings.Lines(s) {
		w := strings.Fields(l)
		show := make([]string, len(w))
		for i, x := range w {
			show[i] = x
			if x[0] == '/' {
				if o, ok := res[x[1:]]; ok && !strings.Contains(r.f.objs[o].dict, "/Subtype/Type0") {
					show[i] = "{" + reRef.ReplaceAllString(strings.TrimSpace(r.f.objs[o].dict), "ref") + "}"
				}
			}
		}
		form := false
		for i, x := range w {
			switch x {
			case "q":
				stack = append(stack, st)
			case "Q":
				if len(stack) == 0 {
					return errors.New("Q without q")
				}
				st, stack = stack[len(stack)-1], stack[:len(stack)-1]
			case "BDC":
				r.layer = textOf(r.f.objs[res[w[i-1][1:]]].dict)
				r.p.Layers = append(r.p.Layers, r.layer)
			case "CS", "cs":
				name := separation(r.f.objs[res[w[i-1][1:]]].dict)
				if name != "" {
					r.spots[name] = true
				}
				if x == "CS" {
					st.line = name
				} else {
					st.fill = name
				}
			case "K", "RG", "G":
				st.line = ""
			case "k", "rg", "g":
				st.fill = ""
			case "S", "B", "B*":
				r.p.Strokes[st.line]++
				if st.line != "" {
					r.p.ByLayer[r.layer]++
				}
			case "W", "W*":
				r.p.Clips++
			case "Do":
				o := res[w[i-1][1:]]
				if d := r.f.objs[o].dict; strings.Contains(d, "/Subtype/Form") {
					form = true
					r.out.WriteString("group {\n")
					if err := r.run(o, d, depth+1); err != nil {
						return err
					}
					r.out.WriteString("}\n")
				}
			}
		}
		if !form {
			r.out.WriteString(strings.Join(show, " ") + "\n")
		}
	}
	if len(stack) != 0 {
		return errors.New("q without Q")
	}
	return nil
}

func separation(dict string) string {
	m := reSep.FindStringSubmatch(dict)
	if m == nil {
		return ""
	}
	return reHex.ReplaceAllStringFunc(m[1], func(s string) string {
		v, _ := strconv.ParseUint(s[1:], 16, 8)
		return string([]byte{byte(v)})
	})
}

// textOf gives the /Name of an object that is written as UTF-16.
func textOf(dict string) string {
	_, h, _ := strings.Cut(dict, "/Name<FEFF")
	h, _, _ = strings.Cut(h, ">")
	var u []uint16
	for ; len(h) >= 4; h = h[4:] {
		v, _ := strconv.ParseUint(h[:4], 16, 16)
		u = append(u, uint16(v))
	}
	return string(utf16.Decode(u))
}
