package session

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestK01CallbackCleanup(t *testing.T) {
	for _, cancelled := range []bool{true, false} {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		host := listener.Addr().String()
		listener.Close()
		cfg := oauth2.Config{RedirectURL: "http://" + host + "/callback"}
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		code, verifier, err := callback(ctx, cfg, func(context.Context, string) error {
			if cancelled {
				cancel()
			}
			return nil
		})
		cancel()
		want := ErrLogin
		if cancelled {
			want = context.Canceled
		}
		if !errors.Is(err, want) || code != "" || verifier != "" {
			t.Error("unexpected callback outcome")
		}
		listener, err = net.Listen("tcp4", host)
		if err != nil {
			t.Fatal("listener still bound")
		}
		listener.Close()
	}
}
