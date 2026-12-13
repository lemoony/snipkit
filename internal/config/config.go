package config

import (
	"github.com/lemoony/snipkit/internal/assistant"
	"github.com/lemoony/snipkit/internal/managers"
	"github.com/lemoony/snipkit/internal/ui"
)

type (
	ParameterMode string
	SecretStorage string
)

const (
	ParameterModeSet     = ParameterMode("SET")
	ParameterModeReplace = ParameterMode("REPLACE")

	SecretStorageKeyring    = SecretStorage("KEYRING")
	SecretStoragePlainFiles = SecretStorage("PLAIN_FILES")
)

type VersionWrapper struct {
	Version string `yaml:"version" mapstructure:"version"`
	Config  Config `yaml:"config" mapstructure:"config"`
}

type Config struct {
	Style              ui.Config        `yaml:"style" mapstructure:"style"`
	Editor             string           `yaml:"editor" mapstructure:"editor" head_comment:"Your preferred editor to open the config file when typing 'snipkit config edit'." line_comment:"Defaults to a reasonable value for your operation system when empty."`
	DefaultRootCommand string           `yaml:"defaultRootCommand" mapstructure:"defaultRootCommand" head_comment:"The command which should run if you don't provide any subcommand." line_comment:"If not set, the help text will be shown."`
	FuzzySearch        bool             `yaml:"fuzzySearch" mapstructure:"fuzzySearch" head_comment:"Enable fuzzy searching for snippet titles."`
	SecretStorage      SecretStorage    `yaml:"secretStorage" mapstructure:"secretStorage" head_comment:"How secrets like access tokens are stored (see https://lemoony.github.io/snipkit/latest/configuration/overview/#secret-storage)."`
	Script             ScriptConfig     `yaml:"scripts" mapstructure:"scripts" head_comment:"Options regarding script handling"`
	Assistant          assistant.Config `yaml:"assistant" mapstructure:"assistant" head_comment:"Configure an AI assistant"`
	MCP                MCPConfig        `yaml:"mcp" mapstructure:"mcp" head_comment:"Options for the MCP server started via 'snipkit mcp'."`
	Manager            managers.Config  `yaml:"manager" mapstructure:"manager"`
}

type ScriptConfig struct {
	Shell          string        `yaml:"shell" mapstructure:"shell" head_comment:"The path to the shell to execute scripts with. If not set or empty, $SHELL will be used instead. Fallback is '/bin/bash'."`
	ParameterMode  ParameterMode `yaml:"parameterMode" mapstructure:"parameterMode" head_comment:"Defines how parameters are handled. Allowed values: SET (sets the parameter value as shell variable) and REPLACE (replaces all occurrences of the variable with the actual value)"`
	RemoveComments bool          `yaml:"removeComments" mapstructure:"removeComments" head_comment:"If set to true, any comments in your scripts will be removed upon executing or printing."`
	ExecConfirm    bool          `yaml:"execConfirm" mapstructure:"execConfirm" head_comment:"If set to true, the executed command is always printed on stdout before execution for confirmation (same functionality as providing flag -c/--confirm)."`
	ExecPrint      bool          `yaml:"execPrint" mapstructure:"execPrint" head_comment:"If set to true, the executed command is always printed on stdout (same functionality as providing flag -p/--print)."`
}

type MCPConfig struct {
	AllowExec  bool `yaml:"allowExec" mapstructure:"allowExec" head_comment:"If set to true, MCP clients may execute snippets via the exec_snippet tool. Default: false."`
	AllowWrite bool `yaml:"allowWrite" mapstructure:"allowWrite" head_comment:"If set to true, MCP clients may create and modify snippets (save_snippet, edit_snippet, adapt_snippet). Only supported for the file system library. Default: false."`
	GitCommit  bool `yaml:"gitCommit" mapstructure:"gitCommit" head_comment:"If set to true, every snippet written via MCP is committed (only that file) if the library directory is a git work tree. Changes are never pushed. Default: false."`
}
