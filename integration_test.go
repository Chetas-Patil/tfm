package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// Exercise the actual CLI with the test binary's race instrumentation.
// Keep all subprocesses away from real workspaces and shell dotfiles.
func TestMain(m *testing.M) {
	if os.Getenv("TFM_TEST_CLI") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fixture struct {
	t                   *testing.T
	root, binary, shell string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	// Keep socket paths below the macOS limit of 104 bytes.
	dir, err := os.MkdirTemp("/tmp", "tfm-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TFM_HOME", root)
	return &fixture{t, root, binary, "/bin/sh"}
}

func (f *fixture) cmd(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(f.t.Context(), f.binary, args...)
	cmd.Dir = f.root
	cmd.Env = []string{"TFM_TEST_CLI=1", "TFM_HOME=" + f.root, "HOME=" + f.root,
		"PATH=/usr/bin:/bin", "TERM=xterm-256color", "PS1=TEST> ", "SHELL=" + f.shell,
		"GORACE=atexit_sleep_ms=0 halt_on_error=1"}
	return cmd
}

func TestVersionWithoutDaemon(t *testing.T) {
	f := newFixture(t)
	for _, arg := range []string{"--version", "version", "-v"} {
		if got := f.run(arg); got != "tfm "+buildVersion()+"\n" {
			t.Fatalf("tfm %s: unexpected output %q", arg, got)
		}
	}
	files, err := os.ReadDir(f.root)
	if err != nil || len(files) != 0 {
		t.Fatalf("version must leave the workspace untouched: %v %v", files, err)
	}
}

func (f *fixture) daemon(path string) func() {
	f.t.Helper()
	ws, err := resolveWorkspace(path)
	if err != nil {
		f.t.Fatal(err)
	}
	cmd := f.cmd("-f", ws.file, "daemon")
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		f.t.Fatal(err)
	}
	stop := func() {
		if cmd.ProcessState != nil {
			return
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if log.Len() > 0 {
			f.t.Errorf("daemon: %s", log.String())
		}
	}
	f.t.Cleanup(stop)
	until := time.Now().Add(8 * time.Second)
	for time.Now().Before(until) {
		if conn, err := net.Dial("unix", ws.socket); err == nil {
			_ = conn.Close()
			return stop
		}
		time.Sleep(15 * time.Millisecond)
	}
	f.t.Fatal("daemon did not start")
	return nil
}

func (f *fixture) run(args ...string) string {
	f.t.Helper()
	cmd := f.cmd(args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("tfm %q: %v: %s", args, err, out)
	}
	return string(out)
}

type console struct {
	t       *testing.T
	cmd     *exec.Cmd
	tty     *os.File
	out     chan string
	pending string
}

func (f *fixture) console(args ...string) *console {
	f.t.Helper()
	cmd := f.cmd(args...)
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 96})
	if err != nil {
		f.t.Fatal(err)
	}
	c := &console{t: f.t, cmd: cmd, tty: tty, out: make(chan string, 32)}
	f.t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		_ = tty.Close()
	})
	ctx := f.t.Context()
	go func() {
		defer close(c.out)
		buf := make([]byte, 16384)
		for {
			n, err := tty.Read(buf)
			if n > 0 {
				select {
				case c.out <- string(buf[:n]):
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return c
}

func (c *console) send(keys string) {
	c.t.Helper()
	if _, err := io.WriteString(c.tty, keys); err != nil {
		c.t.Fatal(err)
	}
}

func (c *console) expect(text string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 8*time.Second)
	defer cancel()
	for {
		if _, tail, ok := strings.Cut(c.pending, text); ok {
			c.pending = tail
			return
		}
		select {
		case data, ok := <-c.out:
			if !ok {
				c.t.Fatalf("closed waiting for %q; received %q", text, c.pending)
			}
			c.pending += data
		case <-ctx.Done():
			c.t.Fatalf("timeout waiting for %q; received %q", text, c.pending)
		}
	}
}

func (c *console) wait() {
	c.t.Helper()
	c.expect("\x1b[?1049l")
	if err := c.cmd.Wait(); err != nil {
		c.t.Fatal(err)
	}
}

func TestSaveSwitchAndReopen(t *testing.T) {
	f := newFixture(t)
	stop := f.daemon("")
	devDir := filepath.Join(f.root, "dev folder")
	if err := os.Mkdir(devDir, 0700); err != nil {
		t.Fatal(err)
	}
	c := f.console("new", "-s", "dev")
	c.expect("TEST> ")
	c.send("cd 'dev folder'; export MARK=kept; pwd\r")
	c.expect(devDir)
	c.send("\x02c")
	c.expect("New session")
	c.send("prod\r")
	c.expect("tfm / prod")
	c.expect("TEST> ")
	c.send("cd ..; echo \"$TFM_SESSION:$PWD\"\r")
	c.expect("prod:" + f.root)
	c.send("\x02s")
	c.expect("Saved 2 sessions")
	c.send("\x02w")
	c.expect("SESSIONS")
	c.send("/dev\r")
	c.expect("tfm / dev")
	c.send("echo \"$MARK-$TFM_SESSION\"\r")
	c.expect("kept-dev")
	c.send("\x02d")
	c.wait()
	c = f.console("attach", "-t", "dev")
	c.expect("kept-dev")
	c.send("\x02d")
	c.wait()

	stop()
	f.daemon("")
	c = f.console("open")
	c.expect("tfm / dev")
	c.send("\x02n")
	c.expect("tfm / prod")
	c.send("echo \"$TFM_SESSION:$PWD\"\r")
	c.expect("prod:" + f.root)
	c.send("\x02p")
	c.expect("tfm / dev")
	c.send("echo \"$TFM_SESSION:$PWD:mark=$MARK\"\r")
	c.expect("dev:" + devDir + ":mark=\r")
	c.send("exit\r")
	c.wait()
	if got := f.run("ls"); !strings.Contains(got, "prod") {
		t.Fatal(got)
	}
}

func TestIndependentWorkspaceFiles(t *testing.T) {
	f := newFixture(t)
	f.daemon("")
	path := filepath.Join(f.root, "my work.tfm")
	f.run("new", "-d", "-s", "dev", "-c", f.root)
	f.run("new", "-d", "prod")
	f.run("save", path)
	if err := f.cmd("save", path).Run(); err == nil {
		t.Fatal("overwrote existing export")
	}
	f.daemon(path)
	c := f.console(path)
	c.expect("tfm / dev")
	c.send("echo \"file=$TFM_WORKSPACE\"\r")
	c.expect("file=" + path)
	c.send("\x02n")
	c.expect("tfm / prod")
	c.send("\x02s")
	c.expect("Saved 2 sessions")
	c.send("\x02d")
	c.wait()
	f.run("-f", path, "kill", "-t", "prod")
	f.run("-f", path, "save")
	if got := f.run("-f", path, "ls"); strings.Contains(got, "prod") {
		t.Fatal(got)
	}
	if got := f.run("ls"); !strings.Contains(got, "prod") {
		t.Fatal(got)
	}
}

func TestMultipleClientsResizeAndReplacement(t *testing.T) {
	f := newFixture(t)
	f.daemon("")
	a := f.console("new", "dev")
	a.expect("TEST> ")
	b := f.console("attach", "dev")
	b.expect("TEST> ")
	if err := pty.Setsize(b.tty, &pty.Winsize{Rows: 35, Cols: 90}); err != nil {
		t.Fatal(err)
	}
	if err := b.cmd.Process.Signal(syscall.SIGWINCH); err != nil {
		t.Fatal(err)
	}
	b.expect("\x1b[1;34r")
	b.send("stty size; echo shared-$TFM_SESSION\r")
	a.expect("34 90")
	a.expect("shared-dev")
	b.expect("shared-dev")
	if err := f.cmd("new", "-d", "dev").Run(); err == nil {
		t.Fatal("duplicate name accepted")
	}
	f.run("kill", "dev")
	f.run("new", "-d", "dev")
	a.wait()
	b.wait()
	if got := f.run("ls"); !strings.Contains(got, "dev") {
		t.Fatal(got)
	}
	if err := f.cmd("kill", "unknown").Run(); err == nil {
		t.Fatal("missing kill succeeded")
	}
}

func TestRestoreWithUnavailableDirectory(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(f.root, "sessions.json")
	data := fmt.Sprintf("[{\"name\":\"dev\",\"dir\":%q},{\"name\":\"prod\",\"dir\":%q}]", f.root, f.root+"/missing")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	f.daemon("")
	if got := f.run("ls"); !strings.Contains(got, "unavailable") || !strings.Contains(got, "detached") {
		t.Fatal(got)
	}
	f.run("save")
	saved, err := readWorkspace(path)
	if err != nil || len(saved) != 2 {
		t.Fatalf("unavailable session lost: %v %v", saved, err)
	}
}
