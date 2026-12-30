package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	. "cdr2affinity/internal/cdrtest"
	"cdr2affinity/scene"
)

// The report must give the numbers of outlines that are really in the PDF.
func TestReportIsTrue(t *testing.T) {
	names := []string{"CutContour", "Cut Contour", "cutcontour", "CutContour ", "Gold", "White Ink"}
	var outlines [][]byte
	for i, n := range names {
		outlines = append(outlines, Outline(i+1, 2, 0.25, nil, Spot(n, 100, 0x6400)))
	}
	none := len(names) + 1
	outlines = append(outlines, Outline(none, 1, 0.5, nil, Color(2, 0x64000000)))
	fills := [][]byte{Fill(2510, 1, 1, Spot("White Ink", 100, 0x0a)), Fill(2510, 2, 1, Color(2, 0x6400)), Fill(2510, 3, 1, Spot("CutContour", 100, 0x6400))}

	// box is a square of one inch with an outline, 1 = CutContour, and a fill, 0 = none.
	box := func(line, fill int, more ...Arg) []byte {
		args := append([]Arg{OutlineID(line), Rectangle(1, 1)}, more...)
		if fill > 0 {
			args = append(args, FillID(fill))
		}
		return Obj(1, At(0, 0), args)
	}
	layer := func(name, guid string, flags uint32, objs ...[]byte) []byte {
		return List("layr", append([][]byte{Inline("flgs", 4, flags), List("lgob", Loda(0, Name(name), NewArg(0x9c72, []byte(guid))))}, objs...)...)
	}
	const master, guid = 0x10000, "0123456789abcdef"
	words := func(font string) []byte {
		style := strings.Replace(TextStyle, `"font":"Arial"`, `"font":"`+font+`"`, 1)
		return Obj(4, At(0, 0), []Arg{OutlineID(none), JSON(style)}, Text("words", style, At(0, 0)))
	}
	picture := Obj(5, At(0, 0), []Arg{OutlineID(none), Picture(9, 1, 1, 1)})
	pageOf := func(objs ...[]byte) []byte { return Page(false, "", Layer(0, "Print", 0, objs...)) }

	for _, c := range []struct {
		name  string
		pages [][]byte
		want  []scene.SpotUse // without lengths
	}{
		{"groups", [][]byte{pageOf(box(1, 0), Group(nil, box(1, 0), Group(nil, box(1, 2), box(5, 0)), box(none, 2)))},
			[]scene.SpotUse{{Name: "CutContour", Outlines: 3, Cut: true}, {Name: "Gold", Outlines: 1}}},
		{"PowerClip", [][]byte{pageOf(box(1, 2, ClipContent(7)), Group(nil, SpreadID(7), box(1, 0), box(1, 1)))},
			[]scene.SpotUse{{Name: "CutContour", Outlines: 3, Cut: true}, {Name: "White Ink", Fills: 1}}},
		{"PowerClip in PowerClip", [][]byte{pageOf(box(none, 0, ClipContent(7)),
			Group(nil, SpreadID(7), box(1, 0), box(1, 0, ClipContent(8))), Group(nil, SpreadID(8), box(1, 0)))},
			[]scene.SpotUse{{Name: "CutContour", Outlines: 3, Cut: true}}},
		{"master layer on three pages", [][]byte{Page(true, "", layer("All", guid, master, box(1, 0), Group(nil, box(1, 0)))),
			Page(false, "", layer("All", guid, master), Layer(0, "Own", 0, box(1, 0))),
			Page(false, "", layer("All", guid, master|Hidden)), Page(false, "", layer("All", guid, master))},
			[]scene.SpotUse{{Name: "CutContour", Outlines: 7, Hidden: 2, Cut: true}}},
		{"hidden and not printing", [][]byte{Page(false, "", Layer(0, "a", Hidden, box(1, 3)), Layer(0, "b", NoPrint, box(1, 0), box(none, 1)), Layer(0, "c", 0, box(1, 0)))},
			[]scene.SpotUse{{Name: "CutContour", Outlines: 3, Fills: 1, Hidden: 2, Cut: true}, {Name: "White Ink", Fills: 1, Hidden: 1}}},
		{"text and picture", [][]byte{pageOf(words("Arial"), picture)}, nil},
		{"fills only", [][]byte{pageOf(box(none, 3), box(none, 1), box(none, 2))},
			[]scene.SpotUse{{Name: "CutContour", Fills: 1, Cut: true}, {Name: "White Ink", Fills: 1}}},
		{"missing font", [][]byte{pageOf(words("Zz No Such Font"))}, nil},
		{"near misses", [][]byte{pageOf(box(2, 0), box(3, 0), box(3, 0), box(4, 0), box(1, 0))},
			[]scene.SpotUse{{Name: "Cut Contour", Outlines: 1, Cut: true}, {Name: "CutContour", Outlines: 1, Cut: true},
				{Name: "CutContour ", Outlines: 1, Cut: true}, {Name: "cutcontour", Outlines: 2, Cut: true}}},
		{"half transparent", [][]byte{pageOf(box(1, 2, Transparency(50, 0)))}, []scene.SpotUse{{Name: "CutContour", Outlines: 1, Cut: true}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			parts := append([][]byte{List("bmpt", RGB24(9, 5, 4, false)), Doc(8, 6, fills, outlines)}, c.pages...)
			p, rep := mustConvert(t, Zip(map[string][]byte{"content/root.dat": Root(2510, parts...)}))
			inPDF, told := map[string]int{}, map[string]int{}
			for _, pg := range p.Pages {
				for n, k := range pg.Strokes {
					if n != "" {
						inPDF[n] += k
					}
				}
			}
			var got []scene.SpotUse
			for _, u := range rep.Spots {
				if u.Outlines > 0 {
					told[u.Name] = u.Outlines
				}
				if want := float64(u.Outlines) * 288; u.Length < want-1 || u.Length > want+1 {
					t.Errorf("%q: %v points of outlines, want %v", u.Name, u.Length, want)
				}
				u.Length = 0
				got = append(got, u)
			}
			if !reflect.DeepEqual(told, inPDF) {
				t.Errorf("report %q, PDF %q", fmt.Sprint(told), fmt.Sprint(inPDF))
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
			if rep.Pages != len(p.Pages) {
				t.Errorf("%d pages, the PDF has %d", rep.Pages, len(p.Pages))
			}
			for _, f := range rep.Fonts {
				if strings.HasPrefix(f.Name, "Zz") && !f.Missing {
					t.Errorf("%+v", f)
				}
			}
			if c.name == "missing font" && len(rep.Fonts) != 1 {
				t.Errorf("fonts %+v", rep.Fonts)
			}
			if c.name == "text and picture" && p.Images != 1 {
				t.Error("no picture")
			}
		})
	}
}
