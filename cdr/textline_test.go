package cdr

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"cdr2affinity/scene"
)

const cutText = `"color":"SPOT,USER,1,50,00-11,~,CutContour : 0 255 0 0,1,CMYK255,USER,0,255,0,0,100,00,~,00-11,CutContour"`

// textNodes opens a drawing with one text whose outline has the given JSON.
func textNodes(t *testing.T, outline string, m [6]float64, args ...arg) (nodes []scene.Node, notes string) {
	t.Helper()
	style := strings.Replace(baseStyle, `"outline":{"width":"0"}`, outline, 1)
	txsm := buildTxsm(true, false, []txPara{{json: style, runs: []txRun{{text: "ab"}}}}, nil)
	obj := list("obj ", list("lgob", lodaRec(4, args...), list("trfl", trfdRec(m))), rec("txsm", txsm))
	d, err := openBytes(t, oneObject(2510, nil, obj))
	if err != nil {
		t.Fatal(err)
	}
	return d.Pages[0].Layers[0].Children, strings.Join(d.Warnings, "\n")
}

func textStroke(t *testing.T, nodes []scene.Node) *scene.Stroke {
	t.Helper()
	if len(nodes) != 1 {
		t.Fatalf("%d objects", len(nodes))
	}
	x, ok := nodes[0].(*scene.Text)
	if !ok {
		t.Fatalf("%T", nodes[0])
	}
	return x.Paras[0].Spans[0].Stroke
}

// The outline type of the style JSON does not switch a cutting line off.
func TestTextOutlineType(t *testing.T) {
	cut := spotColor("CutContour", .5, cmyk(0, 1, 0, 0))
	for typ, note := range map[string]bool{``: false, `"type":"0",`: false, `"type":"1",`: true, `"type":"2",`: true} {
		n, notes := textNodes(t, `"outline":{`+typ+`"width":"2540",`+cutText+`}`, unitAt)
		s := textStroke(t, n)
		if s == nil || s.Color != cut || !close2(s.Width, .72) {
			t.Errorf("%s: %+v", typ, s)
		}
		if strings.Contains(notes, "unknown kind") != note || !note && notes != "" {
			t.Errorf("%s: notes %q", typ, notes)
		}
		if n, notes = textNodes(t, `"outline":{`+typ+`"width":"0",`+cutText+`}`, unitAt); textStroke(t, n) != nil || notes != "" {
			t.Errorf("%s: width 0 gives an outline or a note %q", typ, notes)
		}
	}
}

func TestTextOutlineNotes(t *testing.T) {
	for js, want := range map[string]string{
		`"outline":{"width":"2540","color":"XYZ,1"}`:                       "outline colour of a text could not be read",
		`"outline":{"width":"2540"}`:                                       "outline colour of a text could not be read",
		`"outline":{"width":"thick",` + cutText + `}`:                      "outline of a text could not be read",
		`"outline":"new"`:                                                  "outline of a text could not be read",
		`"outline":{"width":"2540","dashDotSpec":"2,5,5",` + cutText + `}`: "dashed outline",
		`"outline":{"width":"2540","justification":"1",` + cutText + `}`:   "inside or outside",
		`"outline":{"width":"2540","aspect":"50",` + cutText + `}`:         "slanted pen",
	} {
		n, notes := textNodes(t, js, unitAt)
		if !strings.Contains(notes, want) {
			t.Errorf("%s: notes %q", js, notes)
		}
		if has := textStroke(t, n) != nil; has != strings.Contains(js, "2540") {
			t.Errorf("%s: outline %v", js, has)
		}
	}
}

func TestTextOutlineScale(t *testing.T) {
	big := [6]float64{3, 0, 0, 0, 3, 0}
	for on, want := range map[string]float64{"0": .72, "1": 2.16} {
		n, _ := textNodes(t, `"outline":{"width":"2540","scaleWithObject":"`+on+`",`+cutText+`}`, big)
		if s := textStroke(t, n); s == nil || !close2(s.Width, want) {
			t.Errorf("scale %s: %+v", on, s)
		}
	}
}

func TestTextOutlineBehind(t *testing.T) {
	js := `"outline":{"width":"%d","behindFill":"1",` + cutText + `}`
	n, notes := textNodes(t, fmt.Sprintf(js, 25400), unitAt)
	g, ok := n[0].(*scene.Group)
	if !ok || len(g.Children) != 2 || !strings.Contains(notes, "split into two texts") {
		t.Fatalf("%T, notes %q", n[0], notes)
	}
	low, top := g.Children[0].(*scene.Text).Paras[0].Spans[0], g.Children[1].(*scene.Text).Paras[0].Spans[0]
	if low.Fill != nil || low.Stroke == nil || low.Stroke.Color.SpotName != "CutContour" || top.Fill == nil || top.Stroke != nil {
		t.Errorf("below %+v, above %+v", low, top)
	}
	// a thin line stays whole, in front
	n, notes = textNodes(t, fmt.Sprintf(js, 882), unitAt)
	if s := textStroke(t, n); s == nil || math.Abs(s.Width-.25) > .001 || notes != "" {
		t.Errorf("thin: %+v, notes %q", s, notes)
	}
}

// The outline record of the text object counts when the letters do not mention an outline.
func TestTextObjectLine(t *testing.T) {
	line := styleArg(`{"outline":{"width":"2540",` + cutText + `}}`)
	id := arg{0x0a, put(9)} // not in the file: the style JSON of the object is used
	n, _ := textNodes(t, `"x":{}`, unitAt, id, line)
	if s := textStroke(t, n); s == nil || s.Color.SpotName != "CutContour" || !close2(s.Width, .72) {
		t.Errorf("outline %+v", s)
	}
	n, notes := textNodes(t, `"outline":{"width":"0"}`, unitAt, id, line)
	if textStroke(t, n) != nil || !strings.Contains(notes, "its letters have none") {
		t.Errorf("notes %q", notes)
	}
}
