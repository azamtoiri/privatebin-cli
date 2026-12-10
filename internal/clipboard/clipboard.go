// Package clipboard copies text to the system clipboard by shelling out to
// OS tools, avoiding a third-party dependency.
package clipboard

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

type command struct {
	name string
	args []string
}

func candidates() []command {
	switch runtime.GOOS {
	case "darwin":
		return []command{{"pbcopy", nil}}
	case "windows":
		return []command{{"clip.exe", nil}}
	default:
		var cmds []command
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			cmds = append(cmds, command{"wl-copy", nil})
		}
		return append(cmds,
			command{"xclip", []string{"-selection", "clipboard"}},
			command{"xsel", []string{"--clipboard", "--input"}},
		)
	}
}

// Copy puts text on the clipboard using the first available tool.
func Copy(text string) error {
	for _, c := range candidates() {
		path, err := exec.LookPath(c.name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, c.args...)
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	return errors.New("no clipboard tool found (need pbcopy, wl-copy, xclip, xsel or clip.exe)")
}
