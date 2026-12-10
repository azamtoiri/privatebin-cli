# pbcli — Proxy support

Status: draft v0.1 (2026-12-10)

Extends: [cli.md](cli.md)

## 1. Goal

Let `pbcli` reach the PrivateBin instance through an HTTP or SOCKS5 proxy
(corporate networks, Tor, SSH dynamic forwarding `ssh -D`).

## 2. Setting

| Setting | Default | Description |
|---|---|---|
| `proxy` | none | Proxy address starting with scheme `http://` or `socks5://` |

Sources, same precedence as all other settings (cli.md §4.1):

| Source | Name |
|---|---|
| Flag | `--proxy <url>` (no short form) |
| Env var | `PBCLI_PROXY` |
| Config file | `proxy:` |
| Built-in default | none |

```yaml
# ~/.config/pbcli/config.yaml
proxy: socks5://127.0.0.1:1080
```

```sh
pbcli notes.txt --proxy http://proxy.corp.local:3128
pbcli notes.txt --proxy socks5://127.0.0.1:9050          # Tor
PBCLI_PROXY=socks5://user:pass@10.0.0.1:1080 pbcli notes.txt
```

## 3. Value format

```
<scheme>://[user:password@]host:port
```

- `scheme` — `http` or `socks5`. Anything else (`https://`, `socks4://`, no
  scheme, `host:port` only) → usage error (exit 1) listing the allowed schemes.
- `host` and `port` are required. Missing port → usage error (no implicit
  default port, to avoid silently connecting to the wrong service).
- Optional `user:password` — proxy authentication:
  - `http://` → sent as `Proxy-Authorization: Basic ...`;
  - `socks5://` → SOCKS5 username/password auth (RFC 1929).
  - Special characters in credentials must be percent-encoded.
- Path, query and fragment are not allowed → usage error.
- Empty value (`--proxy ""`, `PBCLI_PROXY=`) is treated as "not set" at that level.

### SOCKS5 and DNS

With `socks5://`, the target hostname is resolved **by the proxy**, not locally
(Go's `net/http` treats `socks5` the same as `socks5h`). This matters for Tor
and avoids DNS leaks; it is the intended behavior and is documented in the README.

## 4. Relation to standard proxy env vars

`HTTPS_PROXY` / `HTTP_PROXY` / `NO_PROXY` (and lowercase forms) are the de-facto
standard, and Go's default transport already honors them.

Resolution order:
1. `proxy` setting from flag / `PBCLI_PROXY` / config — if set, it is used for
   every request, and `HTTPS_PROXY` / `NO_PROXY` are ignored.
2. Otherwise — standard env vars via `http.ProxyFromEnvironment`
   (`HTTPS_PROXY` for `https://` instances, `NO_PROXY` respected; `localhost`
   is never proxied).
3. Otherwise — direct connection.

To force a direct connection while `HTTPS_PROXY` is set in the shell, use
`NO_PROXY=*` (see open questions for a dedicated switch).

## 5. Behavior

- The instance URL stays `https://` (cli.md §5.4). Through an `http://` proxy,
  HTTPS is tunneled with `CONNECT`, so the proxy sees only the target host and
  TLS traffic. The paste itself is additionally encrypted client-side, so a proxy
  never sees plaintext in any mode.
- The `timeout` setting covers the whole request, including connecting to the proxy.
- `--copy`, output and exit codes are unchanged.

## 6. Errors

| Situation | Exit code | Message (stderr) |
|---|---|---|
| Invalid proxy value (scheme, port, path, unparsable) | 1 | `pbcli: invalid proxy "<redacted url>": <reason>` |
| Cannot connect to proxy / proxy refused / auth failed | 2 | `pbcli: proxy <redacted url>: <error>` |

Proxy credentials are **never** printed: every log/error uses
`url.URL.Redacted()` (`socks5://user:xxxxx@host:1080`). `--json` output does not
include the proxy.

## 7. Security notes

- A proxy password in `config.yaml` is stored in plain text; the README
  recommends `PBCLI_PROXY` or file permissions `0600`. pbcli does not enforce
  permissions.
- `--proxy` with credentials is visible in shell history and `ps`, same as
  `--password`.

## 8. Implementation

No new dependencies: `net/http` natively supports `http`, `https`, `socks5`,
`socks5h` proxy URLs in `http.Transport.Proxy`, with userinfo used for proxy auth.

- `internal/config`: add `Proxy string` to `Settings`, `proxy` to `fileConfig`,
  `EnvProxy = "PBCLI_PROXY"`; validate in one function `ParseProxy(string) (*url.URL, error)`.
- `cmd/root.go`: add `--proxy` flag; build the transport:
  - proxy set → clone `http.DefaultTransport`, `Proxy = http.ProxyURL(u)`;
  - not set → `http.DefaultTransport` (keeps `ProxyFromEnvironment`).
- Tests' injected transport (`env.transport`) keeps taking priority, so existing
  tests are unaffected.

## 9. Testing

- Unit: `ParseProxy` table — valid http/socks5, with/without credentials;
  rejected: `https://`, `socks4://`, no scheme, no port, with path, garbage.
- Unit: precedence flag > `PBCLI_PROXY` > config > none.
- Unit: credentials are redacted in error messages.
- Integration (HTTP proxy): `httptest` server acting as proxy, assert the request
  went through it and `Proxy-Authorization` was sent when credentials are given.
- Integration (SOCKS5): minimal in-test SOCKS5 listener (no auth + user/pass),
  or skip under a build tag if it turns out too heavy.

## 10. Open questions

1. **Disable switch**: add `--proxy none` / `--no-proxy` to ignore a config
   proxy and `HTTPS_PROXY` for one run, or is `NO_PROXY=*` enough?
2. **Extra schemes**: also accept `https://` (TLS to the proxy) and `socks5h://`
   (explicit alias)? Both work in stdlib at no cost.
3. **Standard env vars**: keep honoring `HTTPS_PROXY`/`NO_PROXY` (current implicit
   behavior), or ignore them and use only `proxy`?
