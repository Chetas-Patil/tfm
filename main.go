package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"
)

// Release builds set version with -ldflags. Go installs carry module metadata.
var version string

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

const usage = `tfm  ·  persistent terminal workspaces

Usage: tfm [-f FILE] [command]
  tfm                       Open the session picker
  new -s NAME [-c DIR] [-d] Start a shell here or in DIR (-d for detached)
  attach -t NAME            Join a running or saved shell
  ls                        List sessions and directories
  save [FILE]               Save all sessions, or export a new workspace
  open [FILE]               Restore all sessions and resume the active one
  FILE.tfm                  Shortcut for open FILE.tfm
  kill -t NAME              Stop a live shell
  --version                 Print the installed version
  daemon                    Run the workspace server in the foreground

Inside a shell press Ctrl+B, release, then:
  s  save all    w  sessions    c  create    n/p  next/previous    d  save + detach

Bash and zsh: use Up or history at the prompt for this session's commands.`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tfm:", err)
		os.Exit(1)
	}
}

func parse(args []string) (string, request, error) {
	path := os.Getenv("TFM_WORKSPACE")
	req := request{Action: "picker"}
	if len(args) > 0 && args[0] == "-f" {
		if len(args) < 2 || args[1] == "" {
			return "", req, errors.New("expected a workspace file after -f")
		}
		path, args = args[1], args[2:]
	}
	if len(args) == 0 {
		return path, req, nil
	}
	req.Action, args = args[0], args[1:]
	switch req.Action {
	case "help", "-h", "--help":
		req.Action = "help"
	case "version", "--version", "-v":
		req.Action = "version"
	case "ls", "daemon":
	case "open", "save":
		if len(args) == 1 {
			if req.Action == "open" {
				path = args[0]
			} else {
				dest, err := filepath.Abs(args[0])
				if err != nil {
					return "", req, err
				}
				req.Export = dest
			}
			args = nil
		}
		if req.Action == "save" {
			req.Name = os.Getenv("TFM_SESSION")
		}
	case "new", "attach", "kill":
		fs := flag.NewFlagSet(req.Action, flag.ContinueOnError)
		if req.Action == "new" {
			fs.StringVar(&req.Name, "s", "", "session name")
			fs.StringVar(&req.Dir, "c", ".", "starting directory")
			fs.BoolVar(&req.Detached, "d", false, "start detached")
		} else {
			fs.StringVar(&req.Name, "t", "", "session name")
		}
		if err := fs.Parse(args); err != nil {
			return "", req, err
		}
		args = fs.Args()
		if req.Name == "" && len(args) == 1 {
			req.Name, args = args[0], nil
		}
		if err := validateName(req.Name); err != nil {
			return "", req, err
		}
		if req.Action == "new" {
			dir, err := filepath.Abs(req.Dir)
			if err != nil {
				return "", req, err
			}
			req.Dir = dir
		}
	default:
		if !strings.HasSuffix(req.Action, ".tfm") {
			return "", req, fmt.Errorf("unknown command %q (see tfm help)", req.Action)
		}
		path, req.Action = req.Action, "open"
	}
	if len(args) > 0 {
		return "", req, fmt.Errorf("unexpected arguments: %q", args)
	}
	return path, req, nil
}

func run(args []string) error {
	path, req, err := parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if req.Action == "help" {
		fmt.Println(usage)
		return nil
	}
	if req.Action == "version" {
		fmt.Println("tfm", buildVersion())
		return nil
	}
	ws, err := resolveWorkspace(path)
	if err != nil {
		return err
	}
	switch req.Action {
	case "daemon":
		return serve(ws)
	case "ls", "save", "kill":
	default:
		// Nested interactive clients would both consume the same prefix.
		if os.Getenv("TFM_SESSION") != "" && !req.Detached {
			if req.Action != "new" {
				return errors.New("already inside tfm: press Ctrl+B then w to switch, or d to detach first")
			}
			req.Detached = true
			fmt.Println("Starting detached. Press Ctrl+B then w to switch sessions.")
		}
		if !req.Detached {
			if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
				return errors.New("an interactive terminal is required (use new -d to start detached)")
			}
			return interactive(ws, req)
		}
	}
	resp, err := ws.call(req)
	if err != nil {
		return err
	}
	if req.Action == "ls" {
		printList(resp)
	} else {
		fmt.Println(resp.Message)
	}
	return nil
}

func printList(resp response) {
	if len(resp.Sessions) == 0 {
		fmt.Println("No sessions. Start one with tfm new -s dev.")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(w, "SESSION\tSTATE\tCLIENTS\tSAVED\tDIRECTORY")
	for _, s := range resp.Sessions {
		saved := "–"
		if s.Saved {
			saved = "yes"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\n", s.Name, s.state(), s.Clients, saved, clean(s.Dir))
		if s.Problem != "" {
			fmt.Fprintln(os.Stderr, clean(s.Problem))
		}
	}
	_ = w.Flush()
}

func (s sessionInfo) state() string {
	switch {
	case s.Problem != "":
		return "unavailable"
	case !s.Live:
		return "saved"
	case s.Clients > 0:
		return "attached"
	default:
		return "detached"
	}
}
