package shell

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"cdr2affinity/scene"
)

// fileReport is what the user hears about one file. Report is nil when the file failed.
type fileReport struct {
	Name   string
	Report *scene.Report
	Failed string // the reason, in the language of the user
	Detail string // technical text about the failure
}

// problem tells whether the user has to look at something before printing or cutting.
func (f fileReport) problem() bool {
	return f.Report == nil || len(cutWarnings(&english, f.Report))+len(missingFonts(f.Report))+len(reportNotes(&english, f.Report)) > 0
}

// plural gives the number and the right form of "one|many".
func plural(t *Text, n int, forms string) string {
	one, many, _ := strings.Cut(forms, "|")
	if n == 1 {
		many = one
	}
	return number(t, n) + " " + many
}

// number groups the digits by three, as in 1,456 or 1.456.
func number(t *Text, n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + t.Thousands + s[i:]
	}
	return s
}

// length writes a length in points as millimetres or metres.
func length(t *Text, pt float64) string {
	mm := pt * 25.4 / 72
	switch {
	case !(mm > 0) || math.IsInf(mm, 0) || mm > 1e12:
		return ""
	case mm < 1:
		return "< 1 mm"
	case mm < 1000:
		return fmt.Sprintf("%.0f mm", mm)
	case mm < 100e3:
		return strings.Replace(fmt.Sprintf("%.1f m", mm/1000), ".", t.Decimal, 1)
	}
	return number(t, int(math.Round(mm/1000))) + " m"
}

// oneLine keeps names from a drawing from breaking the layout of a report.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r), unicode.IsControl(r), r == 0x2028, r == 0x2029:
			return ' '
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func cutNames(t *Text, r *scene.Report) string {
	var out []string
	for _, s := range r.Spots {
		if s.Cut && s.Outlines > 0 {
			out = append(out, clip(oneLine(s.Name), 60)+" "+number(t, s.Outlines))
		}
	}
	return clip(strings.Join(out, ", "), 300)
}

// cutWarnings finds cut colours that are never an outline, so that there is nothing to follow with a
// knife, names that a cutter may not know, and cut objects on layers that an export may leave out.
func cutWarnings(t *Text, r *scene.Report) (out []string) {
	for _, s := range r.Spots {
		name := clip(oneLine(s.Name), 60)
		if s.Cut && s.Outlines == 0 && s.Fills > 0 {
			out = append(out, fmt.Sprintf(t.CutFill, name))
		}
		if s.Outlines > 0 && scene.OddCutContour(s.Name) {
			if strings.HasSuffix(s.Name, " ") {
				name += " " // the only difference may be a space at the end
			}
			out = append(out, fmt.Sprintf(t.CutSpelling, name))
		}
		if s.Cut && s.Hidden > 0 {
			out = append(out, fmt.Sprintf(t.HiddenCut, name, plural(t, s.Hidden, t.Objects)))
		}
	}
	return out
}

func missingFonts(r *scene.Report) (out []scene.FontUse) {
	for _, f := range r.Fonts {
		if f.Missing {
			out = append(out, f)
		}
	}
	return out
}

func reportNotes(t *Text, r *scene.Report) (out []string) {
	for _, n := range uniq(r.Notes) {
		out = append(out, noteIn(t, oneLine(n)))
	}
	return out
}

// reportText is the part to read first: cut lines, missing fonts, what did not convert. Lists are
// cut off after max lines; 0 = all.
func reportText(t *Text, r *scene.Report, max int) string {
	text := t.NoCutLines
	if s := cutNames(t, r); s != "" {
		text = t.CutLines + " " + s
	}
	for _, s := range cutWarnings(t, r) {
		text += "\n" + s
	}
	var fonts []string
	for _, f := range missingFonts(r) {
		s := oneLine(f.Name)
		if f.Used == "" {
			s += ": " + t.NoFont
		} else {
			s += " > " + oneLine(f.Used)
		}
		fonts = append(fonts, s)
	}
	return text + section(t, t.MissingFonts, fonts, max) + section(t, t.NotExact, reportNotes(t, r), max)
}

func section(t *Text, head string, items []string, max int) string {
	if len(items) == 0 {
		return ""
	}
	if max > 0 {
		return "\n\n" + head + "\n" + bullets(t, items, max)
	}
	return "\n\n" + head + "\n• " + strings.Join(items, "\n• ")
}

// reportDetails is the rest: all spot colours, fonts that became curves, pages and version.
func reportDetails(t *Text, r *scene.Report) string {
	var spots, curves []string
	for _, s := range r.Spots {
		var use []string
		if s.Outlines > 0 {
			o := plural(t, s.Outlines, t.Outlines)
			if l := length(t, s.Length); l != "" {
				o += " (" + l + ")"
			}
			use = append(use, o)
		}
		if s.Fills > 0 {
			use = append(use, plural(t, s.Fills, t.Fills))
		}
		if s.Hidden > 0 {
			use = append(use, t.Hidden+" "+number(t, s.Hidden))
		}
		spots = append(spots, strings.TrimSuffix(oneLine(s.Name)+": "+strings.Join(use, ", "), ": "))
	}
	for _, f := range r.Fonts {
		if f.Outlined {
			curves = append(curves, oneLine(f.Name))
		}
	}
	text := section(t, t.SpotColours, spots, 0) + section(t, t.FontCurves, curves, 0) + "\n"
	if r.Pages > 0 {
		text += "\n" + t.Pages + " " + number(t, r.Pages)
	}
	if r.SavedBy != "" {
		text += "\n" + t.SavedBy + " " + oneLine(r.SavedBy)
	}
	return strings.TrimSpace(text)
}

// fullReport is everything about one file, without its name.
func fullReport(t *Text, f fileReport) string {
	if f.Report == nil {
		return strings.TrimSpace(f.Failed + "\n\n" + f.Detail)
	}
	return strings.TrimSpace(reportText(t, f.Report, 0) + "\n\n" + reportDetails(t, f.Report))
}

// reportLine is one line about one file, for a list of files.
func reportLine(t *Text, f fileReport) string {
	r := f.Report
	if r == nil {
		return oneLine(f.Name + ": " + f.Failed)
	}
	cut := cutNames(t, r)
	if cut == "" {
		cut = t.NoCutLines
	}
	parts := append([]string{cut}, cutWarnings(t, r)...)
	if n := len(missingFonts(r)); n > 0 {
		parts = append(parts, plural(t, n, t.FontsMissing))
	}
	if n := len(reportNotes(t, r)); n > 0 {
		parts = append(parts, plural(t, n, t.Notes))
	}
	return oneLine(f.Name) + ": " + strings.Join(parts, " · ") // ";" is a question mark in Greek
}

// reportOfBatch lists the files that were converted now or failed, each on one line, and then
// everything about each of them.
func reportOfBatch(t *Text, items []BatchItem) string {
	var files []fileReport
	for _, it := range items {
		f := fileReport{Name: it.Rel, Report: it.Report}
		if it.Err != nil {
			f.Report, f.Failed, f.Detail = nil, plainError(t, it.Err), it.Err.Error()
		} else if it.Report == nil {
			continue
		}
		files = append(files, f)
	}
	return strings.Join(reportLines(t, files), "\n") + "\n" + joinReports(t, files)
}

func joinReports(t *Text, files []fileReport) string {
	var b strings.Builder
	for _, f := range files {
		b.WriteString("\n---- " + oneLine(f.Name) + " ----\n" + fullReport(t, f) + "\n")
	}
	return b.String()
}

type viewKind int

const (
	viewNone   viewKind = iota
	viewNotice          // nothing wrong: a small window that goes away by itself
	viewCheck           // something to check
	viewWarn            // Affinity was not found
	viewError           // a file failed
)

type view struct {
	Kind                viewKind
	Head, Text, Details string
}

// chooseView puts everything about the opened files in one window. hide is the setting "Don't show
// this again": then only failures and a missing Affinity are shown. noAffinity is the text about
// the latter, or "".
func chooseView(t *Text, files []fileReport, noAffinity string, hide bool) view {
	var bad, good []fileReport
	problems := 0
	for _, f := range files {
		if f.Report == nil {
			bad = append(bad, f)
		} else if !hide {
			good = append(good, f)
			if f.problem() {
				problems++
			}
		}
	}
	// What needs a look comes first, so that it is never in the part that is cut off.
	sort.SliceStable(good, func(i, j int) bool { return good[i].problem() && !good[j].problem() })

	var parts []string
	add := func(s string) {
		if s != "" {
			parts = append(parts, s)
		}
	}
	v := view{}
	switch {
	case len(bad) > 0:
		v.Kind, v.Head = viewError, t.ErrorHead
		if len(bad) > 1 {
			v.Head = fmt.Sprintf(t.ErrorsHead, len(bad))
			add(bullets(t, reportLines(t, bad), 6))
		} else {
			add(reportLine(t, bad[0]))
		}
	case noAffinity != "":
		v.Kind, v.Head = viewWarn, t.NoAffinityHead
	case problems > 0:
		v.Kind, v.Head = viewCheck, t.CheckHead
	case len(good) == 1:
		return view{Kind: viewNotice, Head: oneLine(good[0].Name), Text: reportText(t, good[0].Report, 0)}
	case len(good) > 1:
		return view{Kind: viewNotice, Head: fmt.Sprintf(t.OpenedN, len(good)), Text: bullets(t, reportLines(t, good), 6)}
	default:
		return v
	}
	add(noAffinity)

	switch {
	case len(files) == 1 && len(good) == 1:
		f := good[0]
		text := reportText(t, f.Report, 6)
		add(oneLine(f.Name) + "\n" + text)
		v.Details = reportDetails(t, f.Report)
		if text != reportText(t, f.Report, 0) {
			v.Details = fullReport(t, f)
		}
	case len(good) > 0:
		s := bullets(t, reportLines(t, good), 8)
		if len(bad) > 0 {
			s = t.OpenedToo + "\n" + s
		}
		add(s)
		fallthrough
	default:
		v.Details = strings.TrimSpace(joinReports(t, append(bad, good...)))
	}
	v.Text = strings.Join(parts, "\n\n")
	v.Details = clipLines(t, v.Details, 32, 3000)
	return v
}

func reportLines(t *Text, files []fileReport) (out []string) {
	for _, f := range files {
		out = append(out, reportLine(t, f))
	}
	return out
}

// clipLines keeps a window from growing taller than the screen.
func clipLines(t *Text, s string, lines, chars int) string {
	if l := strings.Split(s, "\n"); len(l) > lines {
		s = strings.Join(l[:lines], "\n") + "\n" + fmt.Sprintf(t.More, len(l)-lines)
	}
	return clip(s, chars)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}
