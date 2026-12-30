package scene

import "testing"

func box(x, y float64) Node {
	return &Path{Fill: &Fill{}, Data: PathData{Segs: []Seg{{Kind: MoveTo, P: [3]Point{{x, y}}}, {Kind: LineTo, P: [3]Point{{x + 10, y + 10}}}, {Kind: Close}}}}
}

func TestShowAll(t *testing.T) {
	in := &Page{Width: 100, Height: 100, Layers: []*Layer{{Children: []Node{box(5, 5)}}}}
	out := &Page{Width: 100, Height: 100, Layers: []*Layer{{Children: []Node{&Group{Children: []Node{box(-500, 20)}}}}}}
	hid := &Page{Width: 100, Height: 100, Layers: []*Layer{{Hidden: true, Children: []Node{box(-500, 20)}}}}
	ShowAll(&Document{Pages: []*Page{in, out, hid}})
	if in.View != nil || hid.View != nil || len(in.Layers) != 1 {
		t.Fatal("page without outside artwork was changed")
	}
	if v := out.View; v == nil || v.X0 > -500 || v.X1 != 100 || v.Y0 != 0 || v.Y1 != 100 || len(out.Layers) != 2 {
		t.Fatalf("view %+v", v)
	}
}
