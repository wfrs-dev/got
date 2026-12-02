# got

`got` keeps your dotfiles in one directory and mirrors them into your home
directory. The store is the copy you edit, review and commit; `$HOME` is where
the files are used. A new machine is one `git clone` and one `got apply` away
from feeling like home.

## Quick path

```bash
go build -o got ./cmd/got

got add .config/nvim/init.lua   # register a file the store does not have yet
got copy .bashrc                # send a home file into the store
got status                      # what would apply do here
got diff                        # the files apply would change
got apply --dry-run             # the plan in detail, without writing
got apply                       # write the store into $HOME
got edit                        # pick a stored file and open $EDITOR
got restore                     # list the snapshots apply has taken
```

## Where things live

| What | Where |
|---|---|
| The store (your dotfiles repository) | Linux `$XDG_DATA_HOME/got`, usually `~/.local/share/got`; macOS `~/Library/Application Support/got`; Windows `%LOCALAPPDATA%\got` |
| The files `apply` writes | your home directory, at the same relative path the entry has in the store |
| Backup snapshots | `<store>/.got/backups/<YYYYMMDD-HHMMSS>-<random>/` |

The store mirrors the home directory positionally: `.config/nvim/init.lua` in the
store becomes `~/.config/nvim/init.lua`. `apply` skips the store's own top-level
`.git` and `.got`, and deploys a nested `.git` like any other entry. `got` also
adds `.got/` to the store's `.git/info/exclude`, so snapshots never show up as
untracked files in a store that tracks its own dotfiles.

Every `<path>` on the command line is relative to the home directory, and `~` is
accepted in either spelling.

## Commands

| Command | What it does |
|---|---|
| `got add <path>` | Creates an empty file in the store so a new dotfile can be written there. Refuses when it already exists, and never touches `$HOME`. |
| `got copy <path>` | Copies a home file or directory into the store. Refuses to replace a store entry that already exists unless `--force` is given. |
| `got edit` | Picks a stored file and opens it with `$EDITOR`. |
| `got apply [--dry-run]` | Writes every store entry into `$HOME`. |
| `got status` | Reports what `apply` would do for every entry, unchanged ones included. Writes nothing. |
| `got diff [--git]` | Reports the files `apply` would change, and can run `git diff` in the store. Writes nothing. |
| `got restore [<snapshot>] [<path>]` | Lists the snapshots, restores one whole, or restores a single file. |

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
| A store entry is binary | Copied byte for byte, announced on one line |

Text entries — UTF-8 without a NUL byte — are rendered as Go templates; the rest
are copied. A template whose execution needs data the tool does not have fails
the whole run instead of writing a placeholder over a live file, while a literal
`<no value>` in your own text is kept. See [doc/templates.md](doc/templates.md)
for the template language itself.

## Backups and restore

`apply` never loses a file quietly. Before it replaces anything, it copies the
current content and mode of every destination it is about to overwrite into a
fresh snapshot under `.got/backups/`, at the same relative path. A run that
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
command does — the snapshot keeps the store's relative layout, so copying a file
back is all it takes.

## Verify it worked

- [ ] `got apply --dry-run` lists what would change and writes nothing.
- [ ] A second `got apply` prints nothing at all, because the files already match.
- [ ] `got restore` lists the snapshot the first apply took.
- [ ] `git -C <store> status` shows no `.got/` entries.

## Not there yet

- Template data: every template is executed with no data, so a placeholder that
  needs a value is an error rather than a silent default.
- Pruning old snapshots: they accumulate, and deleting the directories you do not
  want is the current answer.

## Development

```bash
gofmt -l .
go build ./...
go vet ./...
go test ./... -count=1
```
