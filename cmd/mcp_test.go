package cmd

import (
	"testing"

	"github.com/stretchr/testify/mock"

	mocks "github.com/lemoony/snipkit/mocks/app"
)

func Test_MCP(t *testing.T) {
	defer resetCommand(mcpCmd)

	app := mocks.App{}
	app.On("ServeMCP", mock.Anything, mock.Anything).Return()

	runExecuteTest(t, []string{"mcp"}, withApp(&app))

	app.AssertNumberOfCalls(t, "ServeMCP", 1)
}
