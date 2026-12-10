package cmd

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"golang.org/x/term"
)

// promptPassword reads the password from the controlling terminal rather than
// stdin, so it works while paste content is piped in.
func promptPassword() (string, error) {
	inPath, outPath := "/dev/tty", "/dev/tty"
	if runtime.GOOS == "windows" {
		inPath, outPath = "CONIN$", "CONOUT$"
	}
	noTTY := errors.New("no terminal available for --password-prompt; set PBCLI_PASSWORD instead")

	in, err := os.OpenFile(inPath, os.O_RDWR, 0)
	if err != nil {
		return "", noTTY
	}
	defer func() { _ = in.Close() }()
	out := in
	if outPath != inPath {
		if out, err = os.OpenFile(outPath, os.O_WRONLY, 0); err != nil {
			return "", noTTY
		}
		defer func() { _ = out.Close() }()
	}
	if !term.IsTerminal(int(in.Fd())) {
		return "", noTTY
	}

	_, _ = fmt.Fprint(out, "Password: ")
	pw, err := term.ReadPassword(int(in.Fd()))
	_, _ = fmt.Fprintln(out)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	return string(pw), nil
}
