package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cdr2affinity/internal/cdrtest"
	"cdr2affinity/scene"
)

func convertBytes(t testing.TB, cdr []byte) ([]byte, *scene.Report, error) {
	t.Helper()
	in := filepath.Join(t.TempDir(), "drawing.cdr")
	if err := os.WriteFile(in, cdr, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	rep, err := convert(in, &out)
	return out.Bytes(), rep, err
}

func mustConvert(t testing.TB, cdr []byte) (*cdrtest.PDF, *scene.Report) {
	t.Helper()
	b, rep, err := convertBytes(t, cdr)
	if err != nil {
		t.Fatal(err)
	}
	p, err := cdrtest.ReadPDF(b)
	if err != nil {
		t.Fatal(err)
	}
	return p, rep
}

// The same drawing in the files of every version, with the data in one place or in streams, must
// give the same pages.
func TestEveryVersion(t *testing.T) {
	var first *cdrtest.PDF
	for _, v := range cdrtest.Versions {
		for _, streams := range []bool{false, true} {
			t.Run(fmt.Sprint(v, " streams ", streams), func(t *testing.T) {
				p, rep := mustConvert(t, cdrtest.Drawing(v, streams))
				if rep.Pages != 2 || len(p.Pages) != 2 {
					t.Fatalf("%d pages, report says %d", len(p.Pages), rep.Pages)
				}
				for i := range p.Pages {
					layers := p.Pages[i].Layers
					if n := len(layers); n > 0 && layers[n-1] == "CorelDRAW page" {
						layers = layers[:n-1] // added because artwork lies beside the page
					}
					if !reflect.DeepEqual(layers, cdrtest.Layers[i]) {
						t.Errorf("page %d: layers %q, want %q", i+1, layers, cdrtest.Layers[i])
					}
					for name, n := range cdrtest.Strokes[i] {
						if p.Pages[i].Strokes[name] != n {
							t.Errorf("page %d: %d outlines in %s, want %d", i+1, p.Pages[i].Strokes[name], name, n)
						}
					}
				}
				one := p.Pages[0]
				if got := fmt.Sprint(one.Spots); got != "[CutContour CutContour2 White Ink]" {
					t.Error("spot colours", got)
				}
				if one.ByLayer["Κοπή"] != 6 || one.ByLayer["Print"] != 2 {
					t.Error("cut lines by layer", one.ByLayer)
				}
				if one.Box != [4]float64{0, 0, 576, 432} {
					t.Error("page size", one.Box)
				}
				if two := p.Pages[1]; two.Box[0] > -1152 || two.Box[2] != 576 {
					t.Error("the page does not show the artwork beside it", two.Box)
				}
				if p.Images != 1 || one.Clips != 2 {
					t.Errorf("%d pictures, %d clips; want 1 and 2 (crop and PowerClip)", p.Images, one.Clips)
				}
				for _, s := range []string{"/ca .5", "/BM/Multiply", "/ShadingType 2", "/ShadingType 3", "] 0 d"} {
					if !strings.Contains(one.Content, s) {
						t.Errorf("page 1 has no %s", s)
					}
				}
				if p.Fonts == 0 {
					t.Log("no fonts on this computer: the text was not checked")
				} else if !strings.Contains(one.Content, "BT\n") {
					t.Error("the text is missing")
				}
				if first == nil {
					first = p
				}
				for i := range p.Pages {
					if p.Pages[i].Content != first.Pages[i].Content {
						t.Errorf("page %d is not the same as in version %d", i+1, cdrtest.Versions[0])
					}
				}
			})
		}
	}
}
