// Package cmd implements the pbcli command line.
package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"privatebin-cli/internal/clipboard"
	"privatebin-cli/internal/config"
	"privatebin-cli/internal/input"
	"privatebin-cli/internal/privatebin"
)

// version is overridden at build time via -ldflags "-X privatebin-cli/cmd.version=...".
var version = "dev"

// Exit codes (spec 3.8).
const (
	exitOK      = 0
	exitUsage   = 1
	exitNetwork = 2
	exitServer  = 3
)

// env holds the process dependencies so the command can be tested in isolation.
type env struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	stdinIsTTY     bool
	getenv         func(string) string
	promptPassword func() (string, error)
	copyToClip     func(string) error
	transport      http.RoundTripper
}

type options struct {
	content        string
	duration       string
	format         string
	password       string
	passwordPrompt bool
	burn           bool
	url            string
	configPath     string
	json           bool
	copy           bool
	proxy          string
}

func newRootCmd(e *env) *cobra.Command {
	var o options
	cmd := &cobra.Command{
		Use:   "pbcli [flags] [FILE]",
		Short: "Upload text to a PrivateBin instance and print the share link",
		Long: `pbcli encrypts text on the client and uploads it to a PrivateBin instance,
then prints the share link. The decryption key lives only in the URL fragment.

Content comes from exactly one source: FILE, --content, or stdin (pipe, or FILE "-").
The share URL is printed to stdout; the delete URL is printed to stderr.

Password sources: --password (visible in shell history and ps), --password-prompt,
or the PBCLI_PASSWORD env var. The password is never read from the config file.

Proxy: --proxy / PBCLI_PROXY / config "proxy" (http://host:port or
socks5://host:port, optional user:password@). Without it, HTTPS_PROXY and
NO_PROXY are honored. With socks5 the proxy resolves the instance hostname.

Settings precedence: flag > env (PBCLI_URL, PBCLI_DURATION, PBCLI_FORMAT, PBCLI_PROXY) >
config file (--config, $PBCLI_CONFIG, $XDG_CONFIG_HOME/pbcli/config.yaml or
~/.config/pbcli/config.yaml) > built-in default.`,
		Example: `  pbcli notes.txt
  pbcli main.go --format code --duration 1d
  pbcli README.md -f md -d 1w --burn
  pbcli --content "hello" -d 1h
  echo "hello" | pbcli -d 1h
  cat log.txt | pbcli -d 10min -P
  pbcli notes.txt -c
  pbcli - < secret.txt
  pbcli secret.txt --url https://paste.example.com/
  pbcli notes.txt --proxy socks5://127.0.0.1:9050
  pbcli notes.txt --json | jq -r .url`,
		Args:          cobra.MaximumNArgs(1),
		Version:       version,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd, e, &o, args)
		},
	}
	cmd.SetIn(e.stdin)
	cmd.SetOut(e.stdout)
	cmd.SetErr(e.stderr)

	f := cmd.Flags()
	f.StringVar(&o.content, "content", "", "paste text given inline")
	f.StringVarP(&o.duration, "duration", "d", "1w", "expiration: 5m, 10m, 1h, 1d, 1w, 1M, 1y, never")
	f.StringVarP(&o.format, "format", "f", "txt", "paste format: txt, code, md, auto")
	f.StringVarP(&o.password, "password", "p", "", "additional password (visible in shell history and ps)")
	f.BoolVarP(&o.passwordPrompt, "password-prompt", "P", false, "prompt for the password on the terminal without echo")
	f.BoolVarP(&o.burn, "burn", "b", false, "burn after reading")
	f.StringVarP(&o.url, "url", "u", "https://privatebin.net/", "PrivateBin instance base URL")
	f.StringVar(&o.configPath, "config", "", "path to config file")
	f.BoolVar(&o.json, "json", false, "print result as JSON")
	f.BoolVarP(&o.copy, "copy", "c", false, "copy the share URL to the clipboard")
	f.StringVar(&o.proxy, "proxy", "", "proxy URL: http://host:port or socks5://host:port")
	return cmd
}

func run(cmd *cobra.Command, e *env, o *options, args []string) error {
	flags := cmd.Flags()

	settings, err := config.Load(o.configPath, e.getenv)
	if err != nil {
		return err
	}
	if flags.Changed("url") {
		settings.URL = o.url
	}
	if flags.Changed("duration") {
		settings.Duration = o.duration
	}
	if flags.Changed("format") {
		settings.Format = o.format
	}
	if flags.Changed("burn") {
		settings.Burn = o.burn
	}
	if flags.Changed("proxy") && o.proxy != "" {
		settings.Proxy = o.proxy
	}

	baseURL, err := privatebin.NormalizeBaseURL(settings.URL)
	if err != nil {
		return err
	}
	expire, err := privatebin.ParseExpire(settings.Duration)
	if err != nil {
		return err
	}
	if err := privatebin.ValidateFormat(settings.Format); err != nil {
		return err
	}
	var proxyURL *url.URL
	if settings.Proxy != "" {
		if proxyURL, err = config.ParseProxy(settings.Proxy); err != nil {
			return err
		}
	}

	var file string
	if len(args) == 1 {
		file = args[0]
	}
	src, err := input.Resolve(input.Options{
		File:       file,
		Content:    o.content,
		ContentSet: flags.Changed("content"),
		Stdin:      e.stdin,
		StdinIsTTY: e.stdinIsTTY,
		Limit:      settings.SizeLimit,
	})
	if err != nil {
		return err
	}
	formatter, err := privatebin.ParseFormatter(settings.Format, src.Filename)
	if err != nil {
		return err
	}

	password, err := resolvePassword(e, o, flags.Changed("password"))
	if err != nil {
		return err
	}

	transport := e.transport
	if transport == nil && proxyURL != nil {
		transport = newProxyTransport(proxyURL)
	}
	client := &privatebin.Client{
		BaseURL: baseURL,
		HTTP:    &http.Client{Timeout: settings.Timeout, Transport: transport},
	}
	res, err := client.Create(context.Background(), privatebin.Paste{
		Content:   src.Content,
		Password:  password,
		Expire:    expire,
		Formatter: formatter,
		Burn:      settings.Burn,
	})
	var pe *proxyError
	if errors.As(err, &pe) {
		return &privatebin.NetworkError{Err: fmt.Errorf("proxy %s: %w", proxyURL.Redacted(), pe.err)}
	}
	if err != nil {
		return err
	}

	if o.json {
		out, err := json.Marshal(res)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(e.stdout, string(out)); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
	} else {
		if _, err := fmt.Fprintln(e.stdout, res.URL); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		_, _ = fmt.Fprintln(e.stderr, "Delete URL: "+res.DeleteURL)
	}

	if o.copy {
		// The paste already exists and the link is on stdout, so a clipboard
		// failure is only a warning.
		if err := e.copyToClip(res.URL); err != nil {
			_, _ = fmt.Fprintf(e.stderr, "pbcli: warning: copy to clipboard failed: %v\n", err)
		} else if !o.json {
			_, _ = fmt.Fprintln(e.stderr, "Copied to clipboard")
		}
	}
	return nil
}

func resolvePassword(e *env, o *options, passwordSet bool) (string, error) {
	switch {
	case passwordSet && o.passwordPrompt:
		return "", errors.New("--password and --password-prompt are mutually exclusive")
	case passwordSet:
		if o.password == "" {
			return "", errors.New("password must not be empty")
		}
		return o.password, nil
	case o.passwordPrompt:
		pw, err := e.promptPassword()
		if err != nil {
			return "", err
		}
		if pw == "" {
			return "", errors.New("password must not be empty")
		}
		return pw, nil
	}
	return e.getenv(config.EnvPassword), nil
}

// exitCode maps an error to the spec 3.8 exit code.
func exitCode(err error) int {
	var apiErr *privatebin.APIError
	var netErr *privatebin.NetworkError
	switch {
	case err == nil:
		return exitOK
	case errors.As(err, &apiErr):
		return exitServer
	case errors.As(err, &netErr):
		return exitNetwork
	}
	return exitUsage
}

func execute(e *env, args []string) int {
	cmd := newRootCmd(e)
	cmd.SetArgs(args)
	err := cmd.Execute()
	if err != nil {
		_, _ = fmt.Fprintf(e.stderr, "pbcli: %v\n", err)
	}
	return exitCode(err)
}

// Execute runs pbcli with the process arguments and exits with the spec exit code.
func Execute() {
	e := &env{
		stdin:          os.Stdin,
		stdout:         os.Stdout,
		stderr:         os.Stderr,
		stdinIsTTY:     term.IsTerminal(int(os.Stdin.Fd())),
		getenv:         os.Getenv,
		promptPassword: promptPassword,
		copyToClip:     clipboard.Copy,
	}
	os.Exit(execute(e, os.Args[1:]))
}
