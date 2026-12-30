package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/creack/pty"
)

const maxHistory = 512 * 1024

type session struct {
	cmd     *exec.Cmd
	tty     *os.File
	dir     string // last known directory, protected by server.mu
	mu      sync.Mutex
	history []byte
	clients map[net.Conn]chan []byte
	ended   bool
}

func startShell(ws workspace, item savedSession, size *pty.Winsize) (*session, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell)
	cmd.Dir = item.Dir
	cmd.Env = append(cmd.Environ(), "TFM_SESSION="+item.Name, "TFM_HOME="+ws.home, "TFM_WORKSPACE="+ws.file)
	if err := configureHistory(cmd, ws, item.Name); err != nil {
		return nil, fmt.Errorf("prepare command history: %w", err)
	}
	tty, err := pty.StartWithSize(cmd, size)
	if err != nil {
		return nil, err
	}
	s := &session{cmd: cmd, tty: tty, dir: item.Dir, clients: make(map[net.Conn]chan []byte)}
	go s.pump()
	return s, nil
}

func (s *session) pump() {
	buf := make([]byte, 16*1024)
	for {
		n, err := s.tty.Read(buf)
		if n > 0 {
			s.broadcast(bytes.Clone(buf[:n]))
		}
		if err != nil {
			break
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	for conn, queue := range s.clients {
		close(queue)
		delete(s.clients, conn)
	}
}

func (s *session) broadcast(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = append(s.history, data...)
	if len(s.history) > maxHistory {
		s.history = s.history[len(s.history)-maxHistory:]
	}
	for conn, queue := range s.clients {
		select {
		case queue <- data:
		default:
			// A stalled client must not block the PTY or the other clients.
			delete(s.clients, conn)
			close(queue)
			_ = conn.Close()
		}
	}
}

func (s *session) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

// Subscribe and capture scrollback under one lock so output can't slip
// between replay and live streaming.
func (s *session) subscribe(conn net.Conn) <-chan []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	queue := make(chan []byte, 128)
	if len(s.history) != 0 {
		queue <- bytes.Clone(s.history)
	}
	if s.ended {
		close(queue)
	} else {
		s.clients[conn] = queue
	}
	return queue
}

func (s *session) proxy(conn net.Conn, input io.Reader) {
	queue := s.subscribe(conn)
	defer func() {
		s.mu.Lock()
		delete(s.clients, conn)
		s.mu.Unlock()
	}()
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(s.tty, input)
		close(done)
	}()
	for {
		select {
		case data, ok := <-queue:
			if !ok {
				return
			}
			if err := conn.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
				return
			}
			if _, err := conn.Write(data); err != nil {
				return
			}
		case <-done:
			return
		}
	}
}

func (s *session) stop() error {
	if err := s.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return s.tty.Close()
}
