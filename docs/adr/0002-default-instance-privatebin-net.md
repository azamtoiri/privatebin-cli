# Default to https://privatebin.net when no instance is configured

`pbcli` works out of the box against `https://privatebin.net/`; users override it with `--url`, `PBCLI_URL`, or `url` in the config file. We chose zero-setup over forcing users to pick an instance on first run. This is acceptable because content is encrypted client-side, so the default instance only ever sees ciphertext and metadata (IP, size, expiry, format flags).

## Consequences

- Availability, rate limits (default 1 req / 10 s per IP) and allowed expire values of a third-party service affect the default experience; server errors are shown verbatim.
- Changing the default later silently moves users' pastes to a different host — treat as a breaking change.
