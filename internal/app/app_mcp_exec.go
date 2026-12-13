package app

import (
	"bytes"
	"context"
	"os/exec"
	"time"

	"emperror.dev/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/phuslu/log"
)

const (
	mcpExecTimeout        = 60 * time.Second
	mcpExecWaitDelay      = 2 * time.Second
	mcpExecMaxOutputBytes = 64 * 1024
)

type mcpExecOutput struct {
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	ExitCode        int               `json:"exit_code"`
	Stdout          string            `json:"stdout"`
	Stderr          string            `json:"stderr"`
	StdoutTruncated bool              `json:"stdout_truncated"`
	StderrTruncated bool              `json:"stderr_truncated"`
	TimedOut        bool              `json:"timed_out"`
	DurationMs      int64             `json:"duration_ms"`
	Values          map[string]string `json:"values" jsonschema:"the parameter values used; PASSWORD values are redacted"`
}

type mcpExecResult struct {
	stdout          string
	stderr          string
	stdoutTruncated bool
	stderrTruncated bool
	exitCode        int
	timedOut        bool
	duration        time.Duration
}

func (a *appImpl) mcpExecSnippet(ctx context.Context, _ *mcp.CallToolRequest, in mcpValuesInput) (*mcp.CallToolResult, mcpExecOutput, error) {
	if !a.config.MCP.AllowExec {
		return nil, mcpExecOutput{}, errors.New("executing snippets is disabled (set mcp.allowExec: true in the SnipKit config)")
	}

	s, err := a.findManagedSnippet(in.ID)
	if err != nil {
		return nil, mcpExecOutput{}, err
	}

	values, err := resolveParameterValues(s.snippet, in.Values, in.Preset)
	if err != nil {
		return nil, mcpExecOutput{}, err
	}

	script := s.snippet.Format(values, formatOptions(a.config.Script))
	log.Debug().Str("id", s.snippet.GetID()).Msg("Executing snippet via MCP")

	result, err := executeScriptCaptured(ctx, script, a.config.Script.Shell, mcpExecTimeout, mcpExecMaxOutputBytes)
	if err != nil {
		return nil, mcpExecOutput{}, err
	}

	return nil, mcpExecOutput{
		ID:              s.snippet.GetID(),
		Title:           s.snippet.GetTitle(),
		ExitCode:        result.exitCode,
		Stdout:          result.stdout,
		Stderr:          result.stderr,
		StdoutTruncated: result.stdoutTruncated,
		StderrTruncated: result.stderrTruncated,
		TimedOut:        result.timedOut,
		DurationMs:      result.duration.Milliseconds(),
		Values:          redactedValues(s.snippet.GetParameters(), values),
	}, nil
}

// executeScriptCaptured runs the script without a terminal. Stdin is not inherited (it is the MCP channel), output is
// captured up to maxBytes per stream and the process is killed after the timeout.
func executeScriptCaptured(ctx context.Context, script, configuredShell string, timeout time.Duration, maxBytes int) (*mcpExecResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	shell := detectShell(script, configuredShell)

	//nolint:gosec // executing the user's snippet is the purpose of this function
	cmd := exec.CommandContext(ctx, shell, "-c", script)
	cmd.WaitDelay = mcpExecWaitDelay

	stdout := &limitedBuffer{limit: maxBytes}
	stderr := &limitedBuffer{limit: maxBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return nil, errors.Wrapf(err, "failed to start shell %s", shell)
	}
	err := cmd.Wait()

	result := &mcpExecResult{
		stdout:          stdout.buf.String(),
		stderr:          stderr.buf.String(),
		stdoutTruncated: stdout.truncated,
		stderrTruncated: stderr.truncated,
		duration:        time.Since(start),
		timedOut:        errors.Is(ctx.Err(), context.DeadlineExceeded),
	}

	var exitErr *exec.ExitError
	switch {
	case err == nil:
		result.exitCode = 0
	case errors.As(err, &exitErr):
		result.exitCode = exitErr.ExitCode()
	default:
		log.Info().Err(err).Msg("Snippet execution failed")
		result.exitCode = -1
	}

	return result, nil
}

// limitedBuffer keeps the first limit bytes written to it and discards the rest.
type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	switch {
	case remaining <= 0:
		b.truncated = b.truncated || len(p) > 0
	case len(p) > remaining:
		b.buf.Write(p[:remaining])
		b.truncated = true
	default:
		b.buf.Write(p)
	}
	return len(p), nil
}
