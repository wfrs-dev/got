# Pruning snapshots

Snapshots accumulate for ever: `apply` and `restore` take one before every overwrite, and
the only way to reclaim the space is to delete directories by hand. That is the last entry
in the README's "Not there yet".

## Specs

S1. `got prune` removes all but the newest `--keep N` snapshots, `N` defaulting to `10`.
    The newest snapshot is **always** kept, whatever `N` says, because it is the one a
    restore reaches for.

S2. `--dry-run` prints what the command would remove and removes nothing.

S3. Pruning is a command and only a command: no other command prunes, and nothing prunes
    on a schedule or on its own. `apply` and `restore` keep taking snapshots exactly as
    they do today.

S4. Only a directory that looks like a snapshot is ever considered: the name is the stamp
    `got` writes (`YYYYMMDD-HHMMSS-<digits>`), and anything else in the backups root —
    files, symlinks, foreign directory names — is left untouched and reported as ignored.
    A snapshot is never followed through a symbolic link.

S5. Output: one line per snapshot naming the snapshot and what happens to it
    (`removed <name> (<n> file(s))`, or `would remove …` under `--dry-run`), then a summary
    line with how many were removed and how many kept. When there is nothing to prune, one
    line says so and the command succeeds.

S6. Exit codes follow the contract the CLI already has: `0` on success, `1` on failure with
    one line on stderr, and a bad flag stays flaggy's `2`.

S7. The README documents the command next to `restore`, and "Not there yet" loses its
    pruning bullet.

## Out of scope

- Automatic retention, or any pruning inside `apply`/`restore`.
- Pruning by age: the policy chosen is count-based.
- Touching a snapshot's contents: the command removes directories, it does not edit them.

## Tasks

| ID | Spec | Route | Commit |
|---|---|---|---|
| T1 | S1-S6 | worker: `internal/command` (new `prune.go`), `cmd/got/main.go` registration | `a96b21c` |
| T2 | S7 | worker: `README.md` | `a96b21c` |

Slice boundary: one commit, 749 authored lines, most of them the command's tests.

Decisions taken while implementing, recorded because they are visible:

- Only the snapshots a run removes are named individually; the summary carries both counts.
  Printing a `kept` line per snapshot would make "one line when there is nothing to prune"
  false in the common case. Foreign entries always get their `ignored` line, because S4
  requires reporting them.
- `--keep 0` and negative values keep exactly the newest instead of being rejected: S1 says
  the newest is kept whatever N says, and N ≤ 0 asks for the same thing.
- `restore <name>` name validation was left alone; only the listing gained the shared rule.
  Refusing a foreign directory name there is a separate behaviour change.
- ~~Snapshots created in the same second cannot be ordered beyond the random suffix the
  name carries, so the newest stamp wins and removals go in name order.~~ **Wrong, and the
  review caught it.** Two runs inside one second share the stamp and differ only by that
  random suffix, so name order can delete the snapshot a user just took. Age now comes from
  the stamp, a same-stamp group is ordered by modification time, and the name only breaks a
  remaining tie. The tests seed explicit dates, because a loop of snapshots all lands in
  the same second.

## Log

L1 (2026-12-03, user): chose the retention policy for `got`: an explicit `got prune --keep N`
with `--dry-run`, default 10, never automatic, never deleting the most recent snapshot.

L3 (2026-12-03, native review `review-957b27ff2876c35b`, four CRITICAL): two real findings.
The ordering one is the paragraph above: name order is not age order inside a second, and
the command could remove the newest restore point. The other was that `restore`'s listing
started filtering by snapshot name, hiding foreign directories the baseline listed; the
listing is back to what it was, and only pruning applies the name rule before deleting.

L2 (2026-12-03, evidence): `restore.go`'s `listSnapshots` reads the backups root and treats
every directory as a snapshot; `backup.go`'s `newSnapshotRoot` creates the names. This slice
has to keep the first working and tighten the second's assumption, since a directory that is
not a snapshot must never be deleted.
