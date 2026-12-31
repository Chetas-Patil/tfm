![tfm — terminal multiplexer. Create dev and prod sessions, save, reopen and switch between them.](docs/tfm.svg)

**tfm** keeps your terminal sessions separate. Leave a build running in `dev`, switch to `prod`, and come back to the same shell.

## Install

With [Homebrew](https://brew.sh/) on **macOS or Linux**, run the following commands. No Go installation is needed.

```sh
brew install chetas-patil/tap/tfm
tfm --version
```

To update, run `brew update && brew upgrade chetas-patil/tap/tfm`.

<details>
<summary>Install with Go instead</summary>

Install [Go 1.25 or newer](https://go.dev/dl/), then paste these three lines into your terminal.

```sh
export PATH="$HOME/.local/bin:$PATH"
GOBIN="$HOME/.local/bin" go install github.com/Chetas-Patil/tfm@latest
tfm help
```

If you see the command list, you’re ready. To keep `tfm` available in new terminals, add the first line once to `~/.zshrc` (zsh) or `~/.bashrc` (Bash).

</details>

## Try two sessions

1. Run `tfm new -s dev` and change to your project folder.
2. Press <kbd>Ctrl</kbd> + <kbd>B</kbd>, release, then press <kbd>c</kbd>. Type `prod` and press Enter.
3. Press **Ctrl+B then w** to switch back to `dev`. Use the arrow keys and Enter.
4. Press **Ctrl+B then d** to save both sessions and detach.
5. Run `tfm open` to reopen them, or `tfm attach -t prod` to go straight to `prod`.

**After a restart**, tfm opens fresh shells in the saved folders. In Bash and zsh, press ↑ or type `history` to recall each session’s own commands. Running jobs survive detaching, but end on reboot.

## Shortcuts

Press **Ctrl+B**, release, then press a key.

| Key | Action |
| --- | --- |
| `c` | Create a session |
| `w` | Pick a session. Press `/` to search |
| `n` / `p` | Switch to the next or previous session |
| `s` | Save all sessions and keep working |
| `d` | Save and detach |

[Build from source](docs/guide.md#build-from-source) · [Workspace files](docs/guide.md#workspace-files) · [All commands](docs/guide.md#commands) · [Troubleshooting](docs/guide.md#troubleshooting)
