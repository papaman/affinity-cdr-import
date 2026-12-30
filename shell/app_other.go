//go:build !windows

package shell

import (
	"fmt"
	"os"
)

// KeepPage is a setting that only exists on Windows.
func KeepPage() bool { return false }

// Main runs the program. Outside Windows only --convert works.
func Main(conv Converter, argv []string) int {
	a, err := ParseArgs(argv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n%s\n", err, Usage)
		return 2
	}
	switch a.Cmd {
	case CmdConvert:
		return cmdConvert(conv, a, os.Stderr)
	case CmdVersion:
		fmt.Println(AppName, AppVersion)
		return 0
	}
	fmt.Fprintf(os.Stderr, "this command works only on Windows\n%s\n", Usage)
	return 2
}
