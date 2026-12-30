package shell

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"cdr2affinity/scene"
)

var (
	anyVerb  = regexp.MustCompile(`%[#+0-9.]*[a-zA-Z]`)
	sentence = regexp.MustCompile(`^[A-Z][^\n]* [^\n]*\.$`)
)

// sourceNotes collects the texts for users from the source of a package: what goes into note,
// warn, joinNotes and errors, and every other string that is a whole sentence. Verbs and parts that
// are not constant become %s. words are the texts that newer.go puts into a list.
func sourceNotes(t *testing.T, dir string) (notes, words map[string]token.Position) {
	notes, words = map[string]token.Position{}, map[string]token.Position{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	fset := token.NewFileSet()
	var parsed []*ast.File
	consts := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		a, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, a)
		for _, d := range a.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, s := range g.Specs {
					v := s.(*ast.ValueSpec)
					for i, x := range v.Values {
						if l, ok := x.(*ast.BasicLit); ok && l.Kind == token.STRING {
							consts[v.Names[i].Name], _ = strconv.Unquote(l.Value)
						}
					}
				}
			}
		}
	}
	if len(parsed) == 0 {
		t.Fatal("no source in " + dir)
	}
	// text gives a string with %s for its variable parts; ok = there is a literal in it.
	var text func(e ast.Expr) (s string, ok bool)
	text = func(e ast.Expr) (string, bool) {
		switch e := e.(type) {
		case *ast.BasicLit:
			if e.Kind == token.STRING {
				s, _ := strconv.Unquote(e.Value)
				return anyVerb.ReplaceAllString(s, "%s"), true
			}
		case *ast.Ident:
			if s, ok := consts[e.Name]; ok {
				return s, true
			}
		case *ast.ParenExpr:
			return text(e.X)
		case *ast.BinaryExpr:
			if e.Op == token.ADD {
				a, ok1 := text(e.X)
				b, ok2 := text(e.Y)
				return a + b, ok1 || ok2
			}
		case *ast.CallExpr:
			switch name := callName(e); {
			case name == "Sprintf":
				return text(e.Args[0])
			case name == "tagName":
				s, _ := text(e.Args[0])
				return s + " %s", s != "%s"
			}
		}
		return "%s", false
	}
	for _, a := range parsed {
		ast.Inspect(a, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			if c, ok := e.(*ast.CallExpr); ok {
				to, args := notes, c.Args
				switch callName(c) {
				case "note", "joinNotes":
				case "warn", "New", "Errorf":
					args = args[:min(1, len(args))]
				case "add", "differs":
					to = words
				default:
					return true
				}
				for _, x := range args {
					if s, ok := text(x); ok && strings.ContainsFunc(strings.ReplaceAll(s, "%s", ""), unicode.IsLetter) {
						to[s] = fset.Position(x.Pos())
					}
				}
				return true
			}
			if s, ok := text(e); ok && sentence.MatchString(s) {
				notes[s] = fset.Position(e.Pos())
			}
			_, sum := e.(*ast.BinaryExpr)
			return !sum // its parts are not whole notes
		})
	}
	return notes, words
}

func callName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func TestNotes(t *testing.T) {
	for lang, table := range noteTables {
		p := patternsOf(lang)
		used := map[string]bool{}
		check := func(dir string, found map[string]token.Position, table []noteText, patterns []notePattern) {
			byText := map[string]string{}
			for _, n := range table {
				byText[n.en] = n.tr
			}
			for s, pos := range found {
				tr, ok := byText[s]
				if !ok {
					t.Errorf("%s: no translation in shell/notes.go for\n\t%q", pos, s)
					continue
				}
				used[s] = true
				got, _ := p.fit(patterns, strings.ReplaceAll(s, "%s", `"7"`))
				if want := strings.ReplaceAll(tr, "%s", `"7"`); got != want {
					t.Errorf("%q: another line of the table fits first: %q", s, got)
				}
			}
			t.Logf("%s: %d texts", dir, len(found))
		}
		for dir, least := range map[string]int{"../cdr": 80, "../pdf": 8, ".": 15} {
			notes, words := sourceNotes(t, dir)
			if len(notes) < least {
				t.Errorf("%s: only %d texts were found in the source", dir, len(notes))
			}
			if dir == "." { // the English sentences of text.go have their own translation
				for s, pos := range notes {
					if filepath.Base(pos.Filename) == "text.go" || filepath.Base(pos.Filename) == "notes.go" {
						delete(notes, s)
					}
				}
			}
			check(dir, notes, table, p.notes)
			if dir == "../cdr" {
				check(dir+" (words)", words, wordTables[lang], p.words)
			}
		}
		for _, n := range append(append([]noteText{}, table...), wordTables[lang]...) {
			if strings.Count(n.en, "%s") != strings.Count(n.tr, "%s") || anyVerb.MatchString(strings.ReplaceAll(n.en+n.tr, "%s", "")) {
				t.Errorf("%q: the %%s do not match", n.en)
			}
			if n.tr != strings.TrimSpace(n.tr) || strings.HasSuffix(n.en, ".") != strings.HasSuffix(n.tr, ".") || strings.Contains(n.tr, ";") {
				t.Errorf("%q: check the spaces, the full stop and the semicolon", n.tr)
			}
			if len([]rune(n.tr)) > 210 {
				t.Errorf("%q: too long for a window", n.tr)
			}
			if !used[n.en] {
				t.Logf("not found in the source: %q", n.en)
			}
		}
	}
}

func TestNoteIn(t *testing.T) {
	for in, want := range map[string]string{
		"An arrow head could not be read.":                                                                  "Δεν διαβάστηκε η αιχμή ενός βέλους.",
		"An arrow head could not be read. (3 times)":                                                        "Δεν διαβάστηκε η αιχμή ενός βέλους. (3 φορές)",
		"A mesh fill is not converted. Text does not wrap around an object any more. (2 times)":             "Ένα γέμισμα πλέγματος (Mesh Fill) δεν μετατρέπεται. Το κείμενο δεν αναδιπλώνεται πια γύρω από ένα αντικείμενο. (2 φορές)",
		`The font "A. B" does not have the character "ω". It was taken from "fills".`:                       `Η γραμματοσειρά "A. B" δεν έχει τον χαρακτήρα "ω". Χρησιμοποιήθηκε από τη γραμματοσειρά "fills".`,
		"A picture could not be read and is missing: the picture is cut off.":                               "Μια εικόνα δεν διαβάστηκε και λείπει: η εικόνα είναι κομμένη.",
		"Please check these with care, they may be wrong: fills, texts, 5 more.":                            "Ελέγξτε προσεκτικά τα εξής, γιατί μπορεί να είναι λάθος: γεμίσματα, κείμενα, 5 ακόμη.",
		"this file was saved by CorelDRAW X4 or X5; open it in CorelDRAW and save it as version 2024 first": "το αρχείο αποθηκεύτηκε από το CorelDRAW X4 ή X5. Ανοίξτε το πρώτα στο CorelDRAW και αποθηκεύστε το ως έκδοση 2024",
		"Something new. (2 times)":                                                                          "Something new. (2 times)",
		"An arrow head could not be read. And something new.":                                               "An arrow head could not be read. And something new.",
		"": "",
	} {
		if got := noteIn(&greek, in); got != want {
			t.Errorf("%q:\n got %q\nwant %q", in, got, want)
		}
		if got := noteIn(&english, in); got != in {
			t.Errorf("English changed: %q", got)
		}
	}
	r := &scene.Report{Notes: []string{"An arrow head could not be read. (3 times)"}}
	if s := fullReport(&greek, fileReport{Report: r}); !strings.Contains(s, "βέλους. (3 φορές)") || strings.Contains(s, "arrow") {
		t.Error(s)
	}
	if s := plainError(&greek, &DetailError{errors.New("the file has no pages that can be read"), "x"}); s != "το αρχείο δεν έχει σελίδες που να διαβάζονται" {
		t.Error(s)
	}
}
