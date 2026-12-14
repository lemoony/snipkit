package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"emperror.dev/errors"
	"github.com/phuslu/log"
)

const mcpGitTimeout = 30 * time.Second

// commitSnippetFile commits exactly the given file in its git work tree. The write itself is never undone: if no
// commit can be created, the result says why.
func commitSnippetFile(ctx context.Context, path, action, title string) *mcpGitResult {
	if path == "" {
		return &mcpGitResult{Skipped: "the snippet is not stored in a file"}
	}

	ctx, cancel := context.WithTimeout(ctx, mcpGitTimeout)
	defer cancel()

	dir := filepath.Dir(path)
	file := filepath.Base(path)

	if out, err := runGit(ctx, dir, "rev-parse", "--is-inside-work-tree"); err != nil || out != "true" {
		return &mcpGitResult{Skipped: fmt.Sprintf("%s is not inside a git work tree", dir)}
	}

	if _, err := runGit(ctx, dir, "add", "--", file); err != nil {
		return gitSkipped(err)
	}

	message := fmt.Sprintf("snipkit mcp: %s %s", action, title)
	if _, err := runGit(ctx, dir, "commit", "-m", message, "--", file); err != nil {
		return gitSkipped(err)
	}

	hash, err := runGit(ctx, dir, "rev-parse", "--short", "HEAD")
	if err != nil {
		return &mcpGitResult{Committed: true}
	}
	return &mcpGitResult{Committed: true, Commit: hash}
}

func gitSkipped(err error) *mcpGitResult {
	log.Warn().Err(err).Msg("Failed to commit snippet")
	return &mcpGitResult{Skipped: err.Error()}
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	//nolint:gosec // arguments are fixed git subcommands and the path of the snippet file
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		details := strings.TrimSpace(stderr.String())
		if details == "" {
			details = strings.TrimSpace(stdout.String())
		}
		return "", errors.Errorf("git %s failed: %s (%s)", args[0], details, err.Error())
	}
	return strings.TrimSpace(stdout.String()), nil
}
