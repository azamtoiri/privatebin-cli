# Use the PrivateBin JSON API v2 with client-side encryption

PrivateBin is zero-knowledge: the server accepts only ciphertext, and the key lives in the URL fragment. We talk to the official JSON API (format v2, PrivateBin ≥ 1.3) and implement the encryption in Go ourselves (PBKDF2-SHA256 + AES-256-GCM, base58 key), instead of scraping the web UI or driving a headless browser. This keeps pbcli a single static binary with no JS runtime.

## Considered Options

- **Scrape / automate the web UI** — rejected: encryption runs in browser JS, so we would need a headless browser; fragile and heavy.
- **Wrap an existing Go client library** — rejected for now: adds a dependency for ~200 lines of well-specified crypto; we want control over the byte-exact `adata` serialization.
- **Support format v1 (< 1.3)** — rejected: legacy, different crypto (SJCL), not worth the complexity.

## Consequences

- Correctness depends on byte-exact compatibility with the reference JS client (adata serialization, compression mode). An interop test against a paste produced by the official web client is mandatory.
- Instances older than 1.3 are unsupported.
