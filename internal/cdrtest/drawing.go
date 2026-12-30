package cdrtest

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func sorted[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

// Versions are the file versions of CorelDRAW 2022, 2023, 2024, 2025 and 2026.
var Versions = []uint32{2400, 2430, 2510, 2600, 2700}

// What Drawing holds, for the tests. Names of layers are listed from back to front.
var (
	Layers = [][]string{{"Print", "Κοπή"}, {"Σελίδα δύο", "Hidden"}}
	// Strokes counts the outlines in spot colours on each page.
	Strokes = []map[string]int{{"CutContour": 7, "CutContour2": 1}, {"CutContour": 2, "Χάραξη": 1}}
)

const (
	GreekText = "Κοπή αυτοκόλλητου A4"

	magenta = 0x00006400 // CMYK in percent, lowest byte is cyan
	guid0   = "00000000-0000-0000-0000-000000000000"
	plain   = `{"fill":{"type":"1","primaryColor":"CMYK,USER,0,100,0,0,100,` + guid0 + `"},"outline":{"width":"0"}}`
	noFill  = `{"fill":{"type":"0"},"outline":{"width":"%d","color":"SPOT,USER,1,100,` + guid0 + `,~,%s,1,CMYK255,USER,0,255,0,0,100,` + guid0 + `,~,` + guid0 + `,%[2]s"}}`
	// TextStyle is the style of the text.
	TextStyle = `{"character":{"latin":{"charset":"161","font":"Arial","size":"84667","weight":"64"},` +
		`"fill":{"type":"1","primaryColor":"CMYK,USER,0,0,0,100,100,` + guid0 + `"},"outline":{"width":"0"}},` +
		`"paragraph":{"interLineSpacing":"1000000","beforeParaSpacing":"1000000"}}`
)

func cutJSON(name string) Arg { return JSON(fmt.Sprintf(noFill, 882, name)) }

// Drawing is a file of two pages of 8 x 6 inches with a bit of everything: layers, nested groups, curves,
// rectangles, cut lines, gradients, a dashed line, Greek text, a cropped picture with a cut line, a
// PowerClip, transparency and an object with a style from the style sheet. With streams, the data lie
// in content/data/ like in real files, else in root.dat.
func Drawing(version uint32, streams bool) []byte { return Zip(Files(version, streams)) }

// Files gives the files inside Drawing by name, for tests that damage them.
func Files(version uint32, streams bool) map[string][]byte {
	root := drawingRoot(version)
	files := map[string][]byte{"content/root.dat": root}
	if streams {
		files = Split(root)
	}
	files["color/docPalette.xml"] = []byte(`<?xml version="1.0"?>` + "\n" + `<palette guid="` + guid0 + `" name="Document Palette"><colorspaces>` +
		`<cs name="CutContour" fixedID="1" version="1500"><color cs="CMYK" tints="0,1,0,0"/></cs></colorspaces></palette>`)
	files["styles/document.cdss"] = fmt.Appendf(nil, `{"version":%d,"style":{"~graphic~":%s,"Cut":%s}}`, version,
		`{"fill":{"type":"0"},"outline":{"width":"0"}}`, fmt.Sprintf(noFill, 882, "CutContour"))
	files["META-INF/metadata.xml"] = fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8" ?>`+"\n"+
		`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" `+
		`xmlns:cdr="http://namespace.corel.com/cdr/metadata/1.0/"><cdr:CoreVersion>%d</cdr:CoreVersion></rdf:Description></rdf:RDF></x:xmpmeta>`, version)
	return files
}

func drawingRoot(v uint32) []byte {
	const (
		fMagenta, fGradient, fRadial, fSpot = 1, 2, 3, 4
		oNone, oCut, oDash, oCut2, oEngrave = 1, 2, 3, 4, 5
	)
	cut := func(kind int, m Matrix, geom Arg, more ...Arg) []byte {
		return Obj(kind, m, append([]Arg{OutlineID(oCut), geom, cutJSON("CutContour")}, more...))
	}
	filled := func(kind int, fill int, m Matrix, geom Arg, more ...Arg) []byte {
		js := plain
		if fill != fMagenta { // the style text must not tell another fill than the record
			js = `{"outline":{"width":"0"}}`
		}
		return Obj(kind, m, append([]Arg{OutlineID(oNone), FillID(fill), geom, JSON(js)}, more...))
	}
	heart := Curve(Node{0, 0, 8}, Node{-0.6, 0.5, 0xc0}, Node{-0.4, 1, 0xc0}, Node{0, 0.7, 0x80},
		Node{0.4, 1, 0xc0}, Node{0.6, 0.5, 0xc0}, Node{0, 0, 0x88})
	wave := Curve(Node{0, 0, 0}, Node{0.5, 0.5, 0xc0}, Node{1, -0.5, 0xc0}, Node{1.5, 0, 0x80}, Node{2, 0.2, 0x40})

	doc := Doc(8, 6,
		[][]byte{
			Fill(v, fMagenta, 1, Color(2, magenta)),
			Fill(v, fGradient, 2, Gradient(1, Color(5, 0xff0000), Color(5, 0x0000ff)), GradientMatrix()),
			Fill(v, fRadial, 2, Gradient(2, Color(2, 0x00640000), Color(2, 100)), GradientMatrix()),
			Fill(v, fSpot, 1, Spot("White Ink", 50, 0x0a000000)),
		},
		[][]byte{
			Outline(oNone, 1, 0.5, nil, Color(2, 0x64000000)),
			Outline(oCut, 2, 0.25, nil, Spot("CutContour", 100, magenta)),
			Outline(oDash, 4, 3, []uint16{3, 2}, Color(2, 0x64000000)),
			Outline(oCut2, 2, 0.25, nil, Spot("CutContour2", 100, 0x00646400)),
			Outline(oEngrave, 2, 0.5, nil, Spot("Χάραξη", 100, 100)),
		})

	textAt := At(-3, -2.5)
	page1 := Page(false, "",
		Layer(12, "Guides", 0, cut(1, At(0, 0), Rectangle(1, 1))), // never drawn
		Layer(0, "Κοπή", Locked,
			cut(1, At(-3, 2), Rectangle(1.5, 0.5), Name("frame")),
			Obj(3, At(0, 1.5), []Arg{OutlineID(oCut2), heart, cutJSON("CutContour2")}),
			Group([]Arg{Name("outer")},
				cut(2, At(2, 2), Ellipse(0.5, 0.5)),
				Group(nil, cut(2, At(3, 2), Ellipse(0.5, 0.25)), filled(1, fSpot, At(3, 1), Rectangle(0.25, 0.25)))),
			Obj(1, At(-3, 1), []Arg{StyleName("Cut"), Rectangle(0.5, 0.5)}), // everything from the style sheet
			cut(3, At(1, 1), wave), // open
		),
		Layer(0, "Print", 0,
			filled(1, fMagenta, At(-3.5, -1), Rectangle(1, 1), Transparency(50, 0)),
			filled(2, fRadial, At(-2, -1), Ellipse(1, 1)),
			Obj(1, At(-0.5, -1), []Arg{OutlineID(oCut), FillID(fGradient), Rectangle(1, 1), JSON(`{}`)}),
			Obj(3, At(1, -0.5), []Arg{OutlineID(oDash), wave}),
			Obj(4, textAt, []Arg{OutlineID(oNone), JSON(TextStyle), Name("words")}, Text(GreekText, TextStyle, textAt)),
			Obj(5, At(1, -2.5), []Arg{OutlineID(oCut), Picture(9, 1, 1, 0.5), cutJSON("CutContour"), Name("photo")}),
			Obj(2, At(2.5, -2.5), []Arg{OutlineID(oNone), Ellipse(1, 1), JSON(plain), ClipContent(77), Name("clip")}),
			Group([]Arg{Name("inside")}, SpreadID(77),
				filled(1, fMagenta, At(2.4, -2.4), Rectangle(2, 0.5)),
				filled(1, fGradient, At(2.6, -2.9), Rectangle(0.5, 1))),
			filled(1, fMagenta, At(-3.9, -2.9), Rectangle(7.8, 5.8), Transparency(0, 9)),
		),
	)
	page2 := Page(false, "Second",
		Layer(0, "Hidden", Hidden, cut(1, At(-1, -1), Rectangle(2, 2))),
		Layer(0, "Σελίδα δύο", 0,
			Obj(2, At(-1, 0), []Arg{OutlineID(oEngrave), FillID(fMagenta), Ellipse(1, 2)}),
			cut(1, At(-20, 0), Rectangle(1, 1)), // beside the page
		),
	)
	master := Page(true, "", Layer(11, "Grid", 0), Layer(17, "Desktop", 0))
	return Root(v, List("bmpt", RGB24(9, 5, 4, true)), doc, master, page1, page2)
}

// Nested is a drawing with one cut line inside n groups.
func Nested(n int) []byte {
	in := string(Obj(1, At(0, 0), []Arg{Rectangle(1, 1), cutJSON("CutContour")}))
	// building from the inside out would copy the data n times
	head := Put(List("lgob", Loda(0)))
	var b strings.Builder
	for i := range n {
		b.Write(Put("LIST", (n-1-i)*(12+len(head))+4+len(head)+len(in), "grp ", head))
	}
	b.WriteString(in)
	return Root(2510, Doc(8, 6, nil, nil), Page(false, "", Layer(0, "Deep", 0, []byte(b.String()))))
}
