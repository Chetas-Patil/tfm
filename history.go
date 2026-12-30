package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"golang.org/x/sys/unix"
)

// Let the shell decide which complete commands belong in its history.
// Never infer commands from raw keystrokes, program output, or PTY echo.
func configureHistory(cmd *exec.Cmd, ws workspace, name string) error {
	shell := filepath.Base(cmd.Path)
	if shell != "bash" && shell != "zsh" {
		return nil
	}
	key := sha256.Sum256([]byte(ws.file + "\x00" + name))
	dir := filepath.Join(ws.home, "history")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, fmt.Sprintf("%x.%s", key[:16], shell))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	cmd.Env = append(cmd.Env, "TFM_HISTORY_FILE="+path)
	// Apple Terminal's startup hooks otherwise share the parent window's
	// history across all the PTYs that inherit its TERM_SESSION_ID.
	if runtime.GOOS == "darwin" {
		cmd.Env = append(cmd.Env, "SHELL_SESSIONS_DISABLE=1")
	}

	// The shims are constant shell source. Paths and names never become
	// executable code. Atomic replacement permits simultaneous shell starts.
	initDir := filepath.Join(ws.home, "shell-init")
	if err := os.MkdirAll(initDir, 0700); err != nil {
		return err
	}
	if shell == "bash" {
		rc := filepath.Join(initDir, "bashrc")
		if err := writeInit(rc, bashRC); err != nil {
			return err
		}
		cmd.Args = append(cmd.Args, "--rcfile", rc)
		return nil
	}
	if err := writeInit(filepath.Join(initDir, ".zshenv"), zshEnv); err != nil {
		return err
	}
	if err := writeInit(filepath.Join(initDir, ".zshrc"), zshRC); err != nil {
		return err
	}
	cmd.Env = append(cmd.Env, "TFM_ORIGINAL_ZDOTDIR="+os.Getenv("ZDOTDIR"), "ZDOTDIR="+initDir)
	return nil
}

func writeInit(path, content string) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == content {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".init-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(content)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

const bashRC = `
HISTFILE="$TFM_HISTORY_FILE"
if [[ -r "$HOME/.bashrc" ]]; then source "$HOME/.bashrc"; fi
HISTFILE="$TFM_HISTORY_FILE"
HISTCONTROL="${HISTCONTROL:+$HISTCONTROL:}ignorespace"
# macOS Bash 3.2 can leave history -a unwritten until the shell exits.
# This file belongs to one shell, so rewriting its bounded list is safe.
_tfm_history_hook='builtin history -a'
if (( BASH_VERSINFO[0] < 4 )); then
    shopt -u histappend
    _tfm_history_hook='builtin history -w'
fi
# Preserve scalar prompt hooks (including macOS Bash 3) and Bash 5 arrays.
case "$(declare -p PROMPT_COMMAND 2>/dev/null)" in
    "declare -a "*) PROMPT_COMMAND+=("$_tfm_history_hook") ;;
    *) PROMPT_COMMAND="${PROMPT_COMMAND:+$PROMPT_COMMAND$'\n'}$_tfm_history_hook" ;;
esac
unset _tfm_history_hook
`

const zshEnv = `
typeset -g _tfm_init_dir="$ZDOTDIR"
if [[ -n "$TFM_ORIGINAL_ZDOTDIR" ]]; then
    export ZDOTDIR="$TFM_ORIGINAL_ZDOTDIR"
else
    unset ZDOTDIR
fi
unset TFM_ORIGINAL_ZDOTDIR
if [[ -r "${ZDOTDIR:-$HOME}/.zshenv" ]]; then source "${ZDOTDIR:-$HOME}/.zshenv"; fi
typeset -g _tfm_user_dir="${ZDOTDIR-}"
export ZDOTDIR="$_tfm_init_dir"
unset _tfm_init_dir
`

const zshRC = `
if [[ -n "$_tfm_user_dir" ]]; then
    export ZDOTDIR="$_tfm_user_dir"
else
    unset ZDOTDIR
fi
unset _tfm_user_dir
HISTFILE="$TFM_HISTORY_FILE"
HISTSIZE=10000
SAVEHIST=10000
if [[ -r "${ZDOTDIR:-$HOME}/.zshrc" ]]; then source "${ZDOTDIR:-$HOME}/.zshrc"; fi
HISTFILE="$TFM_HISTORY_FILE"
unsetopt SHARE_HISTORY INC_APPEND_HISTORY_TIME
setopt INC_APPEND_HISTORY HIST_IGNORE_SPACE
`
