package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type request struct {
	Action, Name, Dir, Export string
	Rows, Cols                uint16
	Detached                  bool
}

type sessionInfo struct {
	Name, Dir, Problem string
	Clients            int
	Live, Saved        bool
}

type response struct {
	Error, Message, Active string
	Sessions               []sessionInfo
	Version                int
}

type server struct {
	ws       workspace
	mu       sync.Mutex
	sessions map[string]*session
	saved    map[string]savedSession
	problems map[string]string
	active   string
}

func serve(ws workspace) error {
	lock, err := os.OpenFile(ws.socket+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("workspace daemon already starting or running: %w", err)
	}
	// A previous release might be listening without taking the lock.
	if c, err := net.Dial("unix", ws.socket); err == nil {
		_ = c.Close()
		return errors.New("daemon already running")
	}
	if info, err := os.Lstat(ws.socket); err == nil && info.Mode()&os.ModeSocket != 0 {
		if err := os.Remove(ws.socket); err != nil {
			return err
		}
	}
	listener, err := net.Listen("unix", ws.socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	srv := &server{ws: ws, sessions: make(map[string]*session)}
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go srv.handle(conn)
	}
}

func (srv *server) handle(conn net.Conn) {
	defer conn.Close()
	input := bufio.NewReaderSize(conn, 32*1024)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := input.ReadSlice('\n')
	if err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	resp, stream, err := srv.apply(req)
	if err != nil {
		resp.Error = err.Error()
	}
	resp.Version = 1
	if err := json.NewEncoder(conn).Encode(resp); err == nil && stream != nil {
		stream.proxy(conn, input)
	}
}

func (srv *server) apply(req request) (response, *session, error) {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	var resp response
	size := &pty.Winsize{Rows: req.Rows, Cols: req.Cols}
	if size.Rows == 0 || size.Cols == 0 {
		size.Rows, size.Cols = 24, 80
	}
	if srv.saved == nil || req.Action == "open" {
		if err := srv.restore(size); err != nil {
			return resp, nil, err
		}
	}
	s := srv.sessions[req.Name]
	switch req.Action {
	case "ls", "open":
		resp.Sessions, resp.Active = srv.list(), srv.active
	case "save":
		message, err := srv.save(req.Name, req.Export)
		resp.Message = message
		return resp, nil, err
	case "new":
		if err := validateName(req.Name); err != nil {
			return resp, nil, err
		}
		if s != nil {
			return resp, nil, fmt.Errorf("session %q already exists", req.Name)
		}
		if err := srv.create(savedSession{Name: req.Name, Dir: req.Dir}, size); err != nil {
			return resp, nil, err
		}
		if err := srv.remember(req); err != nil {
			_ = srv.sessions[req.Name].stop()
			delete(srv.sessions, req.Name)
			return resp, nil, fmt.Errorf("save new session: %w", err)
		}
		if req.Detached {
			resp.Message = "Started " + req.Name
			return resp, nil, nil
		}
		srv.active = req.Name
		return resp, srv.sessions[req.Name], nil
	case "attach", "resize", "kill":
		if s == nil && req.Action == "attach" {
			if item, ok := srv.saved[req.Name]; ok {
				if err := srv.create(item, size); err != nil {
					return resp, nil, err
				}
				s = srv.sessions[req.Name]
			}
		}
		if s == nil {
			return resp, nil, fmt.Errorf("no live session named %q", req.Name)
		}
		if req.Action == "kill" {
			if err := s.stop(); err != nil {
				return resp, nil, err
			}
			delete(srv.sessions, req.Name)
			resp.Message = "Stopped " + req.Name
			return resp, nil, nil
		}
		if err := pty.Setsize(s.tty, size); err != nil {
			return resp, nil, err
		}
		if req.Action == "attach" {
			srv.active = req.Name
			return resp, s, nil
		}
	default:
		return resp, nil, fmt.Errorf("unknown action %q", req.Action)
	}
	return resp, nil, nil
}

// Called with srv.mu held. Only remove our own entry: a replacement with the
// same name can start before the old process finishes exiting.
func (srv *server) create(item savedSession, size *pty.Winsize) error {
	s, err := startShell(srv.ws, item, size)
	if err != nil {
		return fmt.Errorf("start %q in %q: %w", item.Name, item.Dir, err)
	}
	srv.sessions[item.Name] = s
	delete(srv.problems, item.Name)
	go func() {
		_ = s.cmd.Wait()
		srv.mu.Lock()
		defer srv.mu.Unlock()
		if srv.sessions[item.Name] == s {
			delete(srv.sessions, item.Name)
			_ = s.tty.Close()
		}
	}()
	return nil
}

func (srv *server) restore(size *pty.Winsize) error {
	saved, err := readWorkspace(srv.ws.file)
	if err != nil {
		return err
	}
	srv.saved = make(map[string]savedSession)
	srv.problems = make(map[string]string)
	for _, item := range saved {
		srv.saved[item.Name] = item
		if item.Active {
			srv.active = item.Name
		}
		if srv.sessions[item.Name] == nil {
			if err := srv.create(item, size); err != nil {
				srv.problems[item.Name] = err.Error()
			}
		}
	}
	return nil
}

// Record the new shell even if the machine restarts before the first detach.
// Leave other sessions' last explicitly saved directories intact.
func (srv *server) remember(req request) error {
	item := savedSession{Name: req.Name, Dir: req.Dir, Active: !req.Detached}
	items := make([]savedSession, 0, len(srv.saved)+1)
	for name, entry := range srv.saved {
		if name == req.Name {
			continue
		}
		if item.Active {
			entry.Active = false
		}
		items = append(items, entry)
	}
	items = append(items, item)
	slices.SortFunc(items, func(a, b savedSession) int { return strings.Compare(a.Name, b.Name) })
	if err := writeWorkspace(srv.ws.file, items, false); err != nil {
		return err
	}
	for _, entry := range items {
		srv.saved[entry.Name] = entry
	}
	return nil
}

func (srv *server) list() []sessionInfo {
	items := make([]sessionInfo, 0, len(srv.sessions)+len(srv.saved))
	for name, s := range srv.sessions {
		if dir, err := shellDir(s.cmd.Process.Pid); err == nil {
			s.dir = dir
		}
		entry, saved := srv.saved[name]
		saved = saved && entry.Dir == s.dir
		items = append(items, sessionInfo{Name: name, Dir: s.dir, Live: true, Saved: saved, Clients: s.count()})
	}
	for name, item := range srv.saved {
		if srv.sessions[name] == nil {
			items = append(items, sessionInfo{Name: name, Dir: item.Dir, Saved: true, Problem: srv.problems[name]})
		}
	}
	slices.SortFunc(items, func(a, b sessionInfo) int { return strings.Compare(a.Name, b.Name) })
	return items
}

func (srv *server) save(active, export string) (string, error) {
	if active == "" {
		active = srv.active
	}
	path := srv.ws.file
	if export != "" {
		path = export
	}
	items := make([]savedSession, 0, len(srv.sessions))
	for name, s := range srv.sessions {
		dir, err := shellDir(s.cmd.Process.Pid)
		if err != nil {
			return "", fmt.Errorf("cannot read directory for %q: %w", name, err)
		}
		s.dir = dir
		items = append(items, savedSession{Name: name, Dir: dir, Active: name == active})
	}
	// Don't discard an unavailable volume just because the user saved
	// the other terminals while it was unmounted.
	for name := range srv.problems {
		item := srv.saved[name]
		item.Active = false
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b savedSession) int { return strings.Compare(a.Name, b.Name) })
	if len(items) > 0 && srv.sessions[active] == nil {
		items[0].Active = true
	}
	if err := writeWorkspace(path, items, path != srv.ws.file); err != nil {
		return "", err
	}
	if path == srv.ws.file {
		srv.saved = make(map[string]savedSession)
		for _, item := range items {
			srv.saved[item.Name] = item
		}
	}
	return fmt.Sprintf("Saved %d sessions to %s", len(items), path), nil
}
