package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type picker struct {
	items              []sessionInfo
	selected           int
	mode, text, notice string
}

func (p *picker) matches() []int {
	if p.mode == "search" {
		if n, err := strconv.Atoi(p.text); err == nil && n > 0 && n <= len(p.items) {
			return []int{n - 1}
		}
	}
	query := strings.ToLower(p.text)
	matches := make([]int, 0, len(p.items))
	for i, item := range p.items {
		if p.mode != "search" || strings.Contains(strings.ToLower(item.Name+" "+item.Dir), query) {
			matches = append(matches, i)
		}
	}
	return matches
}

func (t *terminal) choose(action string) (request, error) {
	cmd := "ls"
	if action == "open" || t.current == "" {
		cmd = "open"
	}
	resp, err := t.ws.call(t.sized(request{Action: cmd}))
	if err != nil {
		return request{}, err
	}
	p := picker{items: resp.Sessions}
	focus := t.current
	if focus == "" {
		focus = resp.Active
	}
	dir, err := os.Getwd()
	if err != nil {
		return request{}, err
	}
	for i, item := range p.items {
		if item.Name == focus {
			p.selected = i
			if item.Live && t.current != "" {
				dir = item.Dir
			}
		}
		if item.Problem != "" {
			p.notice = "Unavailable · " + item.Problem
		}
	}
	count := len(p.items)
	if count > 0 {
		switch action {
		case "next":
			p.selected = (p.selected + 1) % count
		case "previous":
			p.selected = (p.selected + count - 1) % count
		}
		if ((action == "next" || action == "previous") && p.items[p.selected].Problem == "") || (action == "open" && p.notice == "") {
			return request{Action: "attach", Name: p.items[p.selected].Name}, nil
		}
	}
	if action == "create" {
		p.mode = "create"
	}
	fmt.Print(clearScreen + "\x1b[?25l")
	for {
		matches := p.matches()
		p.draw(t, matches)
		select {
		case sig := <-t.signals:
			if sig != syscall.SIGWINCH {
				return request{}, nil
			}
			t.measure()
			continue
		case key, ok := <-t.keys:
			if !ok {
				return request{}, nil
			}
			p.notice = ""
			if key == 27 {
				key = t.arrow()
			}
			switch {
			case key == 27 || key == 3 || (p.mode == "" && key == 'q'):
				switch {
				case p.mode != "" && action != "create":
					p.mode, p.text, p.selected = "", "", 0
				case t.current != "":
					return request{Action: "attach", Name: t.current}, nil
				default:
					return request{}, nil
				}
			case key == '\r' || key == '\n':
				if p.mode == "create" {
					if err := validateName(p.text); err != nil {
						p.notice = err.Error()
						continue
					}
					if p.exists(p.text) {
						p.notice = "Name already in use · choose another name"
						continue
					}
					return request{Action: "new", Name: p.text, Dir: dir}, nil
				}
				if len(matches) > 0 {
					item := p.items[matches[p.selected]]
					if item.Problem != "" {
						p.notice = item.Problem
						continue
					}
					return request{Action: "attach", Name: item.Name}, nil
				}
			case key == 16 || (p.mode == "" && key == 'k'):
				if n := len(matches); n > 0 {
					p.selected = (p.selected + n - 1) % n
				}
			case key == 14 || (p.mode == "" && key == 'j'):
				if n := len(matches); n > 0 {
					p.selected = (p.selected + 1) % n
				}
			case p.mode != "":
				if (key == 127 || key == 8) && p.text != "" {
					_, size := utf8.DecodeLastRuneInString(p.text)
					p.text = p.text[:len(p.text)-size]
				} else if key >= 32 && key != 127 && len(p.text) < 64 {
					p.text += string([]byte{key})
				}
				p.selected = 0
			case key == '/':
				p.mode, p.selected = "search", 0
			case key == 'c':
				p.mode = "create"
			case key == 's':
				p.notice = t.save()
				if updated, err := t.ws.call(request{Action: "ls"}); err == nil {
					p.items = updated.Sessions
					p.selected = 0
				}
			case key >= '1' && key <= '9' && int(key-'1') < len(matches):
				if item := p.items[key-'1']; item.Problem != "" {
					p.notice = item.Problem
					continue
				}
				return request{Action: "attach", Name: p.items[key-'1'].Name}, nil
			}
		}
	}
}

func (p *picker) exists(name string) bool {
	for _, item := range p.items {
		if item.Name == name {
			return true
		}
	}
	return false
}

// Escape is also the prefix of the arrow-key sequences ESC [ A/B and ESC O A/B.
func (t *terminal) arrow() byte {
	timeout := time.After(45 * time.Millisecond)
	for {
		select {
		case <-timeout:
			return 27
		case key := <-t.keys:
			switch key {
			case 'A':
				return 16
			case 'B':
				return 14
			case '[', 'O':
				continue
			default:
				return 27
			}
		}
	}
}

func (p *picker) draw(t *terminal, matches []int) {
	var out strings.Builder
	out.WriteString("\x1b[H\x1b[2J")
	width := min(t.width-2, 96)
	margin := max(0, (t.width-width)/2)
	line := func(row int, style, text string) {
		if row < 1 || row > t.height {
			return
		}
		fmt.Fprintf(&out, "\x1b[%d;%dH%s%s%s", row, margin+1, style, fit(text, width), reset)
	}
	if t.height < 8 || width < 24 {
		line(1, accent, "tfm · enlarge terminal")
		fmt.Print(out.String())
		return
	}
	line(2, accent, fmt.Sprintf("  tfm  /  %s     ·     %d sessions", t.label(), len(p.items)))
	label := "  SESSIONS"
	if width >= 40 {
		label = fmt.Sprintf("%-26s%-12s", label, "STATE")
	}
	if width >= 49 {
		label += "DISK   DIRECTORY"
	}
	switch p.mode {
	case "search":
		label = "  Find  /  " + p.text + "▏"
	case "create":
		label = "  New session  /  " + p.text + "▏"
	}
	line(4, panel, fmt.Sprintf("%-*s", width, label))
	capacity := t.height - 7
	start := max(0, p.selected-capacity+1)
	for j := start; j < min(len(matches), start+capacity); j++ {
		i := matches[j]
		item := p.items[i]
		style, mark, state := reset, " ", item.state()
		if item.Name == t.current {
			mark, state = "●", "current"
		}
		if item.Problem != "" {
			style = warning
		}
		if j == p.selected {
			style, mark = highlight, "›"
		}
		name := fmt.Sprintf("%s %2d  %-18s", mark, i+1, fit(item.Name, 18))
		text := name
		if width >= 40 {
			text += fmt.Sprintf("  %-11s", state)
		}
		if width >= 49 {
			badge := "     "
			if item.Saved {
				badge = "saved"
			}
			text += " " + badge + "  " + shortDir(item.Dir)
		}
		line(5+j-start, style, fmt.Sprintf("%-*s", width, text))
	}
	if len(matches) == 0 {
		empty := "  No matches"
		if len(p.items) == 0 {
			empty = "  Press c to start a session"
		}
		line(5, muted, empty)
	}
	help := "  ↑↓ move   ↵ open   c new   s save   / find   esc back"
	if width < 55 {
		help = "  ↵ open  c new  s save  / find  esc"
	}
	if p.mode != "" {
		help = "  ↵ confirm    esc cancel"
	}
	line(t.height-1, accent, help)
	if p.notice != "" {
		line(t.height-2, warning, "  "+p.notice)
	}
	fmt.Print(out.String())
}

func shortDir(path string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if path == home {
			return "~"
		}
		if strings.HasPrefix(path, home+"/") {
			return "~" + path[len(home):]
		}
	}
	return path
}
