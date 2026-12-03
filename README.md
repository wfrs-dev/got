# got

`got` keeps your dotfiles in one directory and mirrors them into your home
directory. The store is the copy you edit, review and commit; `$HOME` is where
the files are used. A new machine is one `got init --remote <url>` and one
`got apply` away from feeling like home.

## Quick path

```bash
go build -o got ./cmd/got

got init --remote <url>         # clone your store; plain `got init` starts a new one
got add .config/nvim/init.lua   # register a file the store does not have yet
got copy .bashrc                # send a home file into the store
got status                      # what would apply do here
got diff                        # the files apply would change
got apply --dry-run             # the plan in detail, without writing
got apply                       # write the store into $HOME
got edit                        # pick a stored file and open $EDITOR
got restore                     # list the snapshots apply has taken
got prune --dry-run             # the snapshots pruning would remove, without removing
got prune                       # drop all but the newest 10 snapshots
```

## Where things live

| What | Where |
|---|---|
| The store (your dotfiles repository) | Linux `$XDG_DATA_HOME/got`, usually `~/.local/share/got`; macOS `~/Library/Application Support/got`; Windows `%LOCALAPPDATA%\got` |
| The files `apply` writes | your home directory, at the entry's relative path, minus a `.tmpl` suffix |
| Backup snapshots | `<store>/.got/backups/<YYYYMMDD-HHMMSS>-<random>/` |

The store mirrors the home directory positionally: `.config/nvim/init.lua` in the
store becomes `~/.config/nvim/init.lua`. `apply` skips the store's own top-level
`.git` and `.got`, and deploys a nested `.git` like any other entry. `got` also
adds `.got/backups/` to the store's `.git/info/exclude`, so snapshots never show
up as untracked files in a store that tracks its own dotfiles, while
`.got/template-data.yaml` stays a file you can commit.

Every `<path>` on the command line is relative to the home directory, and `~` is
accepted in either spelling.

## Commands

| Command | What it does |
|---|---|
| `got init [--remote <url>]` | Creates the store: clones `<url>` into it, or starts a new git repository when the option is absent. Refuses a store that already holds a repository, with exit 1, and changes nothing. |
| `got add <path>` | Creates an empty file in the store so a new dotfile can be written there. Refuses when it already exists, and never touches `$HOME`. |
| `got copy <path>` | Copies a home file or directory into the store. Refuses to replace a store entry that already exists unless `--force` is given. |
| `got edit` | Picks a stored file and opens it with `$EDITOR`. |
| `got apply [--dry-run]` | Writes every store entry into `$HOME`. |
| `got status` | Reports what `apply` would do for every entry, unchanged ones included. Writes nothing. |
| `got diff [--git]` | Reports the files `apply` would change, and can run `git diff` in the store. Writes nothing. |
| `got restore [<snapshot>] [<path>]` | Lists the snapshots, restores one whole, or restores a single file. |
| `got prune [--keep N] [--dry-run]` | Removes all but the newest `N` backup snapshots, `10` by default; the newest one is always kept. |

`got init` creates the store where the repository lives. With `--remote <url>` it
clones that repository; without it, it starts a new one to add the configurations
you need. It never overwrites: a store that already holds a repository is refused
with exit 1 and left alone, and a directory that holds files is not cloned into —
plain `got init` adds the repository to that directory instead, keeping what is
there.

`status` answers "what would `apply` do here" and includes the entries that already
match, so a store you just applied reads back as unchanged. `diff` answers the
narrower "what would change" and names the store entry each destination comes
from. Neither writes anything, so either is safe to ask before deciding.

The `diff` report is a per-file summary, not content. For content there are two
sources, and they answer different questions: `git diff` in the store shows the
store's own uncommitted edits, which `got diff --git` runs for you, while
`apply --dry-run` shows the plan the store would turn into.

## How apply decides

`apply` builds the whole plan before writing anything, so a run either does what
it reported or leaves the home directory as it was.

| Situation | Result |
|---|---|
| The file does not exist in `$HOME` | Created, with the store file's mode |
| The file exists with different content | Replaced, keeping the mode it already had, so a private `0600` config never widens |
| The file exists with the same content | Left alone: not rewritten, modification time preserved |
| One entry cannot be prepared | Nothing is written at all |
| The destination is a symbolic link | The link stays, and its target receives the content, so a `~/.bashrc -> ~/dotfiles/bashrc` layout keeps working |
| The store file's name ends in `.tmpl` | Rendered as a Go template, and written to the destination without that suffix |
| Any other store file | Copied byte for byte and announced on one line, `{{` in its content included |

The name decides, not the content: earlier releases sniffed the bytes and
rendered UTF-8 text as a template, and that is no longer how it works. A store
that relied on it has to rename its templates to `*.tmpl`; nothing is migrated
for you.

A template whose execution needs a value that is not there fails the whole run
instead of writing a placeholder over a live file, while a literal `<no value>`
in your own text is kept. `status` and `diff` name the store entry next to the
path it writes, so `.bashrc.tmpl` stays visible: `status` shows
`create  ~/.bashrc  <- .bashrc.tmpl`. See
[doc/templates.md](doc/templates.md) for the template language itself.

## Templates

A store file ending in `.tmpl` is rendered as a Go template, and its destination
drops that suffix: `.bashrc.tmpl` writes `~/.bashrc`, and
`.config/foo/bar.conf.tmpl` writes `~/.config/foo/bar.conf`. Every other store
file is copied as it is.

The values a template reads come from `.got/template-data.yaml` in the store, a
YAML file you keep by hand. It is never deployed, because `apply` skips `.got`.
Only `.got/backups/` is kept out of the store's git, so you commit
`.got/template-data.yaml` with the rest of the store like any other file.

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

A top level key is a field, and a nested map is read with a dot. Without a data
file, a template that asks for a value that is not there fails the run before the
first write. Two entries that would write the same destination, such as
`.bashrc` and `.bashrc.tmpl`, are refused up front, naming both; so is a template
whose destination a nested entry needs as a directory, and, on Windows and on the
macOS default where a path is compared without case, two destinations that differ
only by case, because there they are one file. `status`, `diff`
and `apply` build the same plan, so all three refuse the same stores. See
[doc/templates.md](doc/templates.md).

## Backups and restore

`apply` never loses a file quietly. Before it replaces anything, it copies the
current content and mode of every destination it is about to overwrite into a
fresh snapshot under `.got/backups/`, at the destination's relative path. A run that
overwrites nothing takes no snapshot, one line names the snapshot directory, and
a snapshot that cannot be taken stops the run before the first write.

```bash
got restore                                 # list snapshots with their file counts
got restore 20261201-105811-283989857       # put every file of that snapshot back
got restore 20261201-105811-283989857 .bashrc   # put one file back
```

A restore is an overwrite too, so it snapshots what it is about to replace and
stops if it cannot: a restore that turned out to be the wrong one is recoverable
the same way. Modes come from the snapshot, because the snapshot is the only
record of what the mode used to be. Restoring by hand works as well as the
command does — the snapshot keeps the home directory's layout, so copying a file
back is all it takes.

Snapshots accumulate, so `prune` drops the old ones:

```bash
got prune --dry-run                # what it would remove, and nothing else
got prune                          # keep the newest 10
got prune --keep 3                 # keep the newest 3
```

Pruning is yours to ask for: nothing prunes on its own, and `apply` and `restore`
keep taking snapshots exactly as before. The newest snapshot is always kept,
whatever `--keep` says, because it is the one a restore reaches for. Only a
directory named the way `got` names a snapshot is considered; anything else in
`.got/backups/` is reported as ignored and left untouched, and a snapshot is
never reached through a symbolic link. Every snapshot the run removes is named
on its own line with the number of files it held, then one line counts what was
removed and what was kept.

## Verify it worked

- [ ] `got apply --dry-run` lists what would change and writes nothing.
- [ ] A second `got apply` prints nothing at all, because the files already match.
- [ ] `got restore` lists the snapshot the first apply took.
- [ ] `got prune --dry-run` names the snapshots it would drop and removes none.
- [ ] `git -C <store> status` shows no `.got/backups/` entries; an untracked
      `.got/template-data.yaml` is the data file you keep, so it is expected to
      show until you commit it.

## Development

```bash
gofmt -l .
go build ./...
go vet ./...
go test ./... -count=1
```
