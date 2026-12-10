package privatebin

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Expire is a PrivateBin API meta.expire value.
type Expire string

// Formatter is a PrivateBin API paste formatter.
type Formatter string

const (
	FormatPlaintext Formatter = "plaintext"
	FormatCode      Formatter = "syntaxhighlighting"
	FormatMarkdown  Formatter = "markdown"
)

// FormatAuto is the CLI value that infers the formatter from a file extension.
const FormatAuto = "auto"

var expireAliases = map[string]Expire{
	"5m": "5min", "5min": "5min",
	"10m": "10min", "10min": "10min",
	"1h": "1hour", "1hour": "1hour",
	"1d": "1day", "1day": "1day",
	"1w": "1week", "1week": "1week",
	"1M": "1month", "1month": "1month",
	"1y": "1year", "1year": "1year",
	"never": "never",
}

// ValidDurations lists accepted CLI duration values, for error messages.
const ValidDurations = "5m, 10m, 1h, 1d, 1w, 1M, 1y, never (long forms: 5min, 10min, 1hour, 1day, 1week, 1month, 1year)"

// ParseExpire maps a CLI duration value to the API expire key.
func ParseExpire(s string) (Expire, error) {
	if e, ok := expireAliases[s]; ok {
		return e, nil
	}
	return "", fmt.Errorf("invalid duration %q, valid values: %s", s, ValidDurations)
}

var formatAliases = map[string]Formatter{
	"txt": FormatPlaintext, "text": FormatPlaintext, "plain": FormatPlaintext,
	"code": FormatCode, "src": FormatCode,
	"md": FormatMarkdown, "markdown": FormatMarkdown,
}

// ValidFormats lists accepted CLI format values, for error messages.
const ValidFormats = "txt, text, plain, code, src, md, markdown, auto"

// ValidateFormat reports whether s is an accepted CLI format value (including auto).
func ValidateFormat(s string) error {
	if _, ok := formatAliases[s]; ok || s == FormatAuto {
		return nil
	}
	return fmt.Errorf("invalid format %q, valid values: %s", s, ValidFormats)
}

var codeExtensions = map[string]bool{
	".go": true, ".py": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true,
	".tsx": true, ".jsx": true, ".sh": true, ".bash": true, ".zsh": true, ".fish": true,
	".c": true, ".h": true, ".cc": true, ".cpp": true, ".cxx": true, ".hpp": true,
	".rs": true, ".java": true, ".kt": true, ".kts": true, ".scala": true, ".swift": true,
	".rb": true, ".php": true, ".pl": true, ".lua": true, ".cs": true, ".fs": true,
	".hs": true, ".ex": true, ".exs": true, ".erl": true, ".clj": true, ".dart": true,
	".r": true, ".sql": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
	".xml": true, ".html": true, ".css": true, ".scss": true, ".vue": true, ".nix": true,
	".tf": true, ".proto": true, ".ps1": true, ".bat": true, ".mk": true, ".dockerfile": true,
}

// ParseFormatter maps a CLI format value to the API formatter. For "auto" the
// formatter is inferred from filename's extension; an empty filename (inline
// content or stdin) resolves to plaintext.
func ParseFormatter(s, filename string) (Formatter, error) {
	if f, ok := formatAliases[s]; ok {
		return f, nil
	}
	if s != FormatAuto {
		return "", ValidateFormat(s)
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch {
	case filename == "":
		return FormatPlaintext, nil
	case ext == ".md" || ext == ".markdown":
		return FormatMarkdown, nil
	case codeExtensions[ext]:
		return FormatCode, nil
	case strings.EqualFold(filepath.Base(filename), "Makefile"),
		strings.EqualFold(filepath.Base(filename), "Dockerfile"):
		return FormatCode, nil
	}
	return FormatPlaintext, nil
}
