package shell

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Main runs the program and gives the exit code: 0 good, 1 failed, 2 wrong command, 3 cancelled.
func Main(conv Converter, argv []string) int {
	runtime.LockOSThread() // windows belong to one thread
	safeDLLs()
	a, err := ParseArgs(argv)
	t := language(a.Lang, uiLanguage())
	if err != nil {
		attachConsole()
		fmt.Fprintf(os.Stderr, "error: %v\n%s\n", err, Usage)
		if !a.Quiet && a.Cmd != CmdConvert {
			dialog{Icon: iconError, Head: t.BadArgs, Text: err.Error() + "\n\n" + Usage}.show(t)
		}
		return 2
	}
	switch a.Cmd {
	case CmdVersion:
		attachConsole()
		fmt.Println(AppName, AppVersion)
	case CmdConvert:
		attachConsole()
		return cmdConvert(conv, a, os.Stderr)
	case CmdInstall:
		return doInstall(t, a.Quiet)
	case CmdUninstall:
		return doUninstall(t, a.Quiet)
	case CmdOpen:
		repair(t, a.Quiet)
		return openFiles(conv, t, a.Files, a.Quiet)
	default:
		repair(t, a.Quiet)
		return mainWindow(conv, t)
	}
	return 0
}

func fail(t *Text, head string, err error, quiet bool) int {
	attachConsole()
	fmt.Fprintln(os.Stderr, "error:", err)
	if !quiet {
		dialog{Icon: iconError, Head: head, Text: fileError(t, err)}.show(t)
	}
	return 1
}

func doInstall(t *Text, quiet bool) int {
	if err := install(t); err != nil {
		return fail(t, t.InstallFailed, err, quiet)
	}
	if !quiet && !isDefault() {
		text := t.Installed10
		if isWindows11() {
			text = t.Installed11
		}
		b, _ := dialog{Icon: iconInfo, Head: t.InstalledHead, Text: text, Buttons: []string{t.OpenSettings}, CloseBtn: t.Close}.show(t)
		if b == idFirst {
			openDefaultSettings()
		}
	}
	return 0
}

func doUninstall(t *Text, quiet bool) int {
	if !quiet {
		b, _ := dialog{Icon: iconWarning, Head: t.RemoveHead, Text: t.RemoveText, Buttons: []string{t.BtnRemoveYes}, CloseBtn: t.Cancel}.show(t)
		if b != idFirst {
			return 3
		}
	}
	self, _ := os.Executable()
	installed, _ := installedExe()
	fromInstalled := sameFile(self, installed)
	if err := uninstall(); err != nil {
		return fail(t, t.RemoveFailed, err, quiet)
	}
	if !quiet {
		text := ""
		if !fromInstalled {
			text = fmt.Sprintf(t.RemovedText, self)
		}
		dialog{Icon: iconInfo, Head: t.RemovedHead, Text: text}.show(t)
	}
	return 0
}

// repair puts an installation in order when its program file or its registry values are gone.
func repair(t *Text, quiet bool) {
	if checkInstall(t) != installedBroken {
		return
	}
	if err := install(t); err != nil {
		fail(t, t.InstallFailed, err, quiet)
	} else if !quiet {
		dialog{Icon: iconInfo, Head: t.RepairedHead, Text: t.RepairedText}.show(t)
	}
}

func mainWindow(conv Converter, t *Text) int {
	for {
		d := dialog{Icon: iconApp, Head: t.WindowHead, Text: t.WindowNotInstalled, Check: t.ShowNotes, Checked: !hideNotes()}
		type action int
		const (
			aConvert action = iota
			aInstall
			aDefault
			aRemove
			aPage
		)
		acts := []action{aConvert}
		d.Buttons = []string{t.BtnConvert}
		add := func(a action, s string) { acts = append(acts, a); d.Buttons = append(d.Buttons, s) }
		if checkInstall(t) == notInstalled {
			add(aInstall, t.BtnInstall)
		} else {
			d.Text = t.WindowDefault
			if !isDefault() {
				d.Text = t.WindowInstalled
				add(aDefault, t.BtnDefault)
			}
			add(aInstall, t.BtnRepair)
			add(aRemove, t.BtnRemove)
		}
		if KeepPage() {
			add(aPage, t.BtnShowAll)
		} else {
			add(aPage, t.BtnKeepPage)
		}
		b, notes := d.show(t)
		if b < idFirst || b-idFirst >= len(acts) {
			if b == idCancel {
				setHideNotes(!notes)
			}
			return 0
		}
		setHideNotes(!notes)
		switch acts[b-idFirst] {
		case aConvert:
			if files := chooseFiles(t); len(files) > 0 {
				return openFiles(conv, t, files, false)
			}
		case aInstall:
			doInstall(t, false)
		case aPage:
			setKeepPage(!KeepPage())
		case aDefault:
			doInstall(t, false) // also makes sure the page in Settings exists; then explains the step
		case aRemove:
			if doUninstall(t, false) != 3 {
				return 0
			}
		}
	}
}

type result struct {
	name string
	pdf  string
	how  opened
	warn []string
	err  error
}

func openFiles(conv Converter, t *Text, files []string, quiet bool) int {
	store, err := outputStore()
	if err != nil {
		return fail(t, t.ErrorHead, err, quiet)
	}
	var results []result
	done := runWithProgress(t, func(status func(string), stopped func() bool) {
		var list []result
		for i, f := range files {
			if stopped() {
				return
			}
			name := filepath.Base(f)
			if len(files) == 1 {
				status(fmt.Sprintf(t.Converting, name))
			} else {
				status(fmt.Sprintf(t.ConvertingN, i+1, len(files), name))
			}
			r := result{name: name}
			r.pdf, r.warn, r.err = store.Convert(conv, f)
			if stopped() {
				return
			}
			if r.err == nil {
				status(fmt.Sprintf(t.Opening, name))
				r.how, r.err = openPDF(r.pdf)
			}
			list = append(list, r)
		}
		results = list
	})
	if !done {
		return 3
	}
	_ = store.Clean(false, time.Now())
	return report(t, results, quiet)
}

// report shows at most one window for errors and notes together.
func report(t *Text, results []result, quiet bool) int {
	var bad, notes, details []string
	var noAffinity *result
	for i := range results {
		r := &results[i]
		prefix := ""
		if len(results) > 1 {
			prefix = r.name + ": "
		}
		if r.err != nil {
			bad = append(bad, r.name+": "+fileError(t, r.err))
			details = append(details, r.name+": "+r.err.Error())
			var d *DetailError
			if errors.As(r.err, &d) {
				details = append(details, d.Detail)
			}
			continue
		}
		if r.how != openedAffinity && noAffinity == nil {
			noAffinity = r
		}
		for _, w := range uniq(r.warn) {
			notes = append(notes, prefix+w)
		}
	}
	code := 0
	if len(bad) > 0 {
		code = 1
	}
	if quiet {
		if code != 0 {
			attachConsole()
			fmt.Fprintln(os.Stderr, "error:", strings.Join(details, "\n"))
		}
		return code
	}
	if hideNotes() {
		notes = nil
	}
	if noAffinity != nil {
		text := t.NoAffinityViewer
		if noAffinity.how == openedFolder {
			text = t.NoAffinityFolder
		}
		dialog{Top: true, Icon: iconWarning, Head: t.NoAffinityHead, Text: fmt.Sprintf(text, noAffinity.pdf)}.show(t)
	}
	if len(bad) > 0 {
		head := t.ErrorHead
		if len(bad) > 1 {
			head = fmt.Sprintf(t.ErrorsHead, len(bad))
		}
		text := bullets(t, bad, 6)
		if len(bad) == 1 {
			text = bad[0]
		}
		if len(notes) > 0 {
			text += "\n\n" + t.NotesAlso + "\n" + bullets(t, notes, 4)
		}
		dialog{Top: true, Icon: iconError, Head: head, Text: text, Details: clip(strings.Join(details, "\n"), 3000)}.show(t)
	} else if len(notes) > 0 {
		d := dialog{Top: true, Icon: iconInfo, Head: t.NotesHead, Text: bullets(t, notes, 6), Check: t.DontShow}
		if len(notes) > 6 {
			d.Details = clip(strings.Join(notes, "\n"), 3000)
		}
		if _, hide := d.show(t); hide {
			setHideNotes(true)
		}
	}
	return code
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}
