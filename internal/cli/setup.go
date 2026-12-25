package cli

import (
	"context"
	"os"
	"strings"

	"golang.org/x/sys/unix"
	"tidal-cli/internal/session"
)

func init() {
	RegisterValidator("auth setup", func(in Input) error {
		if !AppOptions(in).Valid() {
			return in.syntax("INVALID_VALUE", "Supply a client ID, uppercase ISO country and optional HTTP loopback callback.")
		}
		return nil
	})
}

func AppOptions(in Input) session.App {
	return session.App{ClientID: in.Value("client-id"), Country: in.Value("country"), Redirect: in.Value("redirect")}
}

func RequireInteractive(in Input) error {
	fail := Fail(3, "INTERACTIVE", "Run tidal "+in.Path+" in an interactive terminal without redirection, --json or --no-prompt.")
	if in.Has("json") || in.Has("no-prompt") {
		return fail
	}
	for _, stream := range []any{in.Streams.In, in.Streams.Out, in.Streams.Err} {
		f, ok := stream.(*os.File)
		if !ok {
			return fail
		}
		if _, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS); err != nil {
			return fail
		}
	}
	return nil
}

// ReadAppSecret disables echo before displaying the prompt. A bounded poll
// lets an interrupt restore terminal settings even without a completed line.
func ReadAppSecret(ctx context.Context, in Input) (value string, err error) {
	if err := RequireInteractive(in); err != nil {
		return "", err
	}
	fd := int(in.Streams.In.(*os.File).Fd())
	prev, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return "", err
	}
	hidden := *prev
	hidden.Lflag &^= unix.ECHO | unix.ECHONL
	hidden.Lflag |= unix.ICANON
	if err := unix.IoctlSetTermios(fd, unix.TCSETSF, &hidden); err != nil {
		return "", err
	}
	defer func() {
		if restore := unix.IoctlSetTermios(fd, unix.TCSETSF, prev); restore != nil {
			value, err = "", restore
		}
	}()
	if err := writeAndFlush(in.Streams.Err, []byte("Client secret (hidden)\n")); err != nil {
		return "", err
	}
	line, err := terminalLine(ctx, fd)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(line) == "" {
		return "", Fail(3, "SECRET", "Enter the client secret at the hidden prompt.")
	}
	return line, nil
}

// Require a complete line, including the newline. EOF (even after a
// partial phrase) and oversized input cannot grant approval.
func terminalLine(ctx context.Context, fd int) (string, error) {
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for ctx.Err() == nil {
		n, err := unix.Poll(poll, 100)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return "", err
		}
		if n == 0 {
			continue
		}
		var buf [4096]byte
		n, err = unix.Read(fd, buf[:])
		if err != nil {
			return "", err
		}
		if n == 0 || n == len(buf) || buf[n-1] != '\n' {
			return "", nil
		}
		return string(buf[:n-1]), nil
	}
	return "", ctx.Err()
}

func Configured(in Input) error {
	return writeAndFlush(in.Streams.Out, []byte("Catalog configured · "+in.Value("country")+"\n"))
}
