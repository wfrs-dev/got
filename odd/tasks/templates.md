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

S8. The store's own `.git/info/exclude` keeps only the snapshot directory out of
    the store's `git status` (`.got/backups/`), so the data file at
    `.got/template-data.yaml` stays visible and the user can commit it like any
    other file of the store.

S9. Two destinations that differ only by case are refused as a collision on
    Windows and on the macOS default, where a path is compared without case and
    the two are one file. Linux compares byte for byte, and the same store is
    accepted there: refusing it would be a false alarm.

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
| T3 | S1–S7 docs | worker: `README.md`, `doc/templates.md` | `424b43e` |
| T4 | S1 (status naming) | worker: `internal/command/status.go` + tests | `3351612` |
| T5 | S8 | worker: `internal/command/exclude.go` + tests, docs | `3351612` |

Slice boundary: T4 and T5 are the follow-up the independent verification produced
(L6), so this feature is one code commit, one docs commit and one fix commit, 1665
authored lines in total. T1 and T2 landed together (`4d04c86`, 862 authored lines)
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

L5 (2026-12-02, recorded not-a-defect): with no data, a missing value used inside a
control action does not fail the run and makes the condition false —
`{{if .dark}}on{{else}}off{{end}}` renders `off`. Only a `<no value>` that reaches
the output marks a failure, which is what S4 requires; there is nothing to fix.

L6 (2026-12-02, verification): the independent verifier passed S1-S7 on everything
except `status`, which printed only the destination and never the store entry (S1's
last clause, and two sentences of README and doc/templates.md promised it), and
flagged that excluding the whole `.got` made `.got/template-data.yaml` un-addable
(`git add` refuses it without `-f`). That is S8 and the reason it exists. Also
verified: `go mod verify`, `GOFLAGS=-mod=mod GOPROXY=off go build ./...`, and an
isolated `HOME` end-to-end run of `apply`/`status`/`diff`/second `apply`/`restore`.

L8 (2026-12-02, native review `review-0fc990552be62fc4`, also
`correction_required`): six CRITICAL, all `introduced`. Two fixed and committed in
`6bc2c4e`: `namesAFile` assumed a forward slash while a store entry carries the
platform's separator, and `LoadData` treated a dangling symbolic link as a missing
data file. Three were cases of the same thing — destinations that differ only by
case, one file on Windows and macOS — and became S9. The sixth asked for the same
thing from the resilience lens. The correction route was refused again by
`gentle_review_capture`, so the lineage was abandoned and a fresh review started.

L7 (2026-12-02, native review `review-075d39d408536818`, tier high, state
`correction_required`): three CRITICAL findings, all `introduced`, all real and
reproduced by the parent before fixing. `checkDestinations` compared destination
strings for equality only, so `foo.tmpl` plus `foo/.bashrc` was accepted and the
run wrote `~/.foo` as a file and then failed on `~/.foo/.bashrc`, leaving the home
directory half applied; and the empty-name guard only caught a whole path that
became empty, so `dir/.tmpl` (destination `~/.dir`) was accepted. The plan now
refuses a destination that another entry needs as a directory, and a destination
that no longer names a file (`dir/.tmpl`, `..tmpl`, `dir/..tmpl`), naming the store
entries in both cases.

The correction plan could not be submitted: bound STATUS offers the
`correction_plan_required` collect binding, and `gentle_review_capture` rejects it
as "collectBinding is missing or stale for current STATUS" in all three shapes the
tool documents as acceptable (the inner serialized string, the inner object, and
the `collectBinding` wrapper). Three attempts, no retry after that; the lineage is
left in `correction_required` and the receipt for this candidate is not obtained.

L9 (2026-12-02, native review `review-bf558a940b18ba69`, tier high, **approved**,
authority burned, four lenses): the corrected range closed without a correction.
Two rounds of findings are fixed in code and each one has its test: the `status`
naming, the narrowed exclusion, the destination that must name a file, the
parent/child conflict, both path separators, the dangling data link and the
case-folded collision (S9). Eight advisories came back non-blocking; one, the
multi-document YAML read, was refuted by the refuter. The rest are follow-ups:
`lastPathElement` treats a backslash as a separator even on POSIX, where it is a
legal filename byte, so such an entry is refused although it is valid; several new
test assertions hardcode `/` and Unix permission semantics and would fail on
Windows; `replaceExcludeRule` repeats the spellings `hasExcludeRule` already
matches; `BuildPlan` stays exported beside `BuildStorePlan`, so a future command
can bypass the data file; and `LoadData` reads the data path without requiring a
regular file, so a device or FIFO at that name would block or exhaust memory.
