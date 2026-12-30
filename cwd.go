package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// Inspect the shell, not its foreground job. A running program may have
// changed its own directory without changing the shell's.
func shellDir(pid int) (string, error) {
	if runtime.GOOS == "linux" {
		return os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn0").Output()
	if err != nil {
		return "", err
	}
	for field := range bytes.SplitSeq(out, []byte{0}) {
		if bytes.HasPrefix(field, []byte("n/")) {
			return string(field[1:]), nil
		}
	}
	return "", fmt.Errorf("no working directory reported for PID %d", pid)
}
