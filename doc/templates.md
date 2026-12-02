# Templates

A store file is deployed as it is, unless its name ends in `.tmpl`. The name, not
the bytes, decides what happens to it.

| Store file | Written to `$HOME` as | How |
|---|---|---|
| `.bashrc.tmpl` | `~/.bashrc` | rendered as a Go template |
| `.config/foo/bar.conf.tmpl` | `~/.config/foo/bar.conf` | rendered as a Go template |
| `.bashrc` | `~/.bashrc` | copied byte for byte |
| `.config/nvim/init.lua` | `~/.config/nvim/init.lua` | copied byte for byte |

Exactly one `.tmpl` suffix is dropped from the destination and the rest of the
relative path is kept. Every other store file is copied unchanged: UTF-8 text
holding `{{` is not a template, and a `.tmpl` file is rendered whatever its bytes
look like.

`status` and `diff` name the store entry next to the path it writes, so a template
stays recognisable: `create  ~/.bashrc  <- .bashrc.tmpl`.

## The data file

Values come from `.got/template-data.yaml` in the store: one YAML file you edit by
hand. `apply` skips the store's own `.got`, so it is never deployed.

Store file `.bashrc.tmpl`:

```
export EDITOR={{.editor}}
export GIT_AUTHOR_NAME="{{.git.name}}"
```

`.got/template-data.yaml`:

```yaml
editor: nvim
git:
  name: Ada Lovelace
```

`got apply` writes a `~/.bashrc` holding:

```bash
export EDITOR=nvim
export GIT_AUTHOR_NAME="Ada Lovelace"
```

A top level key is a field of the template, `{{.editor}}`; a nested map is read
with a dot, `{{.git.name}}`. Nothing else is a field: no environment variable, no
hostname, no value the user cannot see in that file.

## When data is missing

With no `.got/template-data.yaml`, or an empty one, templates run with no data. A
template that renders a value that is not there fails the whole run before the
first write, so a placeholder never lands over a working file. A literal
`<no value>` written in your own text is kept as text.

A data file that cannot be read, or whose content is not a YAML mapping, fails the
plan and names the file. `status`, `diff` and `apply` build that same plan, so a
store one of them refuses, all three refuse.

## Two entries, one destination

`.bashrc` and `.bashrc.tmpl` in the same directory would both write `~/.bashrc`.
Such a store is refused before anything is written, naming both store entries.
The same goes for a template whose destination another entry needs as a
directory, and, on Windows and on the macOS default, for two destinations that
differ only by case: those platforms compare a path without case, so `.Bashrc.tmpl`
and `.bashrc` would be one file.

## The template language

Templates are Go's [text/template](https://pkg.go.dev/text/template). Actions are
delimited by `{{` and `}}`; everything outside them reaches the output unchanged.
The pieces you will reach for most:

| Action | Effect |
|---|---|
| `{{.theme}}` | the top level field `theme` |
| `{{.git.name}}` | the field `name` inside `git` |
| `{{if .dark}}on{{else}}off{{end}}` | one branch or the other; `else` is optional |
| `{{range .hosts}}{{.}}{{end}}` | the body once per element, dot is the element |
| `{{with .git}}{{.name}}{{end}}` | dot set to `git` for the body |
| `{{printf "%d files" .count}}` | the built-in `printf` |
| `{{.editor \| printf "EDITOR=%s"}}` | a pipeline: the piped value is the last argument |

`{{-` and `-}}` trim the whitespace around an action, which keeps a rendered block
from collecting blank lines.

The language itself — every action, built-in function and rule — belongs to the
official Go documentation: <https://pkg.go.dev/text/template>. This page only
describes what `got` adds around it.
