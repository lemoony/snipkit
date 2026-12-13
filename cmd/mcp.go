package cmd

import (
	"os"

	"github.com/spf13/cobra"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Start an MCP server on stdio",
	Long: `Starts a Model Context Protocol (MCP) server which communicates via stdin/stdout. This allows AI agents
(e.g. Claude Code) to search, inspect and render your snippets. Executing and writing snippets is disabled unless
enabled in the config (mcp.allowExec, mcp.allowWrite). Example: claude mcp add snipkit -- snipkit mcp`,
	Run: func(cmd *cobra.Command, args []string) {
		// stdout is reserved for the MCP protocol, so all terminal output goes to stderr
		getAppFromContextWith(cmd.Context(), os.Stderr, true).ServeMCP(cmd.Context(), rootCmd.Version)
	},
}

func init() {
	rootCmd.AddCommand(mcpCmd)
}
