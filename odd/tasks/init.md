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
existe y no hace nada": it reports that it already exists on stdout and changes
nothing — no clone, no `git init`, no file written. The exit code is 0, because
nothing failed; a no-op that scripts can chain.

S5. After a successful clone, `.got/backups/` is added to the clone's
`.git/info/exclude`, the same rule `apply` already writes, so snapshots never
appear as untracked files in a store that tracks its own dotfiles. (Decision
L2: "Sí, excluir .got/backups/ en el clon".)

S6. `--remote` with an empty value is refused instead of cloning nothing:
`got init: \`--remote\` needs a repository URL`, exit 1.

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

## Out of scope

- Applying the clone into `$HOME`: `init` only prepares the store, `apply`
  deploys it. Nothing about `plan`, `backup` or `template` changes.
- An initial commit in a new store: the repository starts empty, so the user
  chooses the first message. `git init` alone creates it, with an unborn branch.
- A `--branch`/`--depth` passthrough to `git clone`. Not requested.

## Tasks

| ID | Spec | Route | Commit |
|---|---|---|---|
| T1 | S1, S2, S3, S4, S6, S7, S8, S9 | parent: `internal/command/init.go`, `internal/command/init_test.go`, `cmd/got/main.go` | — |
| T2 | S10 | parent: `README.md` | — |

Slice boundary: one new command, its tests and the docs that describe it — one
work unit, because the command is the behavior and the docs are the same
behavior seen by a reader.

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

L3 (2026-12-03, inference recorded for review): the "already exists" case exits
0 and writes its notice to stdout, reading "no hace nada" as a successful no-op
rather than a failure. Every other refusal in this document (S6, S7, S9) is a
failure: stderr, exit 1.
