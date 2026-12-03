# Store resolution: report what failed instead of returning an empty path

`fs.UserHomeDir()` and `fs.UserAppDir()` answer with `""` when the environment does not
say where the home or the store is, and `UserAppDir` creates the directory as a side
effect of being asked. Every command inherits both: some check `appDir == ""` by hand,
the rest carry the empty string into a path.

## Specs

S1. `fs.UserHomeDir()` returns `(string, error)` and `fs.UserAppDir()` returns
    `(string, error)`. Neither returns an empty string with a nil error, and neither
    creates anything: resolving a path must not write to disk.

S2. A resolution failure names what was missing and where it looked: the environment
    variable per platform (`HOME`, `USERPROFILE`, `LOCALAPPDATA`, `XDG_DATA_HOME`) and
    the OS error when one occurred, so a user can fix it without reading the source.

S3. Creating the store directory becomes an explicit step, `fs.EnsureStore() error`,
    called by the command that needs it. It keeps today's mode (`0755`) and today's
    behavior: `apply`, `add`, `copy`, `edit`, `restore`, `status` and `diff` all create
    the store when it is missing, exactly as the getter did.

S4. `internal/paths` propagates the failure: `ResolveHome`, `ResolveRepo`,
    `ResolveHomeInput`, `ResolveRepoInput` and `ResolveInput` return the resolution
    error rather than resolving against an empty root. Every existing containment rule
    — lexical, real-path, `ErrNotRelative`, `ErrRepoMetadata`, `~foo` — is unchanged.

S5. In a working environment nothing a user sees changes: same reports, same messages,
    same exit codes, same files written. The only new output is what an unresolvable
    environment prints.

S6. `main` reports that failure once, on stderr, with exit 1 — the code PR #18 already
    established for a failure — instead of letting a command build a path from `""`.

## Out of scope

- Pruning snapshots.
- Any change to the plan, the templates or the backup layout.
- Caching the resolution: it stays a call, not a package variable.

## Tasks

| ID | Spec | Route | Commit |
|---|---|---|---|
| T1 | S1, S2, S3 | worker: `internal/fs` | `2d54195` |
| T2 | S4 | worker: `internal/paths` | `2d54195` |
| T3 | S5, S6 | worker: `internal/command` (`store.go`), `cmd/got` tests | `2d54195` |
| T4 | tests | worker: `internal/fs`, `internal/paths`, `internal/command` tests | `2d54195` |

Slice boundary: one commit, 765 authored lines. The signature change is atomic —
`internal/fs` and `internal/paths` and the nineteen call sites have to move together or the
module does not compile — so there is no smaller honest slice, and the review gets one
candidate.

Decisions taken while implementing, recorded because they are visible:

- `main` gained no code. The failure already arrives as an error at the `exitCode` seam, so
  a second print would have been the second error format S6 forbids.
- The store is now created *before* the path inside it is resolved, because the real-path
  containment check needs the root to exist.
- `IsRepoMetadata` answers `false` when the store cannot be resolved: a predicate cannot
  carry an error, and every command meets the store error first.
- Flag help goes through `homeForHelp()`, which prints the empty string of an unresolvable
  home exactly as before, so `--help` never fails.

## Log

L1 (2026-12-03, user): "con que me recomiendas continuar?" then choosing to merge PR #18 and
start this refactor, after the parent recommended it as the largest real defect left: an
unresolvable environment silently becomes an empty path, and a getter writes to disk.

L2 (2026-12-03, scope decision): the store is created by every command that resolves it,
exactly as today, but through an explicit call, so this slice changes where the effect
lives and not what it does. Reports in a working environment must stay byte-identical —
that is what S5 buys, and what the differential check will prove.
