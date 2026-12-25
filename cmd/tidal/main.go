// Command tidal wires the terminal to the application and its adapters.
package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tidal-cli/internal/cli"
)

// Adapters are opened by the selected handler only. Profile is empty for the
// normal XDG location. Call OnClose as soon as a resource is acquired.
type runtime struct {
	Profile string
	Now     func() time.Time
	HTTP    *http.Client
	BaseURL string
	Secrets interface {
		Get(service, user string) (string, error)
		Set(service, user, value string) error
		Delete(service, user string) error
	}
	Gates   cli.Gates
	closers []io.Closer
}

func (rt *runtime) OnClose(c io.Closer) { rt.closers = append(rt.closers, c) }

type handler func(context.Context, *runtime, cli.Input) error

var registered = map[string]handler{}

func register(path string, h handler) {
	if registered[path] != nil || h == nil {
		panic("invalid handler registration: " + path)
	}
	registered[path] = h
}

func run(ctx context.Context, rt *runtime, s cli.Streams, args []string) int {
	handlers := map[string]cli.Handler{}
	for path, h := range registered {
		handlers[path] = func(ctx context.Context, in cli.Input) error { return h(ctx, rt, in) }
	}
	err := cli.Execute(ctx, rt.Gates, handlers, s, args)
	for i := len(rt.closers) - 1; i >= 0; i-- {
		if closeErr := rt.closers[i].Close(); err == nil {
			err = closeErr
		}
	}
	rt.closers = nil
	return cli.Status(s.Err, err)
}

func process(rt *runtime, args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, rt, cli.Streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}, args)
}

func main() {
	os.Exit(process(&runtime{Now: time.Now, Gates: buildPolicy()}, os.Args[1:]))
}
