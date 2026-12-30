package shell

import (
	"fmt"
	"strings"
)

type Command int

const (
	CmdWindow    Command = iota // no arguments
	CmdOpen                     // convert and open in Affinity
	CmdConvert                  // --convert in out
	CmdInstall                  // --install
	CmdUninstall                // --uninstall
	CmdVersion                  // --version
	CmdBatch                    // --batch folder [output folder]
	CmdWorker                   // --batch-worker, only for the program itself
)

type Args struct {
	Cmd   Command
	Files []string
	Quiet bool
	Lang  string // "" = Windows display language

	Subfolders bool // with --batch
}

const Usage = `CDR to Affinity ` + AppVersion + `
  "CDR to Affinity.exe" file.cdr [more.cdr ...]        convert and open in Affinity
  "CDR to Affinity.exe" --convert in.cdr out.pdf       convert only, no window
  "CDR to Affinity.exe" --batch folder [output folder] [--subfolders]
                                                       convert all drawings in a folder
  "CDR to Affinity.exe" --install | --uninstall        for the current user
  Options: --quiet  --lang en|el  --version`

// ParseArgs reads the arguments after the program name.
func ParseArgs(argv []string) (Args, error) {
	var a Args
	set := func(c Command) error {
		if a.Cmd != CmdWindow {
			return fmt.Errorf("use only one command at a time")
		}
		a.Cmd = c
		return nil
	}
	onlyFiles := false
	for i := 0; i < len(argv); i++ {
		s := argv[i]
		if onlyFiles || !strings.HasPrefix(s, "--") {
			if s != "" {
				a.Files = append(a.Files, s)
			}
			continue
		}
		var err error
		switch s {
		case "--":
			onlyFiles = true
		case "--convert":
			err = set(CmdConvert)
		case "--install":
			err = set(CmdInstall)
		case "--uninstall":
			err = set(CmdUninstall)
		case "--version":
			err = set(CmdVersion)
		case "--batch":
			err = set(CmdBatch)
		case "--batch-worker":
			err = set(CmdWorker)
		case "--subfolders":
			a.Subfolders = true
		case "--quiet":
			a.Quiet = true
		case "--lang":
			if i+1 == len(argv) {
				return a, fmt.Errorf("--lang needs en or el")
			}
			i++
			a.Lang = argv[i]
		default:
			err = fmt.Errorf("unknown option %s", s)
		}
		if err != nil {
			return a, err
		}
	}
	switch {
	case a.Subfolders && a.Cmd != CmdBatch:
		return a, fmt.Errorf("--subfolders works only with --batch")
	case a.Cmd == CmdBatch && len(a.Files) != 1 && len(a.Files) != 2:
		return a, fmt.Errorf("--batch needs a folder and, if you like, an output folder")
	case a.Cmd == CmdConvert && len(a.Files) != 2:
		return a, fmt.Errorf("--convert needs an input file and an output file")
	case a.Cmd == CmdWindow && len(a.Files) > 0:
		a.Cmd = CmdOpen
	case a.Cmd != CmdConvert && a.Cmd != CmdOpen && a.Cmd != CmdBatch && len(a.Files) > 0:
		return a, fmt.Errorf("unexpected file name %s", a.Files[0])
	}
	return a, nil
}
