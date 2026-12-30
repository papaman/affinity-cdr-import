package shell

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"cdr2affinity/scene"
)

func cleanReport() *scene.Report {
	return &scene.Report{SavedBy: "CorelDRAW 2025", Pages: 1, Spots: []scene.SpotUse{
		{Name: "CutContour", Outlines: 1456, Length: 72 / 25.4 * 12340, Cut: true},
		{Name: "CutContour2", Outlines: 37, Fills: 1, Cut: true},
		{Name: "Gold", Outlines: 1, Fills: 2}}}
}

func badReport() *scene.Report {
	return &scene.Report{
		Spots: []scene.SpotUse{{Name: "Kiss\nCut", Fills: 3, Cut: true}},
		Fonts: []scene.FontUse{{Name: "Arial"}, {Name: "Futura Bold", Missing: true, Used: "Arial Bold"}, {Name: "Gone", Missing: true}, {Name: "Old", Outlined: true}},
		Notes: []string{"A lens is missing.", "A lens is missing.", "A tab is gone."}}
}

func TestReportText(t *testing.T) {
	for _, c := range []struct {
		t    *Text
		r    *scene.Report
		want string
	}{
		{&english, cleanReport(), `Cut lines: CutContour 1,456, CutContour2 37

Spot colours:
• CutContour: 1,456 outlines (12.3 m)
• CutContour2: 37 outlines, 1 fill
• Gold: 1 outline, 2 fills

Pages: 1
Saved by: CorelDRAW 2025`},
		{&greek, cleanReport(), `Γραμμές κοπής: CutContour 1.456, CutContour2 37

Χρώματα spot:
• CutContour: 1.456 περιγράμματα (12,3 m)
• CutContour2: 37 περιγράμματα, 1 γέμισμα
• Gold: 1 περίγραμμα, 2 γεμίσματα

Σελίδες: 1
Αποθηκεύτηκε από: CorelDRAW 2025`},
		{&english, badReport(), `No cut lines found
Kiss Cut is only used as a fill, not as a line

Missing fonts, and what replaced them:
• Futura Bold > Arial Bold
• Gone: no other font found, the text is missing

Not converted exactly:
• A lens is missing.
• A tab is gone.

Spot colours:
• Kiss Cut: 3 fills

Text turned into curves, in these fonts:
• Old`},
		{&greek, &scene.Report{}, "Δεν βρέθηκαν γραμμές κοπής"},
	} {
		if got := fullReport(c.t, fileReport{Name: "a", Report: c.r}); got != c.want {
			t.Errorf("got\n%s\nwant\n%s", got, c.want)
		}
	}
}

func TestReportLine(t *testing.T) {
	one := &scene.Report{Fonts: []scene.FontUse{{Name: "A", Missing: true, Used: "B"}}, Notes: []string{"x"}}
	for _, c := range []struct {
		t    *Text
		f    fileReport
		want string
	}{
		{&english, fileReport{Name: "a.cdr", Report: cleanReport()}, "a.cdr: CutContour 1,456, CutContour2 37"},
		{&english, fileReport{Name: "a.cdr", Report: one}, "a.cdr: No cut lines found · 1 missing font · 1 note"},
		{&greek, fileReport{Name: "α.cdr", Report: one}, "α.cdr: Δεν βρέθηκαν γραμμές κοπής · 1 γραμματοσειρά λείπει · 1 σημείωση"},
		{&english, fileReport{Name: "b.cdr", Report: badReport()}, "b.cdr: No cut lines found · Kiss Cut is only used as a fill, not as a line · 2 missing fonts · 2 notes"},
		{&greek, fileReport{Name: "c.cdr", Failed: greek.NotCDR}, "c.cdr: Αυτό δεν είναι αρχείο CDR."},
	} {
		if got := reportLine(c.t, c.f); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
}

func TestReportForms(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1000: "-1,000", -100: "-100"} {
		if got := number(&english, n); got != want {
			t.Errorf("%d: %s", n, got)
		}
	}
	for _, forms := range []func(*Text) string{
		func(t *Text) string { return t.Outlines }, func(t *Text) string { return t.Fills },
		func(t *Text) string { return t.FontsMissing }, func(t *Text) string { return t.Notes }, func(t *Text) string { return t.Objects },
	} {
		for code, x := range texts {
			one, many, _ := strings.Cut(forms(x), "|")
			if one == "" || many == "" || one == many || plural(x, 1, forms(x)) != "1 "+one || plural(x, 0, forms(x)) != "0 "+many {
				t.Errorf("%s: %q", code, forms(x))
			}
		}
	}
}

func TestReportHidden(t *testing.T) {
	r := &scene.Report{Spots: []scene.SpotUse{{Name: "CutContour", Outlines: 5, Hidden: 1, Cut: true}, {Name: "Gold", Fills: 2, Hidden: 2}}}
	if got, want := fullReport(&greek, fileReport{Report: r}), `Γραμμές κοπής: CutContour 5
Το CutContour υπάρχει σε επίπεδο που είναι κρυφό ή δεν τυπώνεται: 1 αντικείμενο

Χρώματα spot:
• CutContour: 5 περιγράμματα, σε κρυφά ή μη εκτυπώσιμα επίπεδα: 1
• Gold: 2 γεμίσματα, σε κρυφά ή μη εκτυπώσιμα επίπεδα: 2`; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !(fileReport{Report: r}).problem() {
		t.Error("a hidden cut line is worth a look")
	}
}

func TestReportSpelling(t *testing.T) {
	r := &scene.Report{Spots: []scene.SpotUse{{Name: "Cut Contour", Outlines: 2, Cut: true}, {Name: "CutContour ", Outlines: 1, Cut: true},
		{Name: "CutContour", Outlines: 1, Cut: true}, {Name: "CutContour2", Outlines: 1, Cut: true}, {Name: "cutcontour", Fills: 1, Cut: true}}}
	if got, want := reportText(&english, r, 0), `Cut lines: Cut Contour 2, CutContour 1, CutContour 1, CutContour2 1
Check the spelling of "Cut Contour": cutters usually expect "CutContour"
Check the spelling of "CutContour ": cutters usually expect "CutContour"
cutcontour is only used as a fill, not as a line`; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	r.Spots = r.Spots[:1]
	if got, want := reportLine(&greek, fileReport{Name: "α.cdr", Report: r}), "α.cdr: Cut Contour 2 · Ελέγξτε την ορθογραφία του «Cut Contour»: τα μηχανήματα κοπής συνήθως αναζητούν το «CutContour»"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if !(fileReport{Report: r}).problem() {
		t.Error("an odd name is worth a look")
	}
}

func TestReportOfBatch(t *testing.T) {
	res := &BatchResult{Out: t.TempDir(), Total: 4, Items: []BatchItem{
		{Rel: "ω/Λογότυπο.cdr", Report: cleanReport()}, {Rel: "b.cdr", Report: badReport()},
		{Rel: "c.cdr", Err: ErrNotCDR}, {Rel: "old.cdr", Skipped: true}}}
	p, err := writeReport(&greek, res)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s, bom := strings.CutPrefix(string(b), "\ufeff")
	if !bom || !utf8.Valid(b) || bytes.Contains(b, []byte("\r\r")) || strings.Count(s, "\n") != strings.Count(s, "\r\n") {
		t.Errorf("%q", s)
	}
	for _, want := range []string{"Δεν μετατράπηκαν: 1\r\n", "\r\nω/Λογότυπο.cdr: CutContour 1.456,", "\r\nc.cdr: Αυτό δεν είναι αρχείο CDR.\r\n",
		"---- ω/Λογότυπο.cdr ----\r\nΓραμμές κοπής:", "• Futura Bold > Arial Bold\r\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "old.cdr") {
		t.Error("a file without a report is listed")
	}
}

func TestChooseView(t *testing.T) {
	good, bad, fail := fileReport{Name: "good", Report: cleanReport()}, fileReport{Name: "bad", Report: badReport()}, fileReport{Name: "fail", Failed: "why", Detail: "tech"}
	many := make([]fileReport, 30, 31)
	for i := range many {
		many[i] = good
	}
	for _, c := range []struct {
		files []fileReport
		noAff string
		hide  bool
		kind  viewKind
		text  string // must be in the text
		not   string // must not
	}{
		{nil, "", false, viewNone, "", ""},
		{[]fileReport{good}, "", false, viewNotice, "Cut lines: CutContour 1,456", ""},
		{[]fileReport{good, good}, "", false, viewNotice, "• good: CutContour", ""},
		{[]fileReport{good}, "", true, viewNone, "", ""},
		{[]fileReport{bad}, "", false, viewCheck, "Futura Bold > Arial Bold", ""},
		{[]fileReport{bad}, "", true, viewNone, "", ""},
		{append(many, bad), "", false, viewCheck, "• bad: No cut lines", ""},
		{[]fileReport{good, fail}, "", false, viewError, "fail: why\n\nOpened:\n• good", "tech"},
		{[]fileReport{good, fail, fail}, "", true, viewError, "• fail: why", "good"},
		{[]fileReport{good}, "PDF here", false, viewWarn, "PDF here\n\ngood\nCut lines", ""},
		{[]fileReport{good}, "PDF here", true, viewWarn, "PDF here", "good"},
		{[]fileReport{fail, good}, "PDF here", false, viewError, "fail: why\n\nPDF here", ""},
	} {
		v := chooseView(&english, c.files, c.noAff, c.hide)
		if v.Kind != c.kind || !strings.Contains(v.Text, c.text) || c.not != "" && strings.Contains(v.Text, c.not) || (v.Kind == viewNone) != (v.Head == "") {
			t.Errorf("%d files, %q, %v: %+v", len(c.files), c.noAff, c.hide, v)
		}
		if n := strings.Count(v.Details, "\n"); n > 32 {
			t.Errorf("%d lines of details", n)
		}
		if len(c.files) > 1 && c.kind == viewCheck && !strings.HasPrefix(v.Details, "---- bad") {
			t.Errorf("details start with %.40q", v.Details)
		}
	}
	// Seven notes do not fit: the details then hold all of them.
	r := &scene.Report{Notes: strings.Split("n1 n2 n3 n4 n5 n6 n7", " ")}
	if v := chooseView(&english, []fileReport{{Name: "x", Report: r}}, "", false); strings.Contains(v.Text, "n7") || !strings.Contains(v.Details, "n7") {
		t.Errorf("%+v", v)
	}
}

func TestConvertPrintsReport(t *testing.T) {
	d := t.TempDir()
	conv := func(in string, w io.Writer) (*scene.Report, error) {
		io.WriteString(w, "%PDF")
		return badReport(), nil
	}
	a := Args{Files: []string{mk(t, d, "a.cdr"), filepath.Join(d, "a.pdf")}}
	var b bytes.Buffer
	if cmdConvert(conv, &english, a, &b) != 0 || !strings.HasPrefix(b.String(), "No cut lines found\nKiss Cut") {
		t.Error(b.String())
	}
	b.Reset()
	a.Quiet = true
	if cmdConvert(conv, &english, a, &b) != 0 || b.Len() != 0 {
		t.Error("not quiet:", b.String())
	}
}

func TestReportOddNames(t *testing.T) {
	if got := oneLine(" a\r\n\tb\u202ec\u2028d\x00 "); got != "a bc d" {
		t.Errorf("%q", got)
	}
	want := cleanReport()
	r := cleanReport()
	fullReport(&greek, fileReport{Report: r})
	if !reflect.DeepEqual(r, want) {
		t.Error("the report was changed")
	}
}
