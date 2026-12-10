package input

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, []byte("from file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, []byte(" \n\t"), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "bin")
	if err := os.WriteFile(binary, []byte{0xff, 0xfe, 0x00}, 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		opts     Options
		want     string
		wantFile string
		wantErr  string
	}{
		{name: "file", opts: Options{File: file, StdinIsTTY: true}, want: "from file\n", wantFile: file},
		{name: "file ignores piped stdin", opts: Options{File: file, Stdin: strings.NewReader("pipe")}, want: "from file\n", wantFile: file},
		{name: "content", opts: Options{Content: "hello", ContentSet: true, StdinIsTTY: true}, want: "hello"},
		{name: "content ignores piped stdin", opts: Options{Content: "hello", ContentSet: true, Stdin: strings.NewReader("pipe")}, want: "hello"},
		{name: "dash reads stdin", opts: Options{File: "-", Stdin: strings.NewReader("pipe\n"), StdinIsTTY: true}, want: "pipe\n"},
		{name: "piped stdin", opts: Options{Stdin: strings.NewReader("pipe\n")}, want: "pipe\n"},
		{name: "tty no input", opts: Options{StdinIsTTY: true}, wantErr: "no input"},
		{name: "file and content", opts: Options{File: file, Content: "x", ContentSet: true}, wantErr: "mutually exclusive"},
		{name: "missing file", opts: Options{File: filepath.Join(dir, "nope")}, wantErr: "no such file"},
		{name: "directory", opts: Options{File: dir}, wantErr: "is a directory"},
		{name: "empty content", opts: Options{Content: "", ContentSet: true}, wantErr: "empty"},
		{name: "whitespace file", opts: Options{File: empty}, wantErr: "empty"},
		{name: "binary", opts: Options{File: binary}, wantErr: "UTF-8"},
		{name: "too large stdin", opts: Options{Stdin: strings.NewReader("12345"), Limit: 4}, wantErr: "too large"},
		{name: "too large content", opts: Options{Content: "12345", ContentSet: true, Limit: 4}, wantErr: "too large"},
		{name: "at limit", opts: Options{Stdin: strings.NewReader("1234"), Limit: 4}, want: "1234"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.opts.Limit == 0 {
				c.opts.Limit = 1 << 20
			}
			src, err := Resolve(c.opts)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if src.Content != c.want || src.Filename != c.wantFile {
				t.Errorf("got %q (%q), want %q (%q)", src.Content, src.Filename, c.want, c.wantFile)
			}
		})
	}
}
