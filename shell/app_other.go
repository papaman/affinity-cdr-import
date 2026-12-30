//go:build !windows

package shell

import (
	"fmt"
	"os"
)

// KeepPage is a setting that only exists on Windows.
func KeepPage() bool { return false }

// Main runs the program. Outside Windows only --convert and --batch work.
func Main(conv Converter, argv []string) int {
	a, err := ParseArgs(argv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n%s\n", noteIn(language(a.Lang, 0), err.Error()), Usage)
		return 2
	}
	switch a.Cmd {
	case CmdConvert:
		return cmdConvert(conv, language(a.Lang, 0), a, os.Stderr)
	case CmdBatch:
		return cmdBatch(conv, a, language(a.Lang, 0), os.Stdout, os.Stderr)
	case CmdWorker:
		return workerMain(conv, os.Stdin, os.Stdout)
	case CmdVersion:
		fmt.Println(AppName, AppVersion)
		return 0
	}
	fmt.Fprintf(os.Stderr, "this command works only on Windows\n%s\n", Usage)
	return 2
}
