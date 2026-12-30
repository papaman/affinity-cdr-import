//go:build !windows

package fonts

import (
	"os"
	"path/filepath"
)

func systemFonts() (dirs, files []string) {
	dirs = []string{"/usr/share/fonts", "/usr/local/share/fonts", "/Library/Fonts", "/System/Library/Fonts"}
	if h, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(h, ".fonts"), filepath.Join(h, ".local/share/fonts"), filepath.Join(h, "Library/Fonts"))
	}
	return dirs, nil
}
