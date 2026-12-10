# pbcli — Specification

Status: draft v0.3 (2026-12-10)

Related decisions: [docs/adr/](../adr/)

## 1. Goal

`pbcli` is a small command-line client that uploads text — from a file, an inline
flag, or stdin — to a [PrivateBin](https://privatebin.info/) instance and prints
the share link.

PrivateBin is a zero-knowledge pastebin: the server stores only ciphertext.
Encryption happens on the client, and the decryption key travels only in the URL
fragment (`#...`), which browsers never send to the server. Therefore `pbcli`
**must** implement client-side encryption itself — it cannot just POST plain text
(see [ADR-0001](../adr/0001-json-api-with-client-side-encryption.md)).

PrivateBin has an official JSON API (since v1.3, format version 2). `pbcli` talks
to it directly over HTTPS; no scraping of the web UI is needed.

## 2. Scope

### In scope (v1)
- Create a paste from a file, `--content`, or stdin.
- Options: expiration, format, password, burn-after-reading.
- Configurable instance URL and defaults (flag > env > config file > built-in).
- Print share URL; print delete URL to the console (no delete command).
- Copy share URL to clipboard (`--copy`).

### Out of scope (v1, candidates for later)
- Reading/decrypting existing pastes (`pbcli get <url>`).
- Deleting pastes (`pbcli delete`) — not planned; the delete URL is printed instead.
- File attachments (binary upload via `attachment` field).
- Open discussion / comments — dropped, not planned.
- Legacy format v1 (PrivateBin < 1.3).

## 3. CLI

```
pbcli [flags] [FILE]
```

Binary name: `pbcli` (Go module stays `privatebin-cli`; cobra `Use: "pbcli"`).

### 3.1 Input sources

Exactly **one** content source is used per invocation:

| Source | How | Example |
|---|---|---|
| File | positional `FILE` | `pbcli notes.txt` |
| Inline | `--content <text>` | `pbcli --content "hello" -d 1h` |
| Stdin | pipe / redirect, or `FILE` = `-` | `echo "hello" \| pbcli -d 1h` |

Resolution rules:
1. `FILE` and `--content` both given → usage error (exit 1).
2. `FILE` given (and not `-`) → read file.
3. `--content` given → use its value verbatim.
4. `FILE` = `-` → read stdin.
5. Nothing given and stdin is **not** a TTY (pipe/redirect) → read stdin.
6. Nothing given and stdin **is** a TTY → usage error with a hint; never block
   waiting for keyboard input.
7. If a file/`--content` source is chosen while stdin is also piped, stdin is
   ignored (no error) — matches common CLI behavior.

Content is sent byte-for-byte: trailing newline from `echo` is preserved, no
trimming. Content that is empty after reading (zero bytes or whitespace only)
→ error. Content must be valid UTF-8 (binary files → error; attachments are out
of scope).

### 3.2 Flags

| Flag | Short | Type | Default | Description |
|---|---|---|---|---|
| `--content` | | string | — | Paste text given inline (see 3.1) |
| `--duration` | `-d` | string | `1w` | Expiration (see 3.3) |
| `--format` | `-f` | string | `txt` | Paste format (see 3.4) |
| `--password` | `-p` | string | — | Additional password given inline (see 3.5) |
| `--password-prompt` | `-P` | bool | false | Prompt for password on the TTY without echo (see 3.5) |
| `--burn` | `-b` | bool | false | Burn after reading ("Удалить после прочтения") |
| `--url` | `-u` | string | `https://privatebin.net/` | PrivateBin instance base URL |
| `--config` | | string | see 4 | Path to config file |
| `--json` | | bool | false | Print result as JSON (`url`, `id`, `deletetoken`, `delete_url`) |
| `--copy` | `-c` | bool | false | Copy the share URL to clipboard |
| `--version` | | | | Print version |

All defaults marked above are **built-in** defaults and can be overridden in the
config file or via env vars (section 4).

`--burn=false` turns off a `burn: true` config default.

### 3.3 Duration values

Accepted user values map to the API `meta.expire` key:

| CLI value | API value |
|---|---|
| `5m`, `5min` | `5min` |
| `10m`, `10min` | `10min` |
| `1h`, `1hour` | `1hour` |
| `1d`, `1day` | `1day` |
| `1w`, `1week` | `1week` |
| `1M`, `1month` | `1month` |
| `1y`, `1year` | `1year` |
| `never` | `never` |

Any other value → error listing valid options. Note: the instance's admin may
restrict the set; the server then returns an error which is shown to the user.

### 3.4 Format values

| CLI value | API `formatter` | UI label |
|---|---|---|
| `txt`, `text`, `plain` | `plaintext` | Plain Text |
| `code`, `src` | `syntaxhighlighting` | Source Code |
| `md`, `markdown` | `markdown` | Markdown |

Optional (`--format auto`): infer from file extension — `.md` → markdown,
known source extensions (`.go`, `.py`, `.js`, `.sh`, …) → code, else txt.
For `--content` / stdin, `auto` resolves to `txt`.

### 3.5 Password

Two separate flags (pflag optional values would force `--password=value` syntax):

1. `--password <value>` / `-p <value>` — convenient, but visible in shell history
   and `ps`; documented as such.
2. `--password-prompt` / `-P` — prompt on the TTY without echo
   (`golang.org/x/term`). The prompt is read from `/dev/tty`, not stdin, so it
   works together with piped content (`cat f | pbcli -P`). No controlling
   terminal → error suggesting `PBCLI_PASSWORD`.
3. `PBCLI_PASSWORD` env var — used when neither flag is given.

`--password` and `--password-prompt` together → usage error.
An empty password (empty value or empty prompt input) → usage error.
The password is **never** read from the config file.

### 3.6 Examples

```sh
pbcli notes.txt
pbcli main.go --format code --duration 1d
pbcli README.md -f md -d 1w --burn
pbcli --content "hello" -d 1h
echo "hello" | pbcli -d 1h
cat log.txt | pbcli -d 10min -P
pbcli notes.txt -c
pbcli - < secret.txt
pbcli secret.txt --url https://paste.example.com/
pbcli notes.txt --json | jq -r .url
```

### 3.7 Output

Default (stdout, one line — pipe-friendly):
```
https://privatebin.net/?a1b2c3d4e5f6a7b8#<base58key>
```
The delete URL is only printed — there is no delete subcommand. It goes to
**stderr**, so it is visible in the console but `pbcli f.txt | pbcopy` copies only
the link (see [ADR-0003](../adr/0003-stdout-carries-only-the-share-link.md)):
```
Delete URL: https://privatebin.net/?pasteid=a1b2c3d4e5f6a7b8&deletetoken=<token>
```

With `--copy`, the share URL is also put on the clipboard and `Copied to
clipboard` is printed to stderr. Clipboard failure is a warning on stderr, not an
error (exit 0) — the paste was already created and the link is on stdout.

With `--json`, a single JSON object goes to stdout and nothing else is printed
on success:
```json
{"url": "...", "id": "...", "deletetoken": "...", "delete_url": "...", "expire": "1week"}
```

With `--burn`, use the `#-<key>` variant (PrivateBin > 1.7) so link-preview
bots don't burn the paste (see open questions).

Errors always go to stderr, prefixed `pbcli: `.

### 3.8 Exit codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | Usage / validation error (bad flag, file not found, empty input, too large, conflicting sources) |
| 2 | Network / HTTP error |
| 3 | Server returned `status: 1` (API error message printed) |

## 4. Configuration

### 4.1 Precedence

For every setting: **flag > env var > config file > built-in default**.

### 4.2 Config file

Location (first existing wins):
1. `--config <path>`
2. `$PBCLI_CONFIG`
3. `$XDG_CONFIG_HOME/pbcli/config.yaml` (fallback `~/.config/pbcli/config.yaml`,
   also on macOS — `os.UserConfigDir()` is **not** used, to keep the path predictable)

A missing config file is not an error. An unknown key or invalid value is an error
(exit 1) naming the file and key.

```yaml
# ~/.config/pbcli/config.yaml
url: https://privatebin.net/   # instance base URL
duration: 1w                   # any value from 3.3
format: txt                    # any value from 3.4
burn: false
size_limit: 10MiB              # client-side pre-check, see 5.4
timeout: 30s                   # HTTP timeout
```

### 4.3 Env vars

| Env | Setting |
|---|---|
| `PBCLI_URL` | `url` |
| `PBCLI_DURATION` | `duration` |
| `PBCLI_FORMAT` | `format` |
| `PBCLI_PASSWORD` | password (env only) |
| `PBCLI_CONFIG` | config file path |

### 4.4 Built-in defaults

| Setting | Value |
|---|---|
| `url` | `https://privatebin.net/` ([ADR-0002](../adr/0002-default-instance-privatebin-net.md)) |
| `duration` | `1w` |
| `format` | `txt` |
| `burn` | `false` |
| `size_limit` | `10MiB` |
| `timeout` | `30s` |

## 5. Protocol (PrivateBin API v2)

### 5.1 Request

```
POST <base_url>
X-Requested-With: JSONHttpRequest
Content-Type: application/json
```

```json
{
  "v": 2,
  "adata": [
    ["<b64 iv>", "<b64 salt>", 100000, 256, 128, "aes", "gcm", "zlib"],
    "plaintext",
    0,
    0
  ],
  "ct": "<b64 ciphertext+tag>",
  "meta": { "expire": "1week" }
}
```

`adata` = `[cipher_params, formatter, opendiscussion(0|1), burnafterreading(0|1)]`.
`opendiscussion` is always `0` — pbcli does not support discussions.

### 5.2 Encryption

1. `paste_data` = UTF-8 JSON `{"paste": "<content>"}`.
2. Compress: `zlib` mode (see open question about raw DEFLATE vs zlib header — must
   match the reference JS implementation byte-wise).
3. `paste_key` = 32 random bytes (`crypto/rand`).
4. `passphrase` = `paste_key` (+ UTF-8 password bytes if a password is set).
5. `salt` = 8 random bytes; `iv` = 16 random bytes.
6. `kdf_key` = PBKDF2-HMAC-SHA256(passphrase, salt, 100000 iterations, 32 bytes).
7. `ct` = AES-256-GCM(kdf_key, iv, nonce size 16, tag 128 bit), additional data =
   the exact JSON bytes of `adata` that are sent in the request. Tag appended to
   ciphertext (Go `gcm.Seal` default). Base64 (std, padded).
8. Share URL = `<base_url>?<id>#<base58(paste_key)>` (Bitcoin base58 alphabet).

Important: `adata` must be serialized once and the same bytes used both as GCM
AAD and in the request body (embed as `json.RawMessage`).

### 5.3 Response

Success: `{"status": 0, "id": "<16 hex>", "url": "<base>?<id>", "deletetoken": "<token>"}`
Error:   `{"status": 1, "message": "<text>"}`

Delete URL (for display): `<base_url>?pasteid=<id>&deletetoken=<token>`.

### 5.4 Limits

- Default server `sizelimit` = 10 MiB. CLI pre-checks plaintext size against
  `size_limit` (default 10 MiB) and fails fast with a clear error. Stdin is read
  through `io.LimitReader(size_limit+1)` so a huge pipe does not exhaust memory.
- Empty input → error.
- Default server rate limit: 1 request / 10 s per IP → show server message as-is.
- HTTP timeout: `timeout` (default 30 s).
- `url` must be `https://` (plain `http://` only for `localhost`/`127.0.0.1`,
  for local testing).

## 6. Architecture (Go)

```
main.go
cmd/root.go            cobra root = create command (flags, input resolution, output)
internal/input/        resolve FILE / --content / stdin (TTY detection)
internal/privatebin/
    client.go          Client{BaseURL, HTTP}; Create(ctx, Paste) (Result, error)
    crypto.go          encrypt(), deriveKey(), compress()
    types.go           Expire / Formatter enums + parsing
internal/base58/       own small encoder (Bitcoin alphabet), no dependency
internal/config/       config file + env + defaults resolution
```

Dependencies: `spf13/cobra` (already present), stdlib `crypto/pbkdf2`
(Go 1.24+, project is on 1.27), `golang.org/x/term` (password prompt, TTY check),
`gopkg.in/yaml.v3` for config (approved). Clipboard: shell out to `pbcopy`
(macOS), `wl-copy` / `xclip` / `xsel` (Linux), `clip.exe` (Windows) — no extra
dependency; alternatively `atotto/clipboard` (to be confirmed).
New dependencies are confirmed before being added.

## 7. Testing

- Unit: duration/format parsing, base58 vs known vectors, adata serialization.
- Unit: input resolution table (file / `--content` / `-` / piped / TTY / conflicts).
- Unit: config precedence (flag > env > file > default).
- Crypto round-trip: encrypt → decrypt in test, compare plaintext.
- Interop: decrypt a fixture paste produced by the official PrivateBin web client
  (fixture JSON + key committed to `testdata/`).
- Client: `httptest.Server` checks headers, body shape, error handling.
- Optional e2e (build tag `e2e`): local PrivateBin via docker
  (`privatebin/nginx-fpm-alpine`), create paste, fetch and decrypt.

## 8. Open questions

1. **Compression bytes**: wiki says `"zlib"`, but the JS client is believed to emit raw
   DEFLATE without zlib header. Verify against `js/privatebin.js` + interop test.
2. **Burn link variant** `#-key`: only works on PrivateBin > 1.7. Use by default or
   behind a flag?
3. **Clipboard implementation**: shell out to OS tools vs `atotto/clipboard`.
4. **Attachments** (binary files, images) — v2?
5. **`get` subcommand** — v2?

## 9. Decisions log

- Password: two flags `--password <value>` and `--password-prompt` (`-P`).
- Config format: YAML via `gopkg.in/yaml.v3`.
- `--copy` / `-c` is in v1; `--content` has no short flag.
- Open discussion (`--discussion`) removed — not needed.
- Delete URL is only printed to the console; no `delete` subcommand.
- Default instance `https://privatebin.net/`, default duration `1w` — overridable in config.
