# rex-peco

[peco](https://github.com/peco/peco)'s command line, with Rex's native picker
in place of a terminal UI. Lines come from FILE or stdin, and the chosen line
goes to stdout, so it drops in wherever peco is piped:

```sh
git branch --format='%(refname:short)' | rex-peco | xargs git switch
history | rex-peco --query ssh
find . -name '*.go' | rex-peco --exec 'xargs code'
```

Built on [rex-sdk-go](https://github.com/kazz187/rex-sdk-go). Needs the `rex` CLI and the rexsdk Lua
module loaded by Rex's init.lua (see the SDK's README).

```sh
go build -o ~/bin/rex-peco .
```

## Differences from peco

rex-peco takes every peco v0.6 option. The picker appears in the command
palette of the connected Rex apps, so rex-peco needs no terminal of its own.

- **Filtering** is Rex's. `--initial-filter` and `--filter` are ignored.
  rex-peco applies peco's default filter (IgnoreCase, `-term` excludes)
  itself only where Rex can't: for `--select-1`, `--select-all`, and
  `--exit-0` with `--query`, and for long input.
- **Over 2,000 lines**, the most a Rex picker holds, it shows the first 2,000
  matches of the query. Type a query and choose the row that uses the typed
  text to search every line again.
- **Typed text** (`Use "…"`, offered with `--print-query` and for long input)
  works like Enter in peco: it prints the first line that matches.
- **`--print-query`** prints the query rex-peco knows: `--query`, or text
  submitted with `Use`. Rex doesn't report what was typed before an item was
  chosen.
- **One line** is chosen at a time; there is no multi-selection.
- **Input is read to the end** before the picker opens, so `--follow` and
  endless input don't work.
- **Display options** have no effect: `--rcfile`, `--initial-index`,
  `--layout`, `--selection-prefix`, `--color`, `--height`. ANSI colors are
  removed for display and kept in the output.

Option descriptions and query semantics follow peco (MIT License).
