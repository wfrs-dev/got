# Debt: CLI surface and the fs package

Three small defects with real user-visible effect, plus the test coverage `internal/fs`
never had. The signature refactor of that package is deliberately not here.

## Specs

S1. `got edit`'s preview appends its truncation marker only when the file was actually
    truncated. Today `errors.Is(err, nil)` is always true, so every text preview claims
    to be truncated.

S2. Errors reach **stderr**, never stdout, so a redirect of the command's report never
    swallows a failure. `got` exits `1` for a failure and `2` for a usage error (an
    unknown or missing subcommand); the fixed `99` disappears. The two fallback
    messages that path prints are **English**, like the rest of the artifacts: the
    ready-made Spanish `Comando %q no encontrado` becomes `command %q not found`, and
    the bare invocation says ``no command given; try `got --help` ``.

S3. `cmd/got` decides that code through one small function a test can call, instead of
    calling `os.Exit` in the middle of `main`.

S4. `internal/fs` gets tests for the behavior it has today: how the home and the store
    directory are resolved per platform and per environment, `Exists` in its three
    outcomes, `Copy`, `Touch`, `PrettyPath`, and the editor name the package chooses.
    Tests run with an isolated `HOME`, `USERPROFILE` and `XDG_DATA_HOME`; nothing touches
    the real home. `Editor`'s process launch itself stays unobserved: it runs a real
    editor, and the choice it makes is what `EditorName` exposes.

S5. `apply`, `restore`, `status` and `diff` keep their current behavior and messages;
    only S2 changes what a caller sees on failure, and `PrettyPath` changes in exactly
    one place: the home directory itself reads `~`, where it used to read `~/.` — a
    path no user should have to see. Everything else `PrettyPath` prints is unchanged.

## Out of scope

- `UserHomeDir()` and `UserAppDir()` returning `""` on failure, and `UserAppDir`
  calling `MkdirAll` as a getter side effect. Fixing either means returning an error,
  which reaches every command through `internal/paths` and the containment code. That
  is its own slice, with its own review.
- Pruning snapshots (the README's "Not there yet").

## Tasks

| ID | Spec | Route | Commit |
|---|---|---|---|
| T1 | S1 | worker: `internal/command/edit.go` | `71c3389` |
| T2 | S2, S3 | worker: `cmd/got/main.go`, `internal/command/commander.go` | `71c3389` |
| T3 | S4 | worker: `internal/fs/fs_test.go` | `9c3a126` |
| T4 | S1 (same file) | parent: `internal/command/edit.go`, cancelled selection | `8cdd66b` |
| T5 | S4, review advisories | parent: `internal/fs`, `commander_test.go`, platform guards | `b93ee8f` |

Slice boundary: four commits, 791 authored lines and most of them tests. T4 is the second
half of the `edit` defect class — cancelling the finder, or an empty store, started the
editor on an empty path — found while reviewing the file for T1. T1 and T2 land
together because both change what the CLI shows on failure, and the fs tests land alone
because they change no code.

Contract change worth naming at delivery: a failure now exits 1 (was 99) and writes to
stderr; a usage error exits 2. `got` with no argument no longer prints flaggy's help on
stdout — it reports `no command given; try `got --help`` on stderr and exits 2. An unknown
subcommand is still caught by flaggy first, which prints its topic list on stdout and
exits 2.

## Log

L1 (2026-12-02, user): "que está pendiente del proyecto?" then "dale con lo que me recomiendas",
after the parent recommended one branch for the point-1 debt: the `edit` marker, the
stderr and exit codes, and the missing `internal/fs` tests.

L2 (2026-12-02, evidence, re-scope): the recommendation had said that package would fit in
one ~400-line slice. Reading the callers showed `UserHomeDir`/`UserAppDir` are called from
`internal/paths` and from every command, so changing their signature reaches the path
containment logic that took two review rounds to settle. That part is moved out to its own
slice and this document keeps only what is small and observable.

L3 (2026-12-02, native review `review-451b331c990f5bd8`, tier medium, **approved** with
authority burned): one BLOCKER was refuted by the refuter — it claimed a real unknown
subcommand now reaches `Run`'s usage error, which `flaggy` prevents by exiting on its own
first — and seven advisories came back non-blocking. T5 closes five of them, all cheap:

- `isolate` set `HOME`, `XDG_DATA_HOME` and `LOCALAPPDATA` but not `USERPROFILE`, which is
  what Windows resolves the home from, so `PrettyPath`'s test could read the real profile.
- `PrettyPath(home)` returned `"~/."` and the test accepted any `~/…`, so the assertion now
  demands exactly `"~"` and the function returns it.
- exact mode assertions are a POSIX notion: Windows reports `0666` for any writable file, so
  the two copy tests guard them by `GOOS`.
- S4 claimed editor coverage `internal/fs` did not have; `EditorName` is now a seam and the
  claim matches what the tests show.
- the `Run` fallback test is named for what it proves, with a comment naming `flaggy`.

Still open and accepted: nothing from this review.
