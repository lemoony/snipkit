package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"emperror.dev/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lemoony/snipkit/internal/managers"
	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/parser"
)

const (
	mcpToolPeekSnippet = "peek_snippet"
	mcpToolSetPeek     = "set_peek"
	mcpActionPeek      = "peek"

	peekStatusCurrent    = "current"
	peekStatusMissing    = "missing: call set_peek to describe the snippet"
	peekStatusOutdated   = "outdated: file changed since the peek was written"
	peekStatusUnverified = "unverified: the peek has no hash"

	modePeek = "peek"
	modeLine = "line"

	bytesPerUnit = 1024
)

type mcpPeek struct {
	Summary  string   `json:"summary,omitempty" jsonschema:"2-3 sentences describing the snippet"`
	Purpose  string   `json:"purpose,omitempty" jsonschema:"one line: what the snippet does"`
	UseWhen  string   `json:"use_when,omitempty" jsonschema:"when to reach for the snippet"`
	Inputs   string   `json:"inputs,omitempty" jsonschema:"arguments, environment variables or stdin beyond the parameters"`
	Effects  string   `json:"effects,omitempty" jsonschema:"files written, network calls, services touched (or read-only)"`
	Risk     string   `json:"risk,omitempty" jsonschema:"read-only, changes-system or destructive"`
	Requires string   `json:"requires,omitempty" jsonschema:"required tools, hosts or operating system"`
	Outline  []string `json:"outline,omitempty" jsonschema:"key sections or functions, one entry each"`
	Related  []string `json:"related,omitempty" jsonschema:"titles of related snippets"`
	Keywords []string `json:"keywords,omitempty" jsonschema:"keywords for search and indexing"`
	Hash     string   `json:"hash" jsonschema:"hash of the file body the peek was written for"`
}

type mcpPeekOutput struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Kind       string         `json:"kind" jsonschema:"code, config or document"`
	Date       string         `json:"date,omitempty" jsonschema:"last modification date (YYYY-MM-DD) if known"`
	Size       string         `json:"size" jsonschema:"human-readable size, e.g. 1.2 KB"`
	SizeBytes  int            `json:"size_bytes"`
	Lines      int            `json:"lines"`
	Mode       string         `json:"mode" jsonschema:"peek if the snippet has a peek block, otherwise line"`
	Language   string         `json:"language"`
	Manager    string         `json:"manager"`
	Peek       *mcpPeek       `json:"peek" jsonschema:"the peek, or null if it is missing or does not match the current file"`
	PeekStatus string         `json:"peek_status" jsonschema:"current, missing, outdated or unverified (peek is only returned if current)"`
	Parameters []mcpParameter `json:"parameters"`
	Presets    []mcpPreset    `json:"presets"`
}

type mcpSetPeekInput struct {
	ID       string   `json:"id" jsonschema:"ID of the snippet"`
	Summary  string   `json:"summary,omitempty" jsonschema:"2-3 sentences describing the snippet"`
	Purpose  string   `json:"purpose,omitempty" jsonschema:"one line: what the snippet does"`
	UseWhen  string   `json:"use_when,omitempty" jsonschema:"when to reach for the snippet"`
	Inputs   string   `json:"inputs,omitempty" jsonschema:"arguments, environment variables or stdin beyond the parameters"`
	Effects  string   `json:"effects,omitempty" jsonschema:"files written, network calls, services touched (or read-only)"`
	Risk     string   `json:"risk,omitempty" jsonschema:"read-only, changes-system or destructive"`
	Requires string   `json:"requires,omitempty" jsonschema:"required tools, hosts or operating system"`
	Outline  []string `json:"outline,omitempty" jsonschema:"key sections or functions (replaces the existing outline)"`
	Related  []string `json:"related,omitempty" jsonschema:"titles of related snippets (replaces the existing list)"`
	Keywords []string `json:"keywords,omitempty" jsonschema:"keywords (replaces the existing list)"`
}

func (a *appImpl) addMCPPeekTool(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name: mcpToolPeekSnippet,
		Description: "Describes a snippet without returning its content: peek fields (summary, purpose, risk, ...), " +
			"parameters, presets, size and line count. The peek is only returned if it matches the current file; peek_status tells why otherwise.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
	}, a.mcpPeekSnippet)
}

func (a *appImpl) addMCPSetPeekTool(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name: mcpToolSetPeek,
		Description: "Writes or updates the peek block of a snippet. Given fields replace existing ones, omitted fields " +
			"are kept. The hash of the current file is stored; any later change of the file makes the peek outdated.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true},
	}, a.mcpSetPeek)
}

func (a *appImpl) mcpPeekSnippet(_ context.Context, _ *mcp.CallToolRequest, in mcpIDInput) (*mcp.CallToolResult, mcpPeekOutput, error) {
	s, err := a.findManagedSnippet(in.ID)
	if err != nil {
		return nil, mcpPeekOutput{}, err
	}

	content := s.snippet.GetContent()
	parameters := s.snippet.GetParameters()
	peek, peekStatus := validPeek(content)

	output := mcpPeekOutput{
		ID:         s.snippet.GetID(),
		Title:      s.snippet.GetTitle(),
		Kind:       snippetKind(s.snippet.GetLanguage()),
		Date:       snippetDate(s),
		Size:       humanSize(len(content)),
		SizeBytes:  len(content),
		Lines:      strings.Count(strings.TrimRight(content, "\n"), "\n") + 1,
		Mode:       modeLine,
		Language:   languageName(s.snippet.GetLanguage()),
		Manager:    string(s.manager.Key()),
		Peek:       peek,
		PeekStatus: peekStatus,
		Parameters: make([]mcpParameter, len(parameters)),
		Presets:    toMCPPresets(parameters, parser.ParsePresets(content)),
	}
	if peek != nil {
		output.Mode = modePeek
	}
	for i, p := range parameters {
		output.Parameters[i] = toMCPParameter(p)
	}
	return nil, output, nil
}

func (a *appImpl) mcpSetPeek(ctx context.Context, _ *mcp.CallToolRequest, in mcpSetPeekInput) (*mcp.CallToolResult, mcpWriteOutput, error) {
	if in.Risk != "" && !parser.ValidPeekRisk(in.Risk) {
		return nil, mcpWriteOutput{}, errors.WithStack(fmt.Errorf("%w: risk must be one of %s, %s, %s",
			parser.ErrInvalidPeek, parser.PeekRiskReadOnly, parser.PeekRiskChangesSystem, parser.PeekRiskDestructive))
	}

	s, err := a.findManagedSnippet(in.ID)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	writer, err := writerFor(s.manager)
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	content := s.snippet.GetContent()
	existing, _ := parser.ParsePeek(content)
	newContent, err := parser.SetPeek(content, mergePeek(existing, in))
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}

	result, err := writer.UpdateSnippet(in.ID, model.SnippetUpdate{Content: &newContent})
	if err != nil {
		return nil, mcpWriteOutput{}, err
	}
	return nil, a.writeOutput(ctx, mcpActionPeek, s.manager, result), nil
}

func mergePeek(peek model.Peek, in mcpSetPeekInput) model.Peek {
	for target, value := range map[*string]string{
		&peek.Summary: in.Summary, &peek.Purpose: in.Purpose, &peek.UseWhen: in.UseWhen, &peek.Inputs: in.Inputs,
		&peek.Effects: in.Effects, &peek.Risk: in.Risk, &peek.Requires: in.Requires,
	} {
		if value != "" {
			*target = value
		}
	}
	if in.Outline != nil {
		peek.Outline = in.Outline
	}
	if in.Related != nil {
		peek.Related = in.Related
	}
	if in.Keywords != nil {
		peek.Keywords = in.Keywords
	}
	return peek
}

// validPeek returns the peek of the snippet if it was written for exactly this file body. Missing, unverifiable or
// outdated peeks are not used; the status explains why.
func validPeek(content string) (*mcpPeek, string) {
	peek, found := parser.ParsePeek(content)
	switch {
	case !found:
		return nil, peekStatusMissing
	case peek.Hash == "":
		return nil, peekStatusUnverified
	case peek.Hash != parser.PeekBodyHash(content):
		return nil, peekStatusOutdated
	}

	return &mcpPeek{
		Summary: peek.Summary, Purpose: peek.Purpose, UseWhen: peek.UseWhen, Inputs: peek.Inputs,
		Effects: peek.Effects, Risk: peek.Risk, Requires: peek.Requires, Outline: peek.Outline,
		Related: peek.Related, Keywords: peek.Keywords, Hash: peek.Hash,
	}, peekStatusCurrent
}

// peekSearchText returns the text of a valid peek for searching.
func peekSearchText(peek *mcpPeek) string {
	if peek == nil {
		return ""
	}
	parts := append([]string{peek.Summary, peek.Purpose, peek.UseWhen, peek.Inputs, peek.Effects, peek.Risk, peek.Requires},
		peek.Outline...)
	parts = append(parts, peek.Related...)
	parts = append(parts, peek.Keywords...)
	return strings.Join(parts, " ")
}

// snippetKind maps the language to the vocabulary used by folder registry tools (code, config, document).
func snippetKind(l model.Language) string {
	switch l {
	case model.LanguageYAML, model.LanguageTOML:
		return "config"
	case model.LanguageMarkdown, model.LanguageText:
		return "document"
	}
	return "code"
}

func snippetDate(s managedSnippet) string {
	locator, ok := s.manager.(managers.SnippetLocator)
	if !ok {
		return ""
	}
	path, ok := locator.SnippetPath(s.snippet.GetID())
	if !ok {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return info.ModTime().Format("2006-01-02")
}

func humanSize(n int) string {
	size := float64(n)
	for _, unit := range []string{"B", "KB", "MB", "GB"} {
		if size < bytesPerUnit || unit == "GB" {
			if unit == "B" {
				return fmt.Sprintf("%.0f %s", size, unit)
			}
			return fmt.Sprintf("%.1f %s", size, unit)
		}
		size /= bytesPerUnit
	}
	return ""
}
