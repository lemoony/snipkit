package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/lemoony/snipkit/internal/config"
	"github.com/lemoony/snipkit/internal/config/configtest"
	"github.com/lemoony/snipkit/internal/managers"
	"github.com/lemoony/snipkit/internal/managers/fslibrary"
	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/utils/system"
	"github.com/lemoony/snipkit/internal/utils/testutil"
	"github.com/lemoony/snipkit/internal/utils/testutil/mockutil"
	managerMocks "github.com/lemoony/snipkit/mocks/managers"
	uiMocks "github.com/lemoony/snipkit/mocks/ui"
)

const mcpTestSnippetContent = `# ${HOST} Name: Host
# ${HOST} Description: The host to connect to
# ${USER} Name: User
# ${USER} Default: root
# ${PW} Type: PASSWORD
# ${PW} Default: secret
# @preset lab Description: The lab machine
# @preset lab: HOST=lab-01, USER=admin
ssh ${USER}@${HOST}`

var mcpTestSnippets = []model.Snippet{
	testutil.TestSnippet{ID: "id-ssh", Title: "SSH into host", Tags: []string{"ssh", "remote"}, Language: model.LanguageBash, Content: mcpTestSnippetContent},
	testutil.TestSnippet{ID: "id-docker", Title: "Docker prune", Tags: []string{"docker"}, Language: model.LanguageBash, Content: "docker system prune -f"},
	testutil.TestSnippet{ID: "id-yaml", Title: "Kube config", Tags: []string{}, Language: model.LanguageYAML, Content: "apiVersion: v1 # docker"},
}

func mockManager(key model.ManagerKey, snippets []model.Snippet) *managerMocks.Manager {
	manager := managerMocks.Manager{}
	manager.On("Key").Return(key)
	manager.On("GetSnippets").Return(snippets)
	return &manager
}

func newMCPTestApp(t *testing.T, mcpConfig config.MCPConfig, m ...managers.Manager) *appImpl {
	t.Helper()
	tui := uiMocks.TUI{}
	tui.On(mockutil.ApplyConfig, mock.Anything, mock.Anything).Return()

	cfg := configtest.NewTestConfig().Config
	cfg.MCP = mcpConfig
	return NewApp(WithTUI(&tui), WithConfig(cfg), withManager(m...)).(*appImpl)
}

func connectMCP(t *testing.T, a *appImpl) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()

	serverSession, err := a.newMCPServer("test").Connect(ctx, serverTransport, nil)
	assert.NoError(t, err)

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	assert.NoError(t, err)

	t.Cleanup(func() {
		_ = clientSession.Close()
		_ = serverSession.Wait()
	})
	return clientSession
}

func callTool[T any](t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) T {
	t.Helper()
	res := callToolRaw(t, cs, name, args)
	if !assert.False(t, res.IsError, "tool %s returned an error: %v", name, toolText(res)) {
		var zero T
		return zero
	}
	var out T
	bytes, err := json.Marshal(res.StructuredContent)
	assert.NoError(t, err)
	assert.NoError(t, json.Unmarshal(bytes, &out))
	return out
}

func callToolRaw(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	assert.NoError(t, err)
	return res
}

func assertToolError(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, contains string) {
	t.Helper()
	res := callToolRaw(t, cs, name, args)
	assert.True(t, res.IsError)
	assert.Contains(t, toolText(res), contains)
}

func toolText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	assert.NoError(t, err)
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

func Test_MCP_ListTools_default(t *testing.T) {
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{}, mockManager("pet", mcpTestSnippets)))
	assert.Equal(t, []string{"get_snippet", "list_snippets", "peek_snippet", "render_snippet", "search_snippets"}, toolNames(t, cs))
}

func Test_MCP_ListTools_allEnabled(t *testing.T) {
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowExec: true, AllowWrite: true}, mockManager("pet", mcpTestSnippets)))
	assert.Equal(t, []string{
		"adapt_snippet", "edit_snippet", "exec_snippet", "get_snippet", "list_snippets", "peek_snippet", "render_snippet",
		"save_snippet", "search_snippets", "set_peek",
	}, toolNames(t, cs))
}

func Test_MCP_ListSnippets(t *testing.T) {
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{},
		mockManager("pet", mcpTestSnippets[:2]),
		mockManager("snippetslab", mcpTestSnippets[2:]),
	))

	all := callTool[mcpSnippetList](t, cs, mcpToolListSnippets, nil)
	assert.Equal(t, 3, all.Total)
	assert.False(t, all.Truncated)
	assert.Equal(t, mcpSnippetSummary{
		ID: "id-ssh", Title: "SSH into host", Tags: []string{"ssh", "remote"}, Language: "bash", Manager: "pet",
		Parameters: []string{"HOST", "USER", "PW"}, PeekStatus: peekStatusMissing,
	}, all.Snippets[0])
	assert.Equal(t, "yaml", all.Snippets[2].Language)
	assert.Equal(t, []string{}, all.Snippets[2].Parameters)

	byTag := callTool[mcpSnippetList](t, cs, mcpToolListSnippets, map[string]any{"tag": "DOCKER"})
	assert.Equal(t, 1, byTag.Total)
	assert.Equal(t, "id-docker", byTag.Snippets[0].ID)

	byManager := callTool[mcpSnippetList](t, cs, mcpToolListSnippets, map[string]any{"manager": "snippetslab"})
	assert.Equal(t, 1, byManager.Total)
	assert.Equal(t, "id-yaml", byManager.Snippets[0].ID)

	limited := callTool[mcpSnippetList](t, cs, mcpToolListSnippets, map[string]any{"limit": 2})
	assert.Equal(t, 3, limited.Total)
	assert.Len(t, limited.Snippets, 2)
	assert.True(t, limited.Truncated)
}

func Test_MCP_SearchSnippets(t *testing.T) {
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{}, mockManager("pet", mcpTestSnippets)))

	// title match ranks before content match
	result := callTool[mcpSnippetList](t, cs, mcpToolSearchSnippets, map[string]any{"query": "Docker"})
	assert.Equal(t, 2, result.Total)
	assert.Equal(t, "id-docker", result.Snippets[0].ID)
	assert.Equal(t, "id-yaml", result.Snippets[1].ID)

	// all words must match (tag + content)
	result = callTool[mcpSnippetList](t, cs, mcpToolSearchSnippets, map[string]any{"query": "remote ssh"})
	assert.Equal(t, 1, result.Total)
	assert.Equal(t, "id-ssh", result.Snippets[0].ID)

	result = callTool[mcpSnippetList](t, cs, mcpToolSearchSnippets, map[string]any{"query": "nothing-matches"})
	assert.Equal(t, 0, result.Total)
	assert.Equal(t, []mcpSnippetSummary{}, result.Snippets)

	assertToolError(t, cs, mcpToolSearchSnippets, map[string]any{"query": "  "}, "query must not be empty")
}

func Test_MCP_GetSnippet(t *testing.T) {
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{}, mockManager("pet", mcpTestSnippets)))

	details := callTool[mcpSnippetDetails](t, cs, mcpToolGetSnippet, map[string]any{"id": "id-ssh"})
	assert.Equal(t, mcpTestSnippetContent, details.Content)
	assert.Equal(t, "pet", details.Manager)
	assert.Equal(t, []mcpParameter{
		{Key: "HOST", Name: "Host", Description: "The host to connect to", Type: "TEXT"},
		{Key: "USER", Name: "User", Default: "root", Type: "TEXT"},
		{Key: "PW", Name: "PW", Default: mcpRedactedValue, Type: "PASSWORD"},
	}, details.Parameters)
	assert.Equal(t, []mcpPreset{
		{Name: "lab", Description: "The lab machine", Values: map[string]string{"HOST": "lab-01", "USER": "admin"}},
	}, details.Presets)
	assert.Empty(t, details.Warnings)

	assertToolError(t, cs, mcpToolGetSnippet, map[string]any{"id": "unknown"}, "Snippet with ID not found")
}

func Test_MCP_RenderSnippet(t *testing.T) {
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{}, mockManager("pet", mcpTestSnippets)))

	out := callTool[mcpRenderOutput](t, cs, mcpToolRenderSnippet, map[string]any{
		"id": "id-ssh", "values": map[string]any{"HOST": "example.com"},
	})
	assert.Contains(t, out.Command, "HOST=\"example.com\"\n")
	assert.Contains(t, out.Command, "USER=\"root\"\n")
	assert.Equal(t, map[string]string{"HOST": "example.com", "USER": "root", "PW": mcpRedactedValue}, out.Values)

	// preset values with explicit override
	out = callTool[mcpRenderOutput](t, cs, mcpToolRenderSnippet, map[string]any{
		"id": "id-ssh", "preset": "lab", "values": map[string]any{"USER": "me"},
	})
	assert.Equal(t, map[string]string{"HOST": "lab-01", "USER": "me", "PW": mcpRedactedValue}, out.Values)

	assertToolError(t, cs, mcpToolRenderSnippet, map[string]any{"id": "id-ssh"}, "missing values for parameters: HOST")
	assertToolError(t, cs, mcpToolRenderSnippet, map[string]any{
		"id": "id-ssh", "values": map[string]any{"HOST": "x", "NOPE": "y"},
	}, "unknown parameters: NOPE")
	assertToolError(t, cs, mcpToolRenderSnippet, map[string]any{"id": "id-ssh", "preset": "prod"}, "preset not found")
}

func Test_MCP_RenderSnippet_replaceMode(t *testing.T) {
	a := newMCPTestApp(t, config.MCPConfig{}, mockManager("pet", mcpTestSnippets))
	a.config.Script.ParameterMode = config.ParameterModeReplace
	cs := connectMCP(t, a)

	out := callTool[mcpRenderOutput](t, cs, mcpToolRenderSnippet, map[string]any{"id": "id-ssh", "preset": "lab"})
	assert.Equal(t, "ssh admin@lab-01", out.Command)
}

func Test_MCP_ExecSnippet(t *testing.T) {
	snippets := []model.Snippet{
		testutil.TestSnippet{ID: "id-echo", Title: "Echo", Content: "# ${MSG} Name: Message\necho \"out:${MSG}\"; echo \"err\" >&2; exit 3"},
	}
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowExec: true}, mockManager("pet", snippets)))

	out := callTool[mcpExecOutput](t, cs, mcpToolExecSnippet, map[string]any{"id": "id-echo", "values": map[string]any{"MSG": "hi"}})
	assert.Equal(t, 3, out.ExitCode)
	assert.Equal(t, "out:hi\n", out.Stdout)
	assert.Equal(t, "err\n", out.Stderr)
	assert.False(t, out.TimedOut)
	assert.False(t, out.StdoutTruncated)

	assertToolError(t, cs, mcpToolExecSnippet, map[string]any{"id": "id-echo"}, "missing values for parameters: MSG")
}

func Test_resolveParameterValues_errors(t *testing.T) {
	_, err := resolveParameterValues(mcpTestSnippets[0], map[string]string{"X": "1"}, "")
	assert.ErrorIs(t, err, ErrUnknownParameters)
	_, err = resolveParameterValues(mcpTestSnippets[0], nil, "")
	assert.ErrorIs(t, err, ErrMissingParameters)
	assert.Equal(t, "missing values for parameters: HOST", err.Error())
}

func Test_MCP_ExecSnippet_disabled(t *testing.T) {
	a := newMCPTestApp(t, config.MCPConfig{}, mockManager("pet", mcpTestSnippets))
	_, _, err := a.mcpExecSnippet(context.Background(), nil, mcpValuesInput{ID: "id-docker"})
	assert.ErrorContains(t, err, "mcp.allowExec")
}

func Test_executeScriptCaptured_truncatesOutput(t *testing.T) {
	result, err := executeScriptCaptured(context.Background(), "printf '0123456789'; printf 'abcdef' >&2", "/bin/sh", time.Minute, 4)
	assert.NoError(t, err)
	assert.Equal(t, "0123", result.stdout)
	assert.Equal(t, "abcd", result.stderr)
	assert.True(t, result.stdoutTruncated)
	assert.True(t, result.stderrTruncated)
	assert.Equal(t, 0, result.exitCode)
}

func Test_executeScriptCaptured_timeout(t *testing.T) {
	result, err := executeScriptCaptured(context.Background(), "echo start; sleep 10", "/bin/sh", 200*time.Millisecond, 1024)
	assert.NoError(t, err)
	assert.True(t, result.timedOut)
	assert.Equal(t, "start\n", result.stdout)
	assert.NotEqual(t, 0, result.exitCode)
	assert.Less(t, result.duration, 5*time.Second)
}

func Test_executeScriptCaptured_doesNotReadStdin(t *testing.T) {
	result, err := executeScriptCaptured(context.Background(), "cat; echo done", "/bin/sh", 5*time.Second, 1024)
	assert.NoError(t, err)
	assert.Equal(t, "done\n", result.stdout)
	assert.False(t, result.timedOut)
}

func Test_executeScriptCaptured_unknownShell(t *testing.T) {
	_, err := executeScriptCaptured(context.Background(), "echo", "/does/not/exist", time.Second, 1024)
	assert.Error(t, err)
}

func newFsLibraryManager(t *testing.T) (*fslibrary.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	manager, err := fslibrary.NewManager(
		fslibrary.WithSystem(system.NewSystem()),
		fslibrary.WithConfig(fslibrary.Config{Enabled: true, LibraryPath: []string{dir}, SuffixRegex: []string{".sh"}}),
	)
	assert.NoError(t, err)
	return manager, dir
}

func Test_MCP_SaveEditAdapt(t *testing.T) {
	fsManager, dir := newFsLibraryManager(t)
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowWrite: true}, fsManager))

	saved := callTool[mcpWriteOutput](t, cs, mcpToolSaveSnippet, map[string]any{
		"title":   "Greet",
		"content": "# ${NAME} Name: Name\n# ${TOKEN} Type: PASSWORD\necho \"hello ${NAME}\"\n",
	})
	assert.Equal(t, mcpActionCreate, saved.Action)
	assert.Equal(t, "fslibrary", saved.Manager)
	assert.Equal(t, filepath.Join(dir, "greet.sh"), saved.Path)
	assert.Equal(t, "Greet", saved.Title)
	assert.Len(t, saved.Parameters, 2)
	assert.Nil(t, saved.Git)

	// edit returns re-parsed parameters and warnings
	edited := callTool[mcpWriteOutput](t, cs, mcpToolEditSnippet, map[string]any{
		"id":      saved.ID,
		"content": "# ${NAME} Name: Name\n# ${NAME} Nam: typo\n# ${TOKEN} Type: PASSWORD\necho \"hi ${NAME}\"\n",
	})
	assert.Equal(t, saved.ID, edited.ID)
	assert.Equal(t, "Greet", edited.Title)
	// line numbers refer to the file including the title header
	assert.Equal(t, []string{`line 6: not a valid parameter comment: "# ${NAME} Nam: typo"`}, edited.Warnings)

	// adapt adds a preset which can be used for rendering
	adapted := callTool[mcpWriteOutput](t, cs, mcpToolAdaptSnippet, map[string]any{
		"id": saved.ID, "preset_name": "world", "values": map[string]any{"NAME": "World, again"}, "description": "Greets the world",
	})
	assert.Equal(t, []mcpPreset{
		{Name: "world", Description: "Greets the world", Values: map[string]string{"NAME": "World, again"}},
	}, adapted.Presets)

	contents, err := os.ReadFile(saved.Path)
	assert.NoError(t, err)
	assert.Contains(t, string(contents), "# @preset world Description: Greets the world\n# @preset world: NAME=World\\, again\n")

	rendered := callTool[mcpRenderOutput](t, cs, mcpToolRenderSnippet, map[string]any{
		"id": saved.ID, "preset": "world", "values": map[string]any{"TOKEN": "t0ken"},
	})
	assert.Contains(t, rendered.Command, "NAME=\"World, again\"")
	assert.Equal(t, mcpRedactedValue, rendered.Values["TOKEN"])

	// updating keeps the description if omitted
	adapted = callTool[mcpWriteOutput](t, cs, mcpToolAdaptSnippet, map[string]any{
		"id": saved.ID, "preset_name": "world", "values": map[string]any{"NAME": "Earth"},
	})
	assert.Equal(t, "Greets the world", adapted.Presets[0].Description)
	assert.Equal(t, "Earth", adapted.Presets[0].Values["NAME"])
}

func Test_MCP_WriteErrors(t *testing.T) {
	fsManager, dir := newFsLibraryManager(t)
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "a.sh"), []byte("# ${PW} Type: PASSWORD\necho ${PW}\n"), 0o600))
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowWrite: true}, fsManager, mockManager("pet", mcpTestSnippets)))
	fsID := fsManager.GetSnippets()[0].GetID()

	assertToolError(t, cs, mcpToolSaveSnippet, map[string]any{"title": "x", "content": "echo", "filename": "../x.sh"}, "outside of the file system library")
	assertToolError(t, cs, mcpToolSaveSnippet, map[string]any{"title": "x", "content": "echo", "manager": "pet"}, "manager pet is read-only")
	assertToolError(t, cs, mcpToolSaveSnippet, map[string]any{"title": "x", "content": "echo", "manager": "masscode"}, "manager is not configured")
	assertToolError(t, cs, mcpToolEditSnippet, map[string]any{"id": "id-ssh", "content": "echo"}, "manager pet is read-only")
	assertToolError(t, cs, mcpToolEditSnippet, map[string]any{"id": fsID}, "nothing to update")
	assertToolError(t, cs, mcpToolAdaptSnippet, map[string]any{"id": "id-ssh", "preset_name": "x", "values": map[string]any{"HOST": "h"}}, "manager pet is read-only")
	assertToolError(t, cs, mcpToolAdaptSnippet, map[string]any{"id": fsID, "preset_name": "x", "values": map[string]any{"PW": "secret"}}, "PASSWORD")
	assertToolError(t, cs, mcpToolAdaptSnippet, map[string]any{"id": fsID, "preset_name": "x", "values": map[string]any{"NOPE": "v"}}, "unknown parameters: NOPE")
	assertToolError(t, cs, mcpToolAdaptSnippet, map[string]any{"id": fsID, "preset_name": "bad name", "values": map[string]any{"PW": "v"}}, "invalid preset name")
	assertToolError(t, cs, mcpToolAdaptSnippet, map[string]any{"id": fsID, "preset_name": "x", "values": map[string]any{}}, "values must not be empty")

	contents, _ := os.ReadFile(filepath.Join(dir, "a.sh"))
	assert.NotContains(t, string(contents), "@preset")
}

func setupGitTestEnv(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	emptyConfig := filepath.Join(t.TempDir(), "gitconfig")
	assert.NoError(t, os.WriteFile(emptyConfig, []byte{}, 0o600))
	t.Setenv("GIT_CONFIG_GLOBAL", emptyConfig)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(context.Background(), dir, args...)
	assert.NoError(t, err)
	return out
}

func Test_MCP_GitCommit(t *testing.T) {
	setupGitTestEnv(t)
	fsManager, dir := newFsLibraryManager(t)
	gitOutput(t, dir, "init", "-q")

	// an unrelated staged file must not be part of the commit
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("x"), 0o600))
	gitOutput(t, dir, "add", "unrelated.txt")

	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowWrite: true, GitCommit: true}, fsManager))

	saved := callTool[mcpWriteOutput](t, cs, mcpToolSaveSnippet, map[string]any{"title": "Hello", "content": "# ${A} Name: A\necho hi\n"})
	assert.True(t, saved.Git.Committed, saved.Git.Skipped)
	assert.NotEmpty(t, saved.Git.Commit)
	assert.Equal(t, "snipkit mcp: create Hello", gitOutput(t, dir, "log", "-1", "--format=%s"))
	assert.Equal(t, "hello.sh", gitOutput(t, dir, "show", "--name-only", "--format=", "HEAD"))
	assert.Equal(t, "A  unrelated.txt", gitOutput(t, dir, "status", "--porcelain"))

	adapted := callTool[mcpWriteOutput](t, cs, mcpToolAdaptSnippet, map[string]any{"id": saved.ID, "preset_name": "p", "values": map[string]any{"A": "1"}})
	assert.True(t, adapted.Git.Committed, adapted.Git.Skipped)
	assert.Equal(t, "snipkit mcp: adapt Hello", gitOutput(t, dir, "log", "-1", "--format=%s"))

	// no changes: the write succeeds but the commit is skipped with a reason
	edited := callTool[mcpWriteOutput](t, cs, mcpToolEditSnippet, map[string]any{"id": saved.ID, "title": "Hello"})
	assert.False(t, edited.Git.Committed)
	assert.Contains(t, edited.Git.Skipped, "git commit failed")
}

func Test_MCP_GitCommit_notARepository(t *testing.T) {
	setupGitTestEnv(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", os.TempDir())
	fsManager, dir := newFsLibraryManager(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))

	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowWrite: true, GitCommit: true}, fsManager))
	saved := callTool[mcpWriteOutput](t, cs, mcpToolSaveSnippet, map[string]any{"title": "Hello", "content": "echo hi\n"})
	assert.FileExists(t, saved.Path)
	assert.False(t, saved.Git.Committed)
	assert.Contains(t, saved.Git.Skipped, "is not inside a git work tree")
}

func Test_commitSnippetFile_noPath(t *testing.T) {
	assert.Equal(t, &mcpGitResult{Skipped: "the snippet is not stored in a file"}, commitSnippetFile(context.Background(), "", "edit", "x"))
}

func Test_ServeMCP_cancelledContext(t *testing.T) {
	a := newMCPTestApp(t, config.MCPConfig{}, mockManager("pet", mcpTestSnippets))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.NotPanics(t, func() {
		a.ServeMCP(ctx, "test")
	})
}

const peekTestContent = "#!/bin/bash\n# ${HOST} Name: Host\n# @preset lab: HOST=lab\nping -c1 ${HOST}\n"

func setupPeekTest(t *testing.T) (*mcp.ClientSession, string) {
	t.Helper()
	fsManager, dir := newFsLibraryManager(t)
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "ping.sh"), []byte(peekTestContent), 0o600))
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowWrite: true}, fsManager))
	return cs, fsManager.GetSnippets()[0].GetID()
}

func Test_MCP_PeekSnippet(t *testing.T) {
	cs, id := setupPeekTest(t)
	content := peekTestContent

	peek := callTool[mcpPeekOutput](t, cs, mcpToolPeekSnippet, map[string]any{"id": id})
	assert.Nil(t, peek.Peek)
	assert.Equal(t, peekStatusMissing, peek.PeekStatus)
	assert.Equal(t, modeLine, peek.Mode)
	assert.Equal(t, "code", peek.Kind)
	assert.Equal(t, time.Now().Format("2006-01-02"), peek.Date)
	assert.Equal(t, 4, peek.Lines)
	assert.Equal(t, len(content), peek.SizeBytes)
	assert.Equal(t, fmt.Sprintf("%d B", len(content)), peek.Size)
	assert.Len(t, peek.Presets, 1)

	written := callTool[mcpWriteOutput](t, cs, mcpToolSetPeek, map[string]any{
		"id": id, "summary": "Pings a host once.", "purpose": "Check reachability", "risk": "read-only",
		"keywords": []string{"ping", "network"},
	})
	assert.Equal(t, mcpActionPeek, written.Action)

	peek = callTool[mcpPeekOutput](t, cs, mcpToolPeekSnippet, map[string]any{"id": id})
	assert.Equal(t, peekStatusCurrent, peek.PeekStatus)
	assert.Equal(t, modePeek, peek.Mode)
	assert.Equal(t, "Check reachability", peek.Peek.Purpose)
	assert.Equal(t, []string{"ping", "network"}, peek.Peek.Keywords)

	// partial update keeps other fields
	callTool[mcpWriteOutput](t, cs, mcpToolSetPeek, map[string]any{"id": id, "risk": "changes-system"})
	list := callTool[mcpSnippetList](t, cs, mcpToolListSnippets, nil)
	assert.Equal(t, "Check reachability", list.Snippets[0].Purpose)
	assert.Equal(t, "changes-system", list.Snippets[0].Risk)
	assert.Equal(t, peekStatusCurrent, list.Snippets[0].PeekStatus)

	// search matches the text of a current peek
	found := callTool[mcpSnippetList](t, cs, mcpToolSearchSnippets, map[string]any{"query": "reachability"})
	assert.Equal(t, 1, found.Total)

	assertToolError(t, cs, mcpToolSetPeek, map[string]any{"id": id, "risk": "yolo"}, "risk must be one of")
	assertToolError(t, cs, mcpToolPeekSnippet, map[string]any{"id": "unknown"}, "Snippet with ID not found")
}

func Test_MCP_PeekSnippet_outdated(t *testing.T) {
	cs, id := setupPeekTest(t)
	callTool[mcpWriteOutput](t, cs, mcpToolSetPeek, map[string]any{"id": id, "purpose": "Check reachability", "risk": "read-only"})

	// any change of the file makes the peek outdated: it is not returned, listed or searched anymore
	details := callTool[mcpSnippetDetails](t, cs, mcpToolGetSnippet, map[string]any{"id": id})
	changed := strings.Replace(details.Content, "ping -c1", "ping -c5", 1)
	callTool[mcpWriteOutput](t, cs, mcpToolEditSnippet, map[string]any{"id": id, "content": changed})

	details = callTool[mcpSnippetDetails](t, cs, mcpToolGetSnippet, map[string]any{"id": id})
	assert.Nil(t, details.Peek)
	assert.Equal(t, peekStatusOutdated, details.PeekStatus)

	peek := callTool[mcpPeekOutput](t, cs, mcpToolPeekSnippet, map[string]any{"id": id})
	assert.Nil(t, peek.Peek)
	assert.Equal(t, peekStatusOutdated, peek.PeekStatus)
	assert.Equal(t, modeLine, peek.Mode)

	list := callTool[mcpSnippetList](t, cs, mcpToolListSnippets, nil)
	assert.Empty(t, list.Snippets[0].Purpose)
	assert.Empty(t, list.Snippets[0].Risk)
	assert.Equal(t, peekStatusOutdated, list.Snippets[0].PeekStatus)

	found := callTool[mcpSnippetList](t, cs, mcpToolSearchSnippets, map[string]any{"query": "reachability"})
	assert.Equal(t, 0, found.Total)

	// set_peek recomputes the hash for the current file
	callTool[mcpWriteOutput](t, cs, mcpToolSetPeek, map[string]any{"id": id})
	peek = callTool[mcpPeekOutput](t, cs, mcpToolPeekSnippet, map[string]any{"id": id})
	assert.Equal(t, peekStatusCurrent, peek.PeekStatus)
	assert.Equal(t, "Check reachability", peek.Peek.Purpose)
}

func Test_validPeek_unverified(t *testing.T) {
	peek, status := validPeek("# @peek purpose: x\necho")
	assert.Nil(t, peek)
	assert.Equal(t, peekStatusUnverified, status)
}

func Test_MCP_SetPeek_readOnlyManager(t *testing.T) {
	cs := connectMCP(t, newMCPTestApp(t, config.MCPConfig{AllowWrite: true}, mockManager("pet", mcpTestSnippets)))
	assertToolError(t, cs, mcpToolSetPeek, map[string]any{"id": "id-ssh", "purpose": "x"}, "manager pet is read-only")

	peek := callTool[mcpPeekOutput](t, cs, mcpToolPeekSnippet, map[string]any{"id": "id-ssh"})
	assert.Empty(t, peek.Date)
	assert.Equal(t, mcpRedactedValue, peek.Parameters[2].Default)
}

func Test_humanSize(t *testing.T) {
	assert.Equal(t, "0 B", humanSize(0))
	assert.Equal(t, "1023 B", humanSize(1023))
	assert.Equal(t, "1.0 KB", humanSize(1024))
	assert.Equal(t, "1.5 MB", humanSize(1536*1024))
}
