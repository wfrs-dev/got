# Review advisories: make the small ones true

Eight non-blocking advisories accumulated over the reviews of #15, #16 and #18. None is a
defect a user hits today; all are places where the code says something slightly untrue.

## Specs

S1. `countByAction` names `ActionIdentical` explicitly instead of letting a `default`
    count anything else as identical. A plan holding an action the counter does not know
    is an invariant violation and says so loudly; it never silently becomes "identical".

S2. `diff --git` resolves the store **once** per invocation. The resolved store travels
    from the report builder to the git call instead of being resolved a second time.

S3. `BuildPlan` stops being exported. `BuildStorePlan` is the only entry point, so no
    future command can build a plan that skips the store's data file.

S4. The test that pins the non-git-store explanation runs everywhere: that path fails
    before any git process starts, so requiring git to run it is wrong.

S5. A message names what the user can act on:
    - the repository-side symlink escape names the store entry, not only absolute paths;
    - an unreadable repository file names the store entry, not the absolute path it was
      read from;
    - `apply`'s unreadable destination says what could not be read — the destination —
      instead of implying the repository side.

S6. A wrapped error names the file once. `Plan.Apply`'s wrappers stop repeating the same
    name in one sentence.

S7. In a working environment nothing a user sees changes except those messages: every
    report stays byte-identical, and every existing test keeps passing.

## Out of scope

- Snapshot pruning, and any new feature.

## Tasks

| ID | Spec | Route | Commit |
|---|---|---|---|
| T1 | S1, S2, S3 | worker: `internal/command` | `38a24c2` |
| T2 | S4 | worker: `internal/command` tests | `38a24c2` |
| T3 | S5, S6 | worker: `internal/command`, `internal/paths` | `38a24c2` |
| T4 | S7 | worker: differential check | `38a24c2` |

Slice boundary: one commit, 464 authored lines. The message rewrite is one change in
`pathless` plus its call sites, so it does not split further without leaving call sites
saying two things at once.

Decisions taken while implementing, recorded because they are visible:

- `pathless` replaces the wrapped `os` error with `<op>: <cause>`, so an unreadable
  template now says `open: permission denied` and no longer repeats `can't read template`.
  That is the price of one path per sentence, and the cause stays wrapped for `errors.Is`.
- The symlink-escape message names the tree-relative entry and still names the absolute
  target: the target is the point of the message.
- `internal/fs.Copy`'s own errors were left alone (out of this slice); the command layer
  simply stops adding the entry name on top of them.
- Unreachable-by-fault-injection sites (the stat branch, `readlink`, the "outside the home
  directory" message) got the same treatment without a test of their own; S2 and S3 have no
  injection seam and are verified structurally plus by the differential.

## Log

L1 (2026-12-03, user): "continua con lo que falta", after the parent listed the remaining
advisories as a short, low-risk slice now that `internal/fs` resolves with errors.

L2 (2026-12-03, evidence): the advisories come from the native reviews of #15 (`R2-001`
count, `R2-003` double resolution, `R3-002` git-dependent test), #16 (`R2-002` repeated
exclude spellings, `R2-003` exported `BuildPlan`) and the P02 set (symlink escape message,
leaked absolute path, `apply`'s "can't read" about the destination, doubled file name). The
exclude-spelling one (`replaceExcludeRule` duplicating `hasExcludeRule`) is folded into S5's
spirit and handled with it.
