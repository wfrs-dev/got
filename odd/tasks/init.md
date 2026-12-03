# got init — bootstrap the store

`got init` creates the store where `got` keeps the dotfiles repository: it
clones a repository the user already has, or starts a new one to add
configurations to. Doc: `odd/tasks/init.md` T1-T3.

## Specs

S1. `got init` without `--remote` creates the store directory when it is
missing and initializes a new git repository inside it, so the configurations
that are required can be added there.

S2. `got init` when the store directory already exists **without** a git
repository runs `git init` in place and keeps the files already in that
directory. (Decision L2: "git init solo si no hay repo dentro".)

S3. `got init --remote <url>` clones the repository at `<url>` into the store
directory: "cuando se incluya la opción `remote` con una url de repositorio
valida, clone el proyecto en el directorio got del usuario".

S4. When a git repository already exists in the store, `got init` "avisa que ya
existe y no hace nada": it refuses, naming the store on stderr, and changes
nothing — no clone, no `git init`, no file written. The exit code is 1, so a
script can tell "nothing was created" from "the store was created".

S5. After a successful clone, `.got/backups/` is added to the clone's
`.git/info/exclude`, the same rule `apply` already writes, so snapshots never
appear as untracked files in a store that tracks its own dotfiles. (Decision
L2: "Sí, excluir .got/backups/ en el clon".)

S6. `--remote` given without a repository URL is refused by name, and so is a
second `--remote`: `got init: \`--remote\` needs a repository URL`, exit 1. The
store is not created. The option is bound as a slice so an absent option (zero
values) is distinguishable from an explicitly empty one (one empty value); a
plain string flag cannot tell them apart. (Corrected after native review
`review-56be56f82e60e7ce`, finding `R3-001`.)

S7. The URL is not validated by shape — `git clone` is the validator, and a
repository it cannot reach is reported with the URL named and exit 1. Git's own
stderr reaches the terminal, so an interactive credential prompt and the
transfer progress work.

S8. Both spellings of the option parse: `--remote <url>` and `--remote=<url>`.

S9. `--remote` into a store directory that exists, holds files, and is not a git
repository is refused — `git clone` would otherwise fail with a raw git message;
the refusal names the directory and leaves it untouched.

S10. `README.md` documents the command in the commands table and in the quick
path, and the "A new machine is one `git clone` and one `got apply` away"
sentence now names `got init --remote <url>` as the way to get the store.

S11. The repository URL reaches `git clone` after a `--` separator, so a value
that begins with `-` stays a URL instead of being read as a git option.

## Out of scope

- Applying the clone into `$HOME`: `init` only prepares the store, `apply`
  deploys it. Nothing about `plan`, `backup` or `template` changes.
- An initial commit in a new store: the repository starts empty, so the user
  chooses the first message. `git init` alone creates it, with an unborn branch.
- A `--branch`/`--depth` passthrough to `git clone`. Not requested.

## Tasks

| ID | Spec | Route | Commit |
|---|---|---|---|
| T1 | S1, S2, S3, S4, S6, S7, S8, S9 | parent: `internal/command/init.go`, `internal/command/init_test.go`, `cmd/got/main.go` | `fe55885` |
| T2 | S10 | parent: `README.md` | `fe55885` |

Slice boundary: one new command, its tests and the docs that describe it — one
work unit, because the command is the behavior and the docs are the same
behavior seen by a reader. The unit is 511 authored lines, past the advisory 400
line review budget: the tests (261) are more than half of it, and splitting them
from the command would break the rule that a behavior lands with its tests. The
delivery shape is decided when the branch is published; the single commit keeps
the command and its evidence together.

## Log

L1 (2026-12-03, the user's request, verbatim): "quiero agregar un comando
`init`, que cuando se incluya la opción `remote` con una url de repositorio
valida, clone el proyecto en el directorio got del usuario, si no, crear la
carpeta y crear un repositorio git nuevo en got, para que se pueda agregar las
configuraciones que se requieran, si en el caso de usar el comando `init` y ya
existe un repositorio, avisa que ya existe y no hace nada"

L2 (2026-12-03, two decisions the request left open, answered by the user):

- The store directory exists but holds no git repository: `git init` in place
  and keep the files there; only an existing *repository* is refused.
- After a successful clone: add `.got/backups/` to the clone's
  `.git/info/exclude`, the same rule `apply` writes.

L3 (2026-12-03, superseded by L6): the first reading of "no hace nada" made the
already-exists case a successful no-op: notice on stdout, exit 0. L6 records the
user's correction.

L6 (2026-12-03, the user's decision, verbatim: "`got init` sale con exit 1"): the
already-exists case is a refusal — message on stderr, exit 1 — so a script can
tell that nothing was created. The test now asserts the error names the store,
that stdout stays empty, and that `HEAD` did not move.

L4 (2026-12-03, superseded by L8): flaggy binds a flag's value only when the
option is present, and an absent option leaves the zero value, so with a plain
string flag `--remote ""` and no `--remote` at all are the same string. That was
recorded as behavior; L8 records why it became a defect instead.

L8 (2026-12-03, native review `review-56be56f82e60e7ce`, BLOCKER `R3-001`,
deterministic and not refuted): treating an explicit empty `--remote` as an
absent one silently turns a request to clone into a new store, and a script
cannot tell the two apart. The option is now `flaggy.StringSlice`, which holds one
element per occurrence: absent → zero, `--remote ""` → one empty, `--remote a
--remote b` → two. The empty value and the repeated option are both refused. The
correction is `d6616e0`; tests assert the error names `--remote` and that the
store directory is not even created.

L5 (2026-12-03, verification): `gofmt -l`, `build`, `vet` and `test ./... -count=1`
clean; the nine init tests green at `-count=20`. End to end with the built binary
in a throwaway `HOME`: `--help` lists `init`, `got init` creates the store and
the repository, a second `got init` reports it and exits 0, `got init --remote`
clones a local repository and leaves `.got/backups/` in the clone's exclude file,
and a non-empty directory is refused with exit 1 and its file intact. `got add`
and `got status` still work against the store `init` created.

L7 (2026-12-03, review disposition): lineage `review-d8ca728720eb92db` (tier
high) reviewed this candidate, raised one CRITICAL finding (`R4-002`, corrected
in `80ab513`) and then could not reach a verdict: the targeted-validator slot
rejected its own current binding twice as `collectBinding is missing or stale`.
The user chose to abandon the lineage (`reason: operator_disposition`, actor
`walter`, committed to the quarantine store), so this slice carries no native
receipt. `R3-002` stays recorded as a follow-up: `hasRepository` accepts only a
`.git` directory, so a worktree store whose `.git` is a file, or an empty
metadata directory, is misread.

L9 (2026-12-03, review disposition): the second lineage, `review-56be56f82e60e7ce`
(tier high, 578 lines), ran the three lenses plus the refuter, raised `R3-001` as
a BLOCKER, accepted the 88-line correction plan and then could not validate it:
the `provider_targeted_validator` slot rejected its own freshly issued binding on
the first submission with `collectBinding is missing or stale for current STATUS`.
The same slot failed the same way on `review-d8ca728720eb92db` after a successful
forecast, so this is a defect of that slot rather than of the candidate.

L10 (2026-12-03, the user's decision: "ejecuta el 3 y despues el 1"): the
non-blocking `R1-002` is fixed in `e689aa9` before publishing. `git clone` now
receives the URL after `--`, so a dash-leading value cannot become an option;
`cloneArguments` is a separate function precisely so that separator has its own
test. `R1-001` (a URL with credentials printed in the messages), `R1-003` (the
`RemoveAll` window), `R3-002` (`.git` as a file) and `R4-002` (a failed `git init`
leaves a partial `.git`) stay as follow-ups. `review-56be56f82e60e7ce` was then
abandoned and this slice published without a native receipt.
