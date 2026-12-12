package planlimits

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"go.kenn.io/kit/consolewindow"

	"go.kenn.io/agentsview/internal/stringutil"
)

const (
	// MaxOutputBytes caps the stdout read from one run. A source that prints
	// more is treated as broken instead of buffered without bound.
	MaxOutputBytes = 1 << 20
	// stderrExcerptBytes is how much of stderr is kept for status messages.
	stderrExcerptBytes = 2048
	// messageBytes bounds a status message.
	messageBytes = 300
	// waitDelay bounds how long a killed command may hold its pipes open
	// through a child it left behind.
	waitDelay = 2 * time.Second
)

// result is one finished run of an external command.
type result struct {
	stdout   []byte
	stderr   string
	exitCode int
	// startErr is set when the process could not run at all.
	startErr error
	timedOut bool
	overflow bool
}

// capWriter keeps at most limit bytes and cancels the run when a source
// prints more.
type capWriter struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	limit    int
	overflow bool
	cancel   context.CancelFunc
}

func (w *capWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.buf.Len()+len(p) > w.limit {
		w.overflow = true
		w.cancel()
		return 0, errors.New("limits output exceeds the size cap")
	}
	return w.buf.Write(p)
}

// excerptWriter keeps the first max bytes written and discards the rest.
type excerptWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (w *excerptWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if room := w.max - w.buf.Len(); room > 0 {
		w.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// runCommand runs argv directly, with no shell and no standard input, under
// its own timeout, and caps what it reads from stdout.
func runCommand(
	ctx context.Context, argv []string, timeout time.Duration, maxStdout int,
) result {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return result{startErr: errors.New("no command configured")}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stdout := &capWriter{limit: maxStdout, cancel: cancel}
	stderr := &excerptWriter{max: stderrExcerptBytes}
	cmd := consolewindow.CommandContext(runCtx, argv[0], argv[1:]...)
	cmd.Env = os.Environ()
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = waitDelay

	err := cmd.Run()
	res := result{stdout: stdout.buf.Bytes(), stderr: stderr.buf.String()}
	stdout.mu.Lock()
	res.overflow = stdout.overflow
	stdout.mu.Unlock()
	if res.overflow {
		return res
	}
	if err == nil {
		return res
	}
	if ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		res.timedOut = true
		return res
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && exitErr.ExitCode() >= 0 {
		res.exitCode = exitErr.ExitCode()
		return res
	}
	res.startErr = err
	return res
}

// excerpt reduces stderr to one short line for a status message.
func excerpt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return stringutil.SafeTruncate(s, messageBytes)
}

func withDetail(base, detail string) string {
	if detail = excerpt(detail); detail != "" {
		return fmt.Sprintf("%s: %s", base, detail)
	}
	return base
}
