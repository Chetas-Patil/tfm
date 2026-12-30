package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryScope(t *testing.T) {
	home := t.TempDir()
	historyPath := func(file, name string) string {
		t.Helper()
		cmd := exec.Command("/bin/bash")
		if err := configureHistory(cmd, workspace{home: home, file: file}, name); err != nil {
			t.Fatal(err)
		}
		for _, entry := range cmd.Env {
			if path, ok := strings.CutPrefix(entry, "TFM_HISTORY_FILE="); ok {
				return path
			}
		}
		t.Fatal("no private command history")
		return ""
	}
	a := historyPath("/projects/one.tfm", "dev")
	if a != historyPath("/projects/one.tfm", "dev") || a == historyPath("/projects/two.tfm", "dev") || a == historyPath("/projects/one.tfm", "prod") {
		t.Fatal("history must be stable and scoped to a workspace and session")
	}
}

func TestHistoryAcrossRestart(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			f := newFixture(t)
			f.shell = "/bin/" + shell
			if _, err := os.Stat(f.shell); os.IsNotExist(err) {
				t.Skip("shell is not installed")
			}
			// Exercise a user's rc file that normally shares global history.
			rc := "PS1='READY> '\nHISTFILE=$HOME/shared\n"
			if shell == "zsh" {
				rc += "setopt SHARE_HISTORY\n"
			}
			if shell == "bash" {
				rc += "PROMPT_COMMAND='export HOOK=ran'\n"
			}
			if err := os.WriteFile(filepath.Join(f.root, "."+shell+"rc"), []byte(rc), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(f.root, "shared"), []byte("echo OUTSIDE\n"), 0600); err != nil {
				t.Fatal(err)
			}
			stop := f.daemon("")
			for _, name := range []string{"A", "B"} {
				c := f.console("new", "-s", name)
				c.expect("READY> ")
				c.send("mkdir work-" + name + " && cd work-" + name + "\r")
				c.expect("READY> ")
				c.send(" echo SKIP_ME\r")
				c.expect("READY> ")
				c.send("echo marker-" + name + "-$TFM_SESSION\r")
				c.expect("marker-" + name + "-" + name)
				c.expect("READY> ")
				c.send("\x02d")
				c.wait()
			}
			// History should already be on disk, before any shell exit hooks.
			files, err := os.ReadDir(filepath.Join(f.root, "history"))
			if err != nil || len(files) != 2 {
				t.Fatalf("expected two history files: %v %v", files, err)
			}
			for _, file := range files {
				info, err := file.Info()
				if err != nil || info.Mode().Perm() != 0600 {
					t.Errorf("history permissions: %v %v", info, err)
				}
				data, err := os.ReadFile(filepath.Join(f.root, "history", file.Name()))
				if err != nil || strings.Contains(string(data), "marker-A") == strings.Contains(string(data), "marker-B") {
					t.Fatalf("expected one session's commands before restart, got %q, %v", data, err)
				}
			}
			// Kill the daemon without exiting either shell cleanly.
			stop()
			f.daemon("")
			for _, name := range []string{"A", "B"} {
				c := f.console("attach", "-t", name)
				c.expect("READY> ")
				c.send("\x1b[A\r")
				c.expect("marker-" + name + "-" + name)
				c.expect("READY> ")
				c.send("history > check; echo checked-$TFM_SESSION-$HOOK\r")
				expected := "checked-" + name + "-"
				if shell == "bash" {
					expected += "ran"
				}
				c.expect(expected)
				data, err := os.ReadFile(filepath.Join(f.root, "work-"+name, "check"))
				if err != nil {
					t.Fatal(err)
				}
				text := string(data)
				other := "B"
				if name == "B" {
					other = "A"
				}
				if !strings.Contains(text, "mkdir work-"+name) || strings.Contains(text, "work-"+other) ||
					strings.Contains(text, "marker-"+other) || strings.Contains(text, "OUTSIDE") || strings.Contains(text, "SKIP_ME") {
					t.Errorf("unexpected history for %s: %q", name, text)
				}
				c.send("\x02d")
				c.wait()
			}
			data, err := os.ReadFile(filepath.Join(f.root, "shared"))
			if err != nil || string(data) != "echo OUTSIDE\n" {
				t.Errorf("shared history changed: %q, %v", data, err)
			}
		})
	}
}
