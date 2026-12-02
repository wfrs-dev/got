# Templates: an explicit rule and real data

What a store file becomes must follow from its name, not from what its bytes look
like, and a template must be able to receive values the user writes down.

## Specs

S1. A store file whose name ends in `.tmpl` is rendered as a Go template, and its
    destination drops the suffix: `.bashrc.tmpl` deploys to `~/.bashrc`,
    `.config/foo/bar.conf.tmpl` deploys to `~/.config/foo/bar.conf`. The store
    entry keeps its own name in `status` and `diff` output.

S2. Every other store file is copied byte for byte. Content no longer decides:
    UTF-8 text that is not named `.tmpl` is copied, including text containing
    `{{`, and a `.tmpl` file is rendered whatever its bytes look like.

S3. Template data comes from `.got/template-data.yaml` inside the store. Top level
    keys are the template's fields: a file holding `theme: dark` renders
    `{{.theme}}` as `dark`. The file is never deployed, because `.got` is already
    skipped by the walk. Its format is YAML because, in the user's words, "el
    objetivo es que un usuario comun pueda editar las variables a gusto, editar un
    JSON a mano puede llegar a ser tedioso".

S4. With no data file, every template is executed with no data, exactly as before:
    a template that needs a value fails the whole run before the first write, and a
    literal `<no value>` written in the text is kept.

S5. A data file that cannot be read, or whose content is not a YAML mapping, fails
    the whole plan and names the file. A data file with no entries is the same as
    no data file.

S6. Two store entries that would write the same destination (`.bashrc` and
    `.bashrc.tmpl`) are refused before any write, naming both store entries.

S7. `status` and `diff` report exactly the entries `apply` would write, so both
    build the same plan and a refused store is refused by all three.

## Out of scope

- System facts (hostname, user, home) as implicit fields: the data file is the only
  source, so nothing a template uses is invisible.
- Environment variables as data.
- Any pruning or migration of existing stores: a store that relied on content
  sniffing must rename its templates to `*.tmpl` itself, which the README states.

## Tasks

| ID | Spec | Route | Commit |
|---|---|---|---|
| T1 | S1, S2, S6, S7 | worker: `internal/command`, suffix rule and duplicate refusal | `4d04c86` |
| T2 | S3, S4, S5 | worker: `internal/template` + `go.mod`, YAML data | `4d04c86` |
| T3 | S1–S7 docs | worker: `README.md`, `doc/templates.md` | `4d04c86`+next |

Slice boundary: T1 and T2 landed as one commit (`4d04c86`, 862 authored lines)
because the rule and the data it renders with meet in the same function, and the
tests interleave by design; splitting them by hunk would leave a commit that does
not compile. T3 is documentation only and lands on its own.

A bug the suffix rule exposed, fixed inside T1: a snapshot was written under the
store entry's name, so restoring a rendered file created `~/.bashrc.tmpl` and left
`~/.bashrc` untouched. Snapshots now mirror the home directory.

Also fixed while implementing S1: a store entry named only `.tmpl` has no name left
once the suffix is dropped, and the refusal now names the entry instead of an empty
path.

## Log

L1 (2026-12-02, user): "Continua con la prioridad 2"

L2 (2026-12-02, user, answering where template data comes from): "Hazlo en yaml, ya
que el objetivo es que un usuario comun pueda editar las variables a gusto, editar
un JSON a mano puede llegar a ser tedioso"

L3 (2026-12-02, decision): the data file is `.got/template-data.yaml` and is the only
source of data. The options offered were a JSON file plus system facts, a JSON file
alone, system facts alone, or environment variables; YAML replaces JSON, and system
facts are left out so no field is invisible to the user.

L4 (2026-12-02, evidence): a real defect the suffix rule exposed, found by the
implementation worker because its snapshot surface was outside its allowed paths —
`Entry.backUpTo` wrote the snapshot at `e.Rel` (the store name), while `restore` maps
snapshot names through `paths.ResolveHome`, so restoring a rendered file put the old
bytes at `~/.bashrc.tmpl` and left `~/.bashrc` holding the new ones. Approved route
(a): the snapshot mirrors the home directory, plus a restore round-trip test.

L5 (2026-12-02, follow-up not in this feature's scope): with no data, a missing value
used inside a control action does not fail the run, because only a `<no value>` that
reaches the output marks a failure; `{{if .dark}}` therefore takes its true branch.
S4 as written covers output only, so this is a separate decision.
