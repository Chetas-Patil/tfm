# tfm guide

[Quick install](../README.md#install) · [Command history](#command-history) · [Shortcuts](#shortcuts) · [Workspaces](#workspace-files) · [Commands](#commands) · [Troubleshooting](#troubleshooting)

## Install with Homebrew

On macOS or Linux with [Homebrew](https://brew.sh/), install the prebuilt binary from [the tfm tap](https://github.com/Chetas-Patil/homebrew-tap).

```sh
brew install chetas-patil/tap/tfm
tfm --version
tfm new -s dev
```

The tap supplies binaries for Apple Silicon and Intel Macs, and for Linux on ARM64 and x86-64. You can also download archives and `checksums.txt` from [GitHub Releases](https://github.com/Chetas-Patil/tfm/releases/latest).

| Task | Command |
| --- | --- |
| Update | `brew update && brew upgrade chetas-patil/tap/tfm` |
| Check the installation | `brew test chetas-patil/tap/tfm` |
| Uninstall | `brew uninstall chetas-patil/tap/tfm` |

Uninstalling leaves your workspaces and history in place. If you previously installed with Go, use `type -a tfm` to check which copy runs first. To use the Homebrew copy directly, run `"$(brew --prefix)/bin/tfm" --version`.

## Build from source

You need [Go 1.25 or newer](https://go.dev/dl/) to build tfm. Use a UTF-8 terminal with ANSI colors. Directory tracking uses the system `/usr/sbin/lsof` on macOS and `/proc` on Linux.

```sh
git clone https://github.com/Chetas-Patil/tfm.git
cd tfm
./install.sh
export PATH="$HOME/.local/bin:$PATH"
tfm help
```

The commands above require Git and Make. The installer writes to `~/.local/bin`. Add the `export` line to your shell profile if that directory isn't already on your path. For a different location, run `PREFIX=/your/prefix ./install.sh`. To try it without installing, run `go build -o tfm .` and use `./tfm`.

## First workspace

![Session picker showing dev and prod](session-picker.svg)

1. Start your development shell with `tfm new -s dev`. Change to your project directory.
2. Press <kbd>Ctrl</kbd>+<kbd>B</kbd>, release both keys, then press <kbd>c</kbd>. Type `prod` and press Enter. The new shell starts in the current folder. Change to your deployment folder.
3. Press **Ctrl+B then s**. The status line confirms the save. Both directories and the currently selected session are recorded.
4. Press **Ctrl+B then w** and select `dev`. Your original shell is still there.
5. Press **Ctrl+B then d** to save the latest folders and detach. Run `tfm open` from an ordinary terminal to return to the saved selection, or `tfm` to choose a session.

Prefer two terminal windows? Run `tfm new -s dev` in one and `tfm new -s prod` in the other. Either client can save the whole workspace. To create both in the background from one prompt, use the following commands.

```sh
tfm new -d -s dev
tfm new -d -s prod
tfm save
tfm ls
tfm attach -t dev
```

### What survives?

| What you do | What you get back |
| --- | --- |
| Switch, detach, or close your terminal window | The same live shell, jobs, environment and up to 512 KiB of recent terminal output per session while the daemon stays running. |
| Save, restart your computer, then run `tfm open` | A fresh shell per saved session, each in its saved directory. The last saved selection opens first. Use ↑ or `history` in Bash and zsh to recall commands. |
| Type `exit` or run `tfm kill -t dev` | That live shell ends. A previously saved entry remains available until you save again. |
| Save after ending a shell | The new snapshot omits the ended shell. A saved folder that failed to mount during restore is retained. |

**Save changes in your editor separately.** A workspace file contains names, directories and the active selection. A fresh start runs normal shell startup files. Jobs, environment changes, terminal output and unsaved editor buffers do not survive a reboot. tfm never reruns your commands automatically.

## Command history

Try this in Bash or zsh. Each shell uses its own history, even if your usual shell configuration shares a history file.

1. Run `tfm new -s A`, then `mkdir project-a && cd project-a`. Wait for the next prompt and press **Ctrl+B then d**.
2. Run `tfm new -s B`, then `mkdir project-b && cd project-b`. Detach the same way.
3. After a restart, run `tfm attach -t A`. Use ↑ to recall A’s last command without executing it. Press Ctrl+C to clear the line, then type `history` to browse A’s commands.
4. Switch with **Ctrl+B then w**, or detach and run `tfm attach -t B`. B starts in `project-b` with its own history.

tfm records a session’s name and starting folder when you create it. **Ctrl+B then s** updates the folders and selection without leaving. **Ctrl+B then d** also saves before detaching. Simply closing a window can leave a live job running, but use one of those shortcuts to capture your latest `cd` before rebooting.

### Where commands go

- Bash saves history at each prompt. zsh saves commands incrementally. tfm loads the user’s normal interactive shell configuration through startup files in `~/.tfm/shell-init/`. It leaves your dotfiles unchanged. Other shells keep their own history behavior.
- History lives in owner-only files under `~/.tfm/history/`, keyed by workspace path, session name and shell. Run `echo "$TFM_HISTORY_FILE"` inside a Bash or zsh session to locate its file. Changing the workspace path or shell starts a different history. Exporting a workspace does not copy your commands.
- Reusing a name in the same workspace reuses that history, even after `tfm kill`. To discard a history, note its file path, exit that shell and remove only that file.
- **Command lines can contain secrets.** Avoid putting credentials in commands. A leading space excludes a line from the built-in Bash and zsh history configured by tfm. Shell plugins may maintain separate logs. tfm uses the shell’s history facility and never saves a raw keystroke log.

## Shortcuts

Inside a shell, press **Ctrl+B**, release, then press the indicated key.

| Key | Action |
| --- | --- |
| **s** | Save every live session to the current workspace |
| **w** | Open the session picker |
| **c** | Name a new shell in the current shell's directory |
| **n** / **p** | Move to the next / previous session in alphabetical order |
| **d** | Save all sessions, detach and leave the shell running |
| **Ctrl+B** | Send a literal Ctrl+B to the active program |

In the picker, use ↑/↓ or `j`/`k` and Enter. Press `1`–`9` for direct access. Press `/` to search by name, directory or row number. Use `c` to create, `s` to save, and Esc to cancel or return. A **saved** badge means the session's current directory matches the recorded one. Save again after a `cd` to update it.

## Workspace files

The default workspace lives at `~/.tfm/sessions.json`. You can also keep a separate file for each project. Start in any existing folder.

```sh
tfm -f api.tfm new -d -s dev
tfm -f api.tfm new -d -s prod
tfm -f api.tfm save
tfm api.tfm
```

`tfm api.tfm` is short for `tfm open api.tfm`. Both start every missing shell and reuse any live shells for that file. You see one shell at a time in your terminal. Press **Ctrl+B then w** for the others. Opening a new path gives you an empty picker. Creating the first session or saving creates the file.

- **Keep projects separate.** Each absolute file path selects its own daemon. Two files can both contain a session named `dev`. Use `tfm -f api.tfm ls` from outside the workspace. Inside a shell, `tfm ls` and `tfm save` target its current file automatically.
- **Make a copy.** Run `tfm save friday.tfm` for a new independent snapshot. This leaves you in your original workspace and refuses to overwrite an existing export. Open the copy with `tfm friday.tfm` to work there.
- **Remove a saved shell.** From an ordinary prompt, run `tfm kill -t prod` and then `tfm save` before reopening. Add the same `-f FILE` to both commands when working with a named file.

<details>
<summary>File format and storage</summary>

```json
[
  { "name": "dev", "dir": "/Users/alex/src/dev" },
  { "name": "prod", "dir": "/Users/alex/deploy", "active": true }
]
```

The format remains compatible with the original array of name/directory pairs. Use unique names, absolute paths and at most one active entry. Only open trusted files. Directory names may reveal private project information, and your shell's own startup hooks can react to the working directory.

tfm writes a temporary file with mode `0600`, syncs it, and renames it over the workspace. Keep personal `.tfm` files out of source control. Files use absolute paths, so check directory names before moving a workspace between machines.

</details>

## Commands

| Command | Purpose |
| --- | --- |
| `tfm` | Restore the default or inherited workspace and show the picker |
| `tfm new -s NAME [-c DIR] [-d]` | Start in the caller's directory or `DIR`. Use `-d` to start detached. Inside tfm, new shells start detached to avoid nested clients. |
| `tfm attach -t NAME` | Join a running shell, or restart a saved one |
| `tfm ls` | Show states, attached client counts, saved flags and directories |
| `tfm save [FILE]` | Update the current snapshot or export a new file |
| `tfm open [FILE]` | Reopen a workspace and select the saved shell |
| `tfm kill -t NAME` | Terminate a live shell for every attached client |
| `tfm daemon` | Run the local server in the foreground for troubleshooting |
| `tfm help` | Show the compact command reference |
| `tfm --version` | Print the installed version without starting a daemon |

`new`, `attach` and `kill` also accept a positional name. Put `-f FILE` **before** the command. For example, `tfm -f api.tfm attach dev` joins the `dev` shell for that file.

## How it works

```mermaid
flowchart LR
    A["Terminal A"] <-->|Unix socket| D["Workspace daemon"]
    B["Terminal B"] <-->|Unix socket| D
    D <--> P["PTY · dev"]
    D <--> Q["PTY · prod"]
    P <--> S["Shell + jobs"]
    Q <--> T["Shell + jobs"]
    D <-->|Save and restore| W[("Workspace file")]
```

- The first client starts a background server for the workspace. A file lock prevents competing starts. Local sockets live under the private `~/.tfm` directory. Set `TFM_HOME` to an alternate private directory to isolate test sessions.
- Each session gets its own pseudo-terminal and shell, using the daemon's `$SHELL` or `/bin/sh`. Shells inherit `TFM_SESSION` and `TFM_WORKSPACE` for prompts and scripts.
- Clients send a JSON request, then exchange terminal bytes on the same socket. Each viewer has a bounded output queue. A stalled viewer disconnects without pausing the others.
- Multiple clients attached to one shell share input and output. The latest attach or resize sets its dimensions. The client reserves one row for shortcuts.
- tfm focuses on named shells and saved workspaces. It does not split the display into panes or emulate a full terminal. Reattaching replays recent output, so some full-screen programs may need a redraw.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| A shell is marked `unavailable` | Reconnect the volume or restore the directory, then run `tfm open`. Use `tfm ls` to see the exact failing path. |
| The new directory was not restored | Wait for the shell to finish `cd`, then save again. The directory belongs to the shell itself. A foreground program can have a different directory. |
| A file appears empty | Check the full path and `tfm -f FILE ls`. An exported copy has an independent set of shells. |
| An older daemon is running | Save your work with the previous version and end its sessions before stopping that daemon. The original `sessions.json` can be read by this version. |
| A workspace cannot be read | Check the JSON array, absolute directories and unique names. Keep a backup before editing it. |
| The socket path is too long | Set `TFM_HOME` to a shorter directory you own with permissions `0700`. Use the same value in all clients. |

## Development

```sh
make build
go vet ./...
make test             # go test -race ./...
golangci-lint run     # v2, see .golangci.yml
```

CI builds and runs the race-enabled suite on macOS and Linux. The integration tests launch real shell processes, drive keyboard shortcuts through pseudo-terminals and restart isolated daemons. They exercise session isolation, command recall after restart, directory recovery, file export, simultaneous clients, resize, shell exit and missing folders. The tests use temporary homes and never attach to your personal workspace.

| Source | Responsibility |
| --- | --- |
| `main.go`, `client.go` | Command parsing, daemon startup and socket requests |
| `terminal.go`, `picker.go` | Raw keyboard input, status line, search and navigation |
| `server.go`, `session.go` | Session lifecycle, PTY streaming, scrollback and client queues |
| `workspace.go`, `cwd.go` | Workspace validation, atomic writes and directory lookup |
| `history.go` | Per-session Bash and zsh history and startup files |

### Build release packages

Run `python3 scripts/package.py v0.1.0` from a clean checkout, substituting the intended release tag. This builds four archives, `checksums.txt` and `tfm.rb` in `dist/<tag>/`. The script only creates local files.

Verify the checksums and test the native binary. Publish the four archives and checksum file on the matching GitHub release, then copy the generated formula to `Formula/tfm.rb` in the tap. Verify the public installation with `brew test chetas-patil/tap/tfm`.
