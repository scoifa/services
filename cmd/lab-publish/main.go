package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/scoifa/services/internal/bundle"
)

const usage = `Usage: lab-publish --state DIRECTORY COMMAND

  submit REVISION SOURCE
  preview REVISION [--port PORT]  default 8000
  approve REVISION
  reject REVISION
  publish REVISION
  rollback REVISION
  export REVISION DESTINATION
  bundle REVISION DESTINATION    prints the approved manifest SHA-256
  serve [--port PORT]             default 8080
`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, diagnostics io.Writer) int {
	flags := flag.NewFlagSet("lab-publish", flag.ContinueOnError)
	flags.SetOutput(diagnostics)
	flags.Usage = func() { fmt.Fprint(out, usage) }
	state := flags.String("state", "", "owner-only local state directory")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	args = flags.Args()
	if *state == "" || len(args) == 0 {
		fmt.Fprintln(diagnostics, "lab-publish: --state and a command are required")
		return 2
	}
	root, err := filepath.Abs(*state)
	if err != nil {
		fmt.Fprintln(diagnostics, "lab-publish:", err)
		return 1
	}
	p := newPublisher(root)
	command := args[0]
	args = args[1:]
	var required int
	switch command {
	case "serve":
		required = 0
	case "submit", "export", "bundle":
		required = 2
	case "preview", "approve", "reject", "publish", "rollback":
		required = 1
	default:
		fmt.Fprintln(diagnostics, "lab-publish: unknown command. See --help")
		return 2
	}
	serving := command == "preview" || command == "serve"
	port := 8000
	if command == "serve" {
		port = 8080
	}
	args, port, err = commandArguments(args, serving, port)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(out, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "lab-publish:", err)
		return 2
	}
	if len(args) != required {
		fmt.Fprintln(diagnostics, "lab-publish: incorrect arguments. See --help")
		return 2
	}
	name := ""
	if required > 0 {
		name = args[0]
		if !bundle.ValidRevision(name) {
			fmt.Fprintln(diagnostics, "lab-publish: use a revision name of 1–40 lowercase letters, digits, or hyphens, starting with a letter or digit")
			return 2
		}
	}
	switch command {
	case "submit":
		err = p.submit(name, args[1])
	case "export", "bundle":
		var destination string
		destination, err = filepath.Abs(args[1])
		if err == nil {
			if command == "bundle" {
				var sha string
				sha, err = p.writeArtifact(name, destination, true)
				if err == nil {
					fmt.Fprintln(out, sha)
					return 0
				}
			} else {
				err = p.export(name, destination)
			}
		}
	case "preview", "serve":
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		if command == "preview" {
			err = p.preview(ctx, out, name, port)
		} else {
			err = p.serve(ctx, out, port)
		}
	default:
		err = p.release(name, command)
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "lab-publish:", err)
		return 1
	}
	if !serving {
		fmt.Fprintf(out, "%s: %s\n", command, name)
	}
	return 0
}

func commandArguments(args []string, serving bool, port int) ([]string, int, error) {
	var positional []string
	for len(args) > 0 {
		argument := args[0]
		args = args[1:]
		if argument == "--" {
			return append(positional, args...), port, nil
		}
		if argument == "--help" || argument == "-h" {
			return nil, 0, flag.ErrHelp
		}
		if argument == "-" || !strings.HasPrefix(argument, "-") {
			positional = append(positional, argument)
			continue
		}
		name, value, equals := strings.Cut(argument, "=")
		if !serving || name != "--port" {
			return nil, 0, fmt.Errorf("unknown option %q", name)
		}
		if !equals && len(args) > 0 {
			value, args = args[0], args[1:]
		}
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 0 || parsed > 65535 {
			return nil, 0, errors.New("use a port between 0 and 65535")
		}
		port = parsed
	}
	return positional, port, nil
}
