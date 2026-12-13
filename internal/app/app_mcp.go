package app

import (
	"context"
	"log/slog"
	"os"

	"emperror.dev/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/phuslu/log"
)

const (
	mcpServerName = "snipkit"

	mcpToolListSnippets   = "list_snippets"
	mcpToolSearchSnippets = "search_snippets"
	mcpToolGetSnippet     = "get_snippet"
	mcpToolRenderSnippet  = "render_snippet"
	mcpToolExecSnippet    = "exec_snippet"
	mcpToolSaveSnippet    = "save_snippet"
	mcpToolEditSnippet    = "edit_snippet"
	mcpToolAdaptSnippet   = "adapt_snippet"

	mcpInstructions = `SnipKit gives access to the user's shell snippets. Use search_snippets or list_snippets to find a snippet, ` +
		`peek_snippet to understand it without reading the script, get_snippet to read it with its parameters and presets, ` +
		`and render_snippet to get the final command with all parameters substituted. exec_snippet, save_snippet, ` +
		`edit_snippet, adapt_snippet and set_peek are only available if the user enabled them in the SnipKit config ` +
		`(mcp.allowExec / mcp.allowWrite).`
)

// ServeMCP runs an MCP server on stdin/stdout until the client disconnects or ctx is canceled.
// Stdout is reserved for the MCP protocol, so nothing else must be written to it.
func (a *appImpl) ServeMCP(ctx context.Context, version string) {
	server := a.newMCPServer(version)
	log.Info().Msg("Starting MCP server on stdio")
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		panic(errors.Wrap(err, "mcp server failed"))
	}
}

func (a *appImpl) newMCPServer(version string) *mcp.Server {
	server := mcp.NewServer(
		&mcp.Implementation{Name: mcpServerName, Version: version},
		&mcp.ServerOptions{
			Instructions: mcpInstructions,
			Logger:       slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
		},
	)

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}

	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpToolListSnippets,
		Description: "Lists the available snippets with their parameter names. Can be filtered by tag and manager.",
		Annotations: readOnly,
	}, a.mcpListSnippets)

	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpToolSearchSnippets,
		Description: "Searches snippets by title, tags and content (case-insensitive, all words must match).",
		Annotations: readOnly,
	}, a.mcpSearchSnippets)

	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpToolGetSnippet,
		Description: "Returns the full content of a snippet together with its parsed parameters and presets.",
		Annotations: readOnly,
	}, a.mcpGetSnippet)

	a.addMCPPeekTool(server)

	mcp.AddTool(server, &mcp.Tool{
		Name: mcpToolRenderSnippet,
		Description: "Substitutes the parameters of a snippet (like 'snipkit print') and returns the final command " +
			"without executing it. Values are taken from 'values', then from 'preset', then from parameter defaults.",
		Annotations: readOnly,
	}, a.mcpRenderSnippet)

	if a.config.MCP.AllowExec {
		mcp.AddTool(server, &mcp.Tool{
			Name: mcpToolExecSnippet,
			Description: "Executes a snippet with the given parameter values and returns stdout, stderr and the exit code. " +
				"Output is truncated and the execution is aborted after a timeout.",
			Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(true), OpenWorldHint: boolPtr(true)},
		}, a.mcpExecSnippet)
	}

	if a.config.MCP.AllowWrite {
		a.addMCPWriteTools(server)
	}

	return server
}

func boolPtr(b bool) *bool {
	return &b
}
