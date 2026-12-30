package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"
)

type connection struct {
	net.Conn
	reader *bufio.Reader
}

func (ws workspace) connect() (net.Conn, error) {
	conn, err := net.Dial("unix", ws.socket)
	if err == nil {
		return conn, nil
	}
	if !errors.Is(err, syscall.ENOENT) && !errors.Is(err, syscall.ECONNREFUSED) {
		return nil, err
	}
	binary, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, "-f", ws.file, "daemon")
	cmd.Dir = "/"
	cmd.Env = append(cmd.Environ(), "TFM_HOME="+ws.home)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { _ = cmd.Wait() }()
	for range 100 {
		time.Sleep(25 * time.Millisecond)
		if conn, err = net.Dial("unix", ws.socket); err == nil {
			return conn, nil
		}
	}
	return nil, fmt.Errorf("start daemon (try tfm daemon for details): %w", err)
}

func (ws workspace) send(req request) (*connection, response, error) {
	var resp response
	conn, err := ws.connect()
	if err != nil {
		return nil, resp, err
	}
	reader := bufio.NewReader(conn)
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		_ = conn.Close()
		return nil, resp, err
	}
	// Keep any scrollback that arrived with the JSON reply in this reader.
	line, err := reader.ReadBytes('\n')
	if err == nil {
		err = json.Unmarshal(line, &resp)
	}
	if err == nil && resp.Error != "" {
		err = errors.New(resp.Error)
	}
	if err == nil && resp.Version != 1 {
		err = errors.New("incompatible daemon, stop the older tfm daemon before upgrading")
	}
	if err != nil {
		_ = conn.Close()
		return nil, resp, err
	}
	_ = conn.SetDeadline(time.Time{})
	return &connection{conn, reader}, resp, nil
}

func (ws workspace) call(req request) (response, error) {
	conn, resp, err := ws.send(req)
	if conn != nil {
		_ = conn.Close()
	}
	return resp, err
}
