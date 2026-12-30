package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkspaceRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "setup.tfm")
	if err := os.WriteFile(path, []byte("[]"), 0644); err != nil {
		t.Fatal(err)
	}
	items := []savedSession{{Name: "dev", Dir: dir}, {Name: "prod", Dir: "/", Active: true}}
	if err := writeWorkspace(path, items, false); err != nil {
		t.Fatal(err)
	}
	if err := writeWorkspace(path, []savedSession{}, true); !os.IsExist(err) {
		t.Fatalf("exclusive write: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode: %v", info.Mode())
	}
	saved, err := readWorkspace(path)
	if err != nil || !slices.Equal(saved, items) {
		t.Fatalf("read %v, %v", saved, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("leftover temporary files: %v, %v", entries, err)
	}
}

func TestInvalidWorkspaceNeverReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	for _, data := range []string{
		"{", "null",
		"[{\"name\":\"dev\",\"dir\":\"relative\"}]",
		"[{\"name\":\"dev\",\"dir\":\"/\"},{\"name\":\"dev\",\"dir\":\"/\"}]",
		"[{\"name\":\"bad\\u001b\",\"dir\":\"/\"}]",
		"[{\"name\":\"a\",\"dir\":\"/\",\"active\":true},{\"name\":\"b\",\"dir\":\"/\",\"active\":true}]",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		srv := &server{ws: workspace{file: path}}
		if _, _, err := srv.apply(request{Action: "save"}); err == nil {
			t.Fatalf("accepted %s", data)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != data {
			t.Fatalf("bad file changed: %q, %v", got, err)
		}
	}
}

func TestCommands(t *testing.T) {
	t.Setenv("TFM_WORKSPACE", "")
	tests := []struct {
		args, action, name, path string
	}{
		{"", "picker", "", ""},
		{"new -s dev", "new", "dev", ""},
		{"new -d prod", "new", "prod", ""},
		{"attach -t work", "attach", "work", ""},
		{"kill dev", "kill", "dev", ""},
		{"-f work.tfm ls", "ls", "", "work.tfm"},
		{"work.tfm", "open", "", "work.tfm"},
		{"open work.tfm", "open", "", "work.tfm"},
	}
	for _, tt := range tests {
		path, req, err := parse(strings.Fields(tt.args))
		if err != nil || req.Action != tt.action || req.Name != tt.name || path != tt.path {
			t.Fatalf("%q => %s, %+v, %v", tt.args, path, req, err)
		}
	}
	for _, args := range []string{"new", "-f", "kill", "ls extra", "attach a b", "new -s a b", "bad"} {
		if _, _, err := parse(strings.Fields(args)); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	for _, name := range []string{"bad\nname", "\x1b[0m", "  ", strings.Repeat("x", 65), "\xff"} {
		if err := validateName(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestPickerSearch(t *testing.T) {
	p := picker{items: []sessionInfo{{Name: "Dev", Dir: "/2026/api"}, {Name: "prod", Dir: "/server"}}, mode: "search"}
	for query, expected := range map[string]int{"2": 1, "DEV": 0, "serv": 1} {
		p.text = query
		if got := p.matches(); !slices.Equal(got, []int{expected}) {
			t.Errorf("%q matched %v", query, got)
		}
	}
	if strings.Contains(clean("foo\x1b[2J\nbar"), "\x1b") {
		t.Fatal("terminal escape in label")
	}
}

func TestSlowClientDoesNotBlockBroadcast(t *testing.T) {
	slow, peer := net.Pipe()
	defer peer.Close()
	fast, other := net.Pipe()
	defer fast.Close()
	defer other.Close()
	s := &session{clients: make(map[net.Conn]chan []byte)}
	s.clients[slow] = make(chan []byte)
	queue := s.subscribe(fast)
	data := bytes.Repeat([]byte("x"), maxHistory+1)
	s.broadcast(data)
	if s.count() != 1 || len(s.history) != maxHistory {
		t.Fatalf("clients=%d history=%d", s.count(), len(s.history))
	}
	select {
	case got := <-queue:
		if !bytes.Equal(got, data) {
			t.Fatal("corrupt broadcast")
		}
	default:
		t.Fatal("fast client missed the update")
	}
}
