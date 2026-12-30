package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Keep the original array format so existing sessions.json files still work.
type savedSession struct {
	Name   string `json:"name"`
	Dir    string `json:"dir"`
	Active bool   `json:"active,omitempty"`
}

type workspace struct {
	file   string
	socket string
	home   string
}

func resolveWorkspace(path string) (workspace, error) {
	home := os.Getenv("TFM_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return workspace{}, err
		}
		home = filepath.Join(dir, ".tfm")
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return workspace{}, err
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return workspace{}, err
	}
	if info, err := os.Stat(home); err != nil {
		return workspace{}, err
	} else if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return workspace{}, fmt.Errorf("TFM_HOME must be a private directory (0700): %q", home)
	}
	base := filepath.Join(home, "sessions.json")
	if path == "" {
		path = base
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return workspace{}, err
	}
	socket := "tfm.sock"
	if path != base {
		// Keep socket paths short even when project paths are long.
		hash := sha256.Sum256([]byte(path))
		socket = fmt.Sprintf("%x.sock", hash[:10])
	}
	return workspace{path, filepath.Join(home, socket), home}, nil
}

func validateName(name string) error {
	if name == "" || len(name) > 64 || !utf8.ValidString(name) || name != strings.TrimSpace(name) ||
		strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return errors.New("use a session name of 1–64 bytes without control characters or outer spaces")
	}
	return nil
}

func readWorkspace(path string) ([]savedSession, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q must be a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var saved []savedSession
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	if saved == nil {
		return nil, fmt.Errorf("expected a session list in %q", path)
	}
	seen := make(map[string]bool)
	active := false
	for _, item := range saved {
		if err := validateName(item.Name); err != nil {
			return nil, err
		}
		if seen[item.Name] {
			return nil, fmt.Errorf("duplicate session %q in %q", item.Name, path)
		}
		seen[item.Name] = true
		if !filepath.IsAbs(item.Dir) || strings.ContainsRune(item.Dir, 0) {
			return nil, fmt.Errorf("expected an absolute directory for %q", item.Name)
		}
		if item.Active && active {
			return nil, errors.New("multiple active sessions in workspace")
		}
		active = active || item.Active
	}
	return saved, nil
}

// Write next to the destination so the final rename is atomic. Exporting a
// copy uses a hard link to guarantee that an existing file is never replaced.
func writeWorkspace(path string, sessions []savedSession, exclusive bool) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tfm-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	err = enc.Encode(sessions)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if exclusive {
		return os.Link(tmp.Name(), path)
	}
	return os.Rename(tmp.Name(), path)
}
