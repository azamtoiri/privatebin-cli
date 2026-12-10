// Package input resolves the paste content source: FILE, --content or stdin.
package input

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"
)

// Options describes what the user passed on the command line.
type Options struct {
	// File is the positional FILE argument; "" means none, "-" means stdin.
	File string
	// Content is the --content value; ContentSet reports whether the flag was given.
	Content    string
	ContentSet bool
	Stdin      io.Reader
	StdinIsTTY bool
	// Limit is the maximum content size in bytes.
	Limit int64
}

// Source is the resolved content.
type Source struct {
	Content string
	// Filename is set when content came from a file (used by --format auto).
	Filename string
}

// ErrNoInput is returned when nothing was given and stdin is a terminal.
var ErrNoInput = errors.New("no input: pass FILE, --content <text>, or pipe data via stdin (see --help)")

// Resolve picks exactly one content source and reads it.
func Resolve(o Options) (*Source, error) {
	var (
		data     []byte
		filename string
		err      error
	)
	switch {
	case o.File != "" && o.ContentSet:
		return nil, errors.New("FILE and --content are mutually exclusive")
	case o.File != "" && o.File != "-":
		filename = o.File
		data, err = readFile(o.File, o.Limit)
	case o.ContentSet:
		data = []byte(o.Content)
	case o.File == "-" || !o.StdinIsTTY:
		data, err = readLimited(o.Stdin, o.Limit, "stdin")
	default:
		return nil, ErrNoInput
	}
	if err != nil {
		return nil, err
	}
	if err := validate(data, o.Limit); err != nil {
		return nil, err
	}
	return &Source{Content: string(data), Filename: filename}, nil
}

func readFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if st, err := f.Stat(); err == nil && st.IsDir() {
		return nil, fmt.Errorf("%s: is a directory", path)
	}
	return readLimited(f, limit, path)
}

func readLimited(r io.Reader, limit int64, name string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return data, nil
}

func validate(data []byte, limit int64) error {
	if int64(len(data)) > limit {
		return fmt.Errorf("content is too large: exceeds size limit of %d bytes", limit)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("content is empty")
	}
	if !utf8.Valid(data) {
		return errors.New("content is not valid UTF-8 (binary files are not supported)")
	}
	return nil
}
