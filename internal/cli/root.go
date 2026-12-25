// Package cli owns argument parsing, terminal streams and exit conventions.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"tidal-cli/internal/library"
)

type Streams struct {
	In       io.Reader
	Out, Err io.Writer
}

// Input retains exact argument spelling and repeat order. Option names omit "--".
type Input struct {
	Path             string
	Args             []string
	Options          map[string][]string
	SelectionSources []library.SelectionSource
	Streams          Streams
}

func (i Input) Has(key string) bool { return len(i.Options[key]) > 0 }
func (i Input) Value(key string) string {
	if i.Has(key) {
		return i.Options[key][0]
	}
	return ""
}
func (i Input) Int(key string) int { n, _ := strconv.Atoi(i.Value(key)); return n }

type Failure struct {
	Exit          int
	Code, Message string
}

func (f *Failure) Error() string {
	return fmt.Sprintf("error[%s] %s", visible(f.Code), visible(f.Message))
}

// Fail takes presentation-safe messages only. Never forward raw service errors.
func Fail(exit int, code, message string) error { return &Failure{exit, code, message} }

// AfterDiagnostic defers cleanup of a resultless failure until stderr
// has been flushed. Output failure leaves the original evidence intact.
type AfterDiagnostic struct {
	Cause     error
	Delivered func() error
}

func (e *AfterDiagnostic) Error() string { return e.Cause.Error() }
func (e *AfterDiagnostic) Unwrap() error { return e.Cause }

func Status(stderr io.Writer, err error) int {
	if err == nil {
		return 0
	}
	var f *Failure
	if !errors.As(err, &f) {
		f = &Failure{1, "SERVICE", "Command failed."}
		if errors.Is(err, context.Canceled) {
			f = &Failure{130, "INTERRUPTED", "Command interrupted."}
		}
	}
	var delivery *AfterDiagnostic
	if writeAndFlush(stderr, []byte(f.Error()+"\n")) == nil && errors.As(err, &delivery) {
		if cleanup := delivery.Delivered(); cleanup != nil {
			Status(stderr, cleanup)
		}
	}
	return f.Exit
}

type Handler func(context.Context, Input) error

var validators = map[string][]func(Input) error{}

// RegisterValidator adds command-specific preflight checks before service gating.
func RegisterValidator(path string, fn func(Input) error) {
	if !slices.ContainsFunc(commands, func(c command) bool { return c.path == path }) {
		panic("unknown command " + path)
	}
	validators[path] = append(validators[path], fn)
}

func NewRoot(g Gates, handlers map[string]Handler) *cobra.Command {
	nodes := map[string]*cobra.Command{}
	add := func(path string, spec command) *cobra.Command {
		parent, name, _ := strings.Cut(path, " ")
		if name == "" {
			name = parent
			parent = ""
		}
		if path == "" {
			name = "tidal"
		}
		// Parse leaf options ourselves to reject repeats, preserve opaque values
		// (even "--help" as a value) and apply conflicts before opening adapters.
		cmd := &cobra.Command{Use: name, SuggestionsMinimumDistance: 2, Args: cobra.ArbitraryArgs, DisableFlagParsing: true, SilenceErrors: true, SilenceUsage: true}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			streams := Streams{cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()}
			if spec.path == "" {
				if len(args) == 0 || len(args) == 1 && isHelp(args[0]) {
					return showHelp(streams.Out, path)
				}
				return unknown(cmd, args[0])
			}
			in, wantHelp, err := spec.parse(args)
			if err != nil {
				return err
			}
			if wantHelp {
				return showHelp(streams.Out, path)
			}
			for _, validate := range validators[path] {
				if err := validate(in); err != nil {
					return err
				}
			}
			if err := g.Check(in); err != nil {
				return err
			}
			if handlers[path] == nil {
				return unavailable(path)
			}
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			in.Streams = streams
			return handlers[path](cmd.Context(), in)
		}
		nodes[path] = cmd
		if path != "" {
			nodes[parent].AddCommand(cmd)
		}
		return cmd
	}
	root := add("", command{})
	for _, c := range commands {
		if group, _, ok := strings.Cut(c.path, " "); ok && nodes[group] == nil {
			add(group, command{})
		}
		add(c.path, c)
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetHelpCommand(&cobra.Command{Use: "help", DisableFlagParsing: true, RunE: func(cmd *cobra.Command, args []string) error {
		path := ""
		if len(args) > 0 && isHelp(args[len(args)-1]) {
			args = args[:len(args)-1]
		}
		for _, arg := range args {
			next := strings.TrimSpace(path + " " + arg)
			if nodes[next] == nil || arg == "" || strings.Contains(arg, " ") {
				return unknown(nodes[path], arg)
			}
			path = next
		}
		return showHelp(cmd.OutOrStdout(), path)
	}})
	return root
}

func isHelp(s string) bool { return s == "-h" || s == "--help" }
func showHelp(out io.Writer, path string) error {
	return writeAndFlush(out, []byte(help(path)))
}
func unknown(cmd *cobra.Command, arg string) error {
	suggestion := cmd.CommandPath()
	if names := cmd.SuggestionsFor(arg); len(names) > 0 {
		suggestion += " " + names[0]
	}
	return Fail(2, "UNKNOWN_COMMAND", fmt.Sprintf("Unknown %s. Try %s --help.", Quote(arg), suggestion))
}

// Execute isolates Cobra from the composition root and accepts only public paths.
func Execute(ctx context.Context, g Gates, handlers map[string]Handler, s Streams, args []string) error {
	root := NewRoot(g, handlers)
	if len(args) > 0 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		return unknown(root, args[0])
	}
	root.SetIn(s.In)
	root.SetOut(s.Out)
	root.SetErr(s.Err)
	root.SetArgs(append([]string{}, args...))
	return root.ExecuteContext(ctx)
}
