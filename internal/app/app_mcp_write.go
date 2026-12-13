package app

import (
	"context"
	"fmt"
	"strings"

	"emperror.dev/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/phuslu/log"

	"github.com/lemoony/snipkit/internal/managers"
	"github.com/lemoony/snipkit/internal/managers/fslibrary"
	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/parser"
)

const (
	mcpActionCreate = "create"
	mcpActionEdit   = "edit"
	mcpActionAdapt  = "adapt"
)

var (
	ErrManagerReadOnly      = errors.New("manager does not support writing snippets")
	ErrManagerNotConfigured = errors.New("manager is not configured")
	ErrInvalidPreset        = errors.New("invalid preset")
)

type mcpSaveInput struct {
	Title    string   `json:"title" jsonschema:"title of the new snippet"`
	Content  string   `json:"content" jsonschema:"script content including parameter comments (see get_snippet for the syntax)"`
	Filename string   `json:"filename,omitempty" jsonschema:"file name relative to the library directory, e.g. docker/prune.sh (default: derived from the title)"`
	Manager  string   `json:"manager,omitempty" jsonschema:"manager to store the snippet in (default: fslibrary)"`
	Tags     []string `json:"tags,omitempty" jsonschema:"tags of the snippet (not supported by the file system library)"`
}

type mcpEditInput struct {
	ID      string   `json:"id" jsonschema:"ID of the snippet to edit"`
	Title   *string  `json:"title,omitempty" jsonschema:"new title"`
	Content *string  `json:"content,omitempty" jsonschema:"new script content (replaces the whole script)"`
	Tags    []string `json:"tags,omitempty" jsonschema:"new tags (not supported by the file system library)"`
}

type mcpAdaptInput struct {
	ID          string            `json:"id" jsonschema:"ID of the snippet"`
	PresetName  string            `json:"preset_name" jsonschema:"name of the preset (letters, digits, '.', '_' and '-')"`
	Values      map[string]string `json:"values" jsonschema:"parameter values of the preset keyed by parameter key; replaces the values of an existing preset"`
	Description string            `json:"description,omitempty" jsonschema:"optional description of the preset (kept if omitted)"`
}

type mcpGitResult struct {
	Committed bool   `json:"committed"`
	Commit    string `json:"commit,omitempty"`
	Skipped   string `json:"skipped,omitempty" jsonschema:"reason why no commit was created"`
}

type mcpWriteOutput struct {
	Action     string         `json:"action"`
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Manager    string         `json:"manager"`
	Path       string         `json:"path,omitempty"`
	Parameters []mcpParameter `json:"parameters"`
	Presets    []mcpPreset    `json:"presets"`
	Warnings   []string       `json:"warnings,omitempty"`
	Git        *mcpGitResult  `json:"git,omitempty"`
}

func (a *appImpl) addMCPWriteTools(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        mcpToolSaveSnippet,
		Description: "Creates a new snippet. Existing files are never overwritten.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(false)},
	}, a.mcpSaveSnippet)

	mcp.AddTool(server, &mcp.Tool{
		Name: mcpToolEditSnippet,
		Description: "Updates title and/or content of an existing snippet in place and returns the re-parsed parameters " +
			"together with warnings for invalid parameter comments.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(true), IdempotentHint: true},
	}, a.mcpEditSnippet)

	mcp.AddTool(server, &mcp.Tool{
		Name: mcpToolAdaptSnippet,
		Description: "Adds or updates a named preset of parameter values (e.g. 'staging' = {HOST: staging.example.com}) " +
			"which is stored as a comment in the snippet. Use the preset with render_snippet or exec_snippet. " +
			"PASSWORD parameters cannot be stored in presets.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true},
	}, a.mcpAdaptSnippet)

	a.addMCPSetPeekTool(server)
}

func (a *appImpl) mcpSaveSnippet(ctx context.Context, _ *mcp.CallToolRequest, in mcpSaveInput) (*mcp.CallToolResult, mcpWriteOutput, error) {
	writer, manager, err := a.writerByKey(in.Manager)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	result, err := writer.CreateSnippet(model.SnippetDraft{
		Title: in.Title, Filename: in.Filename, Content: in.Content, Tags: in.Tags,
	})
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	return nil, a.writeOutput(ctx, mcpActionCreate, manager, result), nil
}

func (a *appImpl) mcpEditSnippet(ctx context.Context, _ *mcp.CallToolRequest, in mcpEditInput) (*mcp.CallToolResult, mcpWriteOutput, error) {
	if in.Title == nil && in.Content == nil && in.Tags == nil {
		return nil, mcpWriteOutput{}, errors.New("nothing to update: provide title, content and/or tags")
	}

	s, err := a.findManagedSnippet(in.ID)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	writer, err := writerFor(s.manager)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	update := model.SnippetUpdate{Title: in.Title, Content: in.Content}
	if in.Tags != nil {
		update.Tags = &in.Tags
	}

	result, err := writer.UpdateSnippet(in.ID, update)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	return nil, a.writeOutput(ctx, mcpActionEdit, s.manager, result), nil
}

func (a *appImpl) mcpAdaptSnippet(ctx context.Context, _ *mcp.CallToolRequest, in mcpAdaptInput) (*mcp.CallToolResult, mcpWriteOutput, error) {
	s, err := a.findManagedSnippet(in.ID)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	writer, err := writerFor(s.manager)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	content := s.snippet.GetContent()
	preset, err := buildPreset(s.snippet.GetParameters(), parser.ParsePresets(content), in)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	newContent, err := parser.SetPreset(content, preset)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	result, err := writer.UpdateSnippet(in.ID, model.SnippetUpdate{Content: &newContent})
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	return nil, a.writeOutput(ctx, mcpActionAdapt, s.manager, result), nil
}

// buildPreset validates the requested preset and orders its values like the snippet parameters.
func buildPreset(parameters []model.Parameter, existing []model.Preset, in mcpAdaptInput) (model.Preset, error) {
	if err := parser.ValidatePresetName(in.PresetName); err != nil {
		return model.Preset{}, err
	}
	if len(in.Values) == 0 {
		return model.Preset{}, errors.Wrap(ErrInvalidPreset, "values must not be empty")
	}
	if unknown := unknownKeys(parameters, in.Values); len(unknown) > 0 {
		return model.Preset{}, errors.WithStack(fmt.Errorf("%w: %s", ErrUnknownParameters, strings.Join(unknown, ", ")))
	}

	preset := model.Preset{Name: in.PresetName, Description: in.Description}
	if old, ok := findPreset(existing, in.PresetName); ok && preset.Description == "" {
		preset.Description = old.Description
	}

	for _, p := range parameters {
		value, ok := in.Values[p.Key]
		if !ok {
			continue
		}
		if p.Type == model.ParameterTypePassword {
			return model.Preset{}, errors.Wrapf(
				ErrInvalidPreset, "parameter %s is of type PASSWORD and must not be stored in a preset", p.Key,
			)
		}
		preset.Values = append(preset.Values, model.ParameterValue{Key: p.Key, Value: value})
	}

	return preset, nil
}

func (a *appImpl) writerByKey(key string) (managers.SnippetWriter, managers.Manager, error) {
	if key == "" {
		key = string(fslibrary.Key)
	}
	for _, manager := range a.managers {
		if strings.EqualFold(string(manager.Key()), key) {
			writer, err := writerFor(manager)
			return writer, manager, err
		}
	}
	return nil, nil, errors.Wrapf(ErrManagerNotConfigured, "%s (try running `snipkit manager add`)", key)
}

func writerFor(manager managers.Manager) (managers.SnippetWriter, error) {
	if writer, ok := manager.(managers.SnippetWriter); ok {
		return writer, nil
	}
	return nil, errors.Wrapf(ErrManagerReadOnly, "manager %s is read-only via MCP", manager.Key())
}

func (a *appImpl) writeOutput(ctx context.Context, action string, manager managers.Manager, result model.SnippetWriteResult) mcpWriteOutput {
	snippet := result.Snippet
	content := snippet.GetContent()
	parameters := snippet.GetParameters()

	output := mcpWriteOutput{
		Action:     action,
		ID:         snippet.GetID(),
		Title:      snippet.GetTitle(),
		Manager:    string(manager.Key()),
		Path:       result.Path,
		Parameters: make([]mcpParameter, len(parameters)),
		Presets:    toMCPPresets(parameters, parser.ParsePresets(content)),
		Warnings:   parser.ValidateComments(content),
	}
	for i, p := range parameters {
		output.Parameters[i] = toMCPParameter(p)
	}

	log.Info().Str("action", action).Str("path", result.Path).Msg("Snippet written via MCP")

	if a.config.MCP.GitCommit {
		output.Git = commitSnippetFile(ctx, result.Path, action, output.Title)
	}

	return output
}
