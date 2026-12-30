package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/term"
)

const (
	reset       = "\x1b[0m"
	clearScreen = "\x1b[0m\x1b[?25h\x1b[?1l\x1b[?2004l\x1b[r\x1b[2J\x1b[H"
	accent      = "\x1b[1;38;5;80m"
	muted       = "\x1b[38;5;246m"
	highlight   = "\x1b[1;38;5;233;48;5;80m"
	panel       = "\x1b[38;5;255;48;5;237m"
	warning     = "\x1b[38;5;215m"
)

type terminal struct {
	ws            workspace
	keys          chan byte
	signals       chan os.Signal
	width, height int
	current       string
}

func interactive(ws workspace, req request) error {
	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	t := &terminal{ws: ws, keys: make(chan byte, 4096), signals: make(chan os.Signal, 8)}
	signal.Notify(t.signals, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer signal.Stop(t.signals)
	fmt.Print("\x1b[?1049h" + clearScreen)
	defer func() {
		fmt.Print("\x1b[0m\x1b[r\x1b[?1l\x1b[?2004l\x1b[?25h\x1b[?1049l")
		_ = term.Restore(fd, old)
	}()
	t.measure()
	// Exactly one stdin reader for this client, shared by every view.
	go t.readKeys()
	for req.Action != "" {
		switch req.Action {
		case "picker", "open", "create", "next", "previous":
			req, err = t.choose(req.Action)
		default:
			req, err = t.attach(req)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (t *terminal) readKeys() {
	defer close(t.keys)
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		for _, key := range buf[:n] {
			t.keys <- key
		}
		if err != nil {
			return
		}
	}
}

func (t *terminal) measure() {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w == 0 || h == 0 {
		w, h = 80, 24
	}
	t.width, t.height = w, h
}

func (t *terminal) sized(req request) request {
	req.Rows, req.Cols = uint16(max(1, t.height-1)), uint16(t.width)
	return req
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
}

func fit(s string, width int) string {
	runes := []rune(clean(s))
	if width <= 0 {
		return ""
	}
	if len(runes) > width {
		return string(runes[:width-1]) + "…"
	}
	return string(runes)
}

func (t *terminal) status(message string, resize bool) {
	if t.height < 3 {
		return
	}
	var out strings.Builder
	out.WriteString("\x1b7")
	if resize {
		fmt.Fprintf(&out, "\x1b[1;%dr", t.height-1)
	}
	fmt.Fprintf(&out, "\x1b[%d;1H%s\x1b[2K", t.height, panel)
	title := fit(" tfm / "+t.current+" ", min(30, t.width/2))
	if message == "" {
		message = " Ctrl+B  s save  w sessions  c new  n/p switch  d detach   ↑ history"
		if t.width < 70 {
			message = " Ctrl+B  s save  w list  d detach"
		}
		if t.width >= 96 {
			message += "    ·    " + t.label()
		}
	}
	out.WriteString(highlight + title + panel + fit(message, t.width-len([]rune(title))-1) + reset + "\x1b8")
	fmt.Print(out.String())
}

func (t *terminal) save() string {
	resp, err := t.ws.call(request{Action: "save", Name: t.current})
	if err != nil {
		return " Save failed · " + err.Error()
	}
	return " ✓ " + resp.Message
}

func (t *terminal) attach(req request) (request, error) {
	conn, _, err := t.ws.send(t.sized(req))
	if err != nil {
		return request{}, err
	}
	t.current = req.Name
	fmt.Print(clearScreen)
	t.status("", true)
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(os.Stdout, conn.reader)
		close(done)
	}()
	defer func() {
		_ = conn.Close()
		<-done // finish shell output before drawing a different view
	}()
	var timer <-chan time.Time
	prefix := false
	for {
		select {
		case <-done:
			return request{}, nil
		case <-timer:
			timer = nil
			t.status("", false)
		case sig := <-t.signals:
			if sig != syscall.SIGWINCH {
				return request{}, nil
			}
			t.measure()
			t.status("", true)
			if _, err := t.ws.call(t.sized(request{Action: "resize", Name: t.current})); err != nil {
				return request{}, err
			}
		case key, ok := <-t.keys:
			if !ok {
				return request{}, nil
			}
			if prefix {
				prefix = false
				switch key {
				case 's', 'S':
					t.status(t.save(), false)
					timer = time.After(3 * time.Second)
					continue
				case 'd', 'D':
					if _, err := t.ws.call(request{Action: "save", Name: t.current}); err != nil {
						return request{}, fmt.Errorf("detached, but could not save workspace: %w", err)
					}
					return request{}, nil
				case 'w', 'W':
					return request{Action: "picker"}, nil
				case 'c', 'C':
					return request{Action: "create"}, nil
				case 'n', 'N':
					return request{Action: "next"}, nil
				case 'p', 'P':
					return request{Action: "previous"}, nil
				case 2: // forward one literal Ctrl+B
				default:
					if _, err := conn.Write([]byte{2, key}); err != nil {
						return request{}, err
					}
					continue
				}
			} else if key == 2 {
				prefix = true
				continue
			}
			// Coalesce pasted input, stopping at the next prefix.
			data := []byte{key}
			for len(t.keys) > 0 && len(data) < 4096 {
				b := <-t.keys
				if b == 2 {
					prefix = true
					break
				}
				data = append(data, b)
			}
			if _, err := conn.Write(data); err != nil {
				return request{}, err
			}
		}
	}
}

func (t *terminal) label() string {
	if t.ws.file == filepath.Join(t.ws.home, "sessions.json") {
		return "default"
	}
	return filepath.Base(t.ws.file)
}
