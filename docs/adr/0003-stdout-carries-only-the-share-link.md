# Stdout carries only the share link

On success, stdout contains exactly one line — the share URL (or one JSON object with `--json`). The delete URL, hints and errors go to stderr. This makes `pbcli f.txt | pbcopy` and `URL=$(pbcli f.txt)` work without parsing. Scripts will depend on this contract, so adding any other output to stdout is a breaking change.
