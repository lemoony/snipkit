package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"emperror.dev/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/lemoony/snipkit/internal/managers"
	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/parser"
)

const (
	mcpDefaultLimit  = 100
	mcpRedactedValue = "********"
)

var (
	ErrUnknownParameters = errors.New("unknown parameters")
	ErrMissingParameters = errors.New("missing values for parameters")
	ErrPresetNotFound    = errors.New("preset not found")
)

type mcpListInput struct {
	Tag     string `json:"tag,omitempty" jsonschema:"only return snippets with this tag (case-insensitive)"`
	Manager string `json:"manager,omitempty" jsonschema:"only return snippets of this manager (e.g. fslibrary, pet, snippetslab)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum number of snippets to return (default 100)"`
}

type mcpSearchInput struct {
	Query string `json:"query" jsonschema:"words to search for in title, tags and content"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum number of snippets to return (default 100)"`
}

type mcpIDInput struct {
	ID string `json:"id" jsonschema:"ID of the snippet"`
}

type mcpValuesInput struct {
	ID     string            `json:"id" jsonschema:"ID of the snippet"`
	Values map[string]string `json:"values,omitempty" jsonschema:"parameter values keyed by parameter key (e.g. {\"HOST\": \"example.com\"})"`
	Preset string            `json:"preset,omitempty" jsonschema:"name of a preset of the snippet to take parameter values from"`
}

type mcpSnippetSummary struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Tags       []string `json:"tags"`
	Language   string   `json:"language"`
	Manager    string   `json:"manager"`
	Parameters []string `json:"parameters"`
	Purpose    string   `json:"purpose,omitempty" jsonschema:"one-line purpose from the peek (only if the peek is current)"`
	Risk       string   `json:"risk,omitempty" jsonschema:"risk from the peek (only if the peek is current)"`
	PeekStatus string   `json:"peek_status" jsonschema:"current, missing, outdated or unverified"`
}

type mcpSnippetList struct {
	Snippets  []mcpSnippetSummary `json:"snippets"`
	Total     int                 `json:"total"`
	Truncated bool                `json:"truncated"`
}

type mcpParameter struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Default     string   `json:"default,omitempty"`
	Values      []string `json:"values,omitempty"`
	Type        string   `json:"type"`
}

type mcpPreset struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Values      map[string]string `json:"values"`
}

type mcpSnippetDetails struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Tags       []string       `json:"tags"`
	Language   string         `json:"language"`
	Manager    string         `json:"manager"`
	Content    string         `json:"content"`
	Parameters []mcpParameter `json:"parameters"`
	Presets    []mcpPreset    `json:"presets"`
	Peek       *mcpPeek       `json:"peek" jsonschema:"the peek, or null if it is missing or does not match the current file"`
	PeekStatus string         `json:"peek_status" jsonschema:"current, missing, outdated or unverified (peek is only returned if current)"`
	Warnings   []string       `json:"warnings,omitempty"`
}

type mcpRenderOutput struct {
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	Command string            `json:"command"`
	Values  map[string]string `json:"values" jsonschema:"the parameter values used; PASSWORD values are redacted"`
}

type managedSnippet struct {
	snippet model.Snippet
	manager managers.Manager
}

func (a *appImpl) mcpListSnippets(_ context.Context, _ *mcp.CallToolRequest, in mcpListInput) (*mcp.CallToolResult, mcpSnippetList, error) {
	var matches []managedSnippet
	for _, s := range a.allManagedSnippets() {
		if in.Manager != "" && !strings.EqualFold(string(s.manager.Key()), in.Manager) {
			continue
		}
		if in.Tag != "" && !containsFold(s.snippet.GetTags(), in.Tag) {
			continue
		}
		matches = append(matches, s)
	}
	return nil, toSnippetList(matches, in.Limit), nil
}

func (a *appImpl) mcpSearchSnippets(_ context.Context, _ *mcp.CallToolRequest, in mcpSearchInput) (*mcp.CallToolResult, mcpSnippetList, error) {
	terms := strings.Fields(strings.ToLower(in.Query))
	if len(terms) == 0 {
		return nil, mcpSnippetList{}, errors.New("query must not be empty")
	}

	type scored struct {
		managedSnippet
		score int
	}

	var matches []scored
	for _, s := range a.allManagedSnippets() {
		if ok, score := matchSnippet(s.snippet, terms); ok {
			matches = append(matches, scored{s, score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].score > matches[j].score })

	result := make([]managedSnippet, len(matches))
	for i := range matches {
		result[i] = matches[i].managedSnippet
	}
	return nil, toSnippetList(result, in.Limit), nil
}

func (a *appImpl) mcpGetSnippet(_ context.Context, _ *mcp.CallToolRequest, in mcpIDInput) (*mcp.CallToolResult, mcpSnippetDetails, error) {
	s, err := a.findManagedSnippet(in.ID)
	if err != nil {
		return nil, mcpSnippetDetails{}, err
	}
	return nil, toSnippetDetails(s), nil
}

func (a *appImpl) mcpRenderSnippet(_ context.Context, _ *mcp.CallToolRequest, in mcpValuesInput) (*mcp.CallToolResult, mcpRenderOutput, error) {
	s, err := a.findManagedSnippet(in.ID)
	if err != nil {
		return nil, mcpRenderOutput{}, err
	}

	values, err := resolveParameterValues(s.snippet, in.Values, in.Preset)
	if err != nil {
		return nil, mcpRenderOutput{}, err
	}

	return nil, mcpRenderOutput{
		ID:      s.snippet.GetID(),
		Title:   s.snippet.GetTitle(),
		Command: s.snippet.Format(values, formatOptions(a.config.Script)),
		Values:  redactedValues(s.snippet.GetParameters(), values),
	}, nil
}

func (a *appImpl) allManagedSnippets() []managedSnippet {
	var result []managedSnippet
	for _, manager := range a.managers {
		for _, snippet := range manager.GetSnippets() {
			result = append(result, managedSnippet{snippet: snippet, manager: manager})
		}
	}
	return result
}

func (a *appImpl) findManagedSnippet(id string) (managedSnippet, error) {
	for _, s := range a.allManagedSnippets() {
		if s.snippet.GetID() == id {
			return s, nil
		}
	}
	return managedSnippet{}, errors.Wrapf(ErrSnippetIDNotFound, "id %q", id)
}

// resolveParameterValues returns one value per snippet parameter. Explicit values take precedence over preset
// values, which take precedence over the default values defined in the snippet.
func resolveParameterValues(snippet model.Snippet, explicit map[string]string, presetName string) ([]string, error) {
	parameters := snippet.GetParameters()

	if unknown := unknownKeys(parameters, explicit); len(unknown) > 0 {
		return nil, errors.WithStack(fmt.Errorf("%w: %s", ErrUnknownParameters, strings.Join(unknown, ", ")))
	}

	presetValues := map[string]string{}
	if presetName != "" {
		preset, ok := findPreset(parser.ParsePresets(snippet.GetContent()), presetName)
		if !ok {
			return nil, errors.Wrapf(ErrPresetNotFound, "%q", presetName)
		}
		for _, v := range preset.Values {
			presetValues[v.Key] = v.Value
		}
	}

	result := make([]string, len(parameters))
	var missing []string
	for i, p := range parameters {
		explicitValue, hasExplicit := explicit[p.Key]
		presetValue, hasPreset := presetValues[p.Key]
		switch {
		case hasExplicit:
			result[i] = explicitValue
		case hasPreset:
			result[i] = presetValue
		case p.DefaultValue != "":
			result[i] = p.DefaultValue
		default:
			missing = append(missing, p.Key)
		}
	}

	if len(missing) > 0 {
		return nil, errors.WithStack(fmt.Errorf("%w: %s", ErrMissingParameters, strings.Join(missing, ", ")))
	}
	return result, nil
}

func unknownKeys(parameters []model.Parameter, values map[string]string) []string {
	known := map[string]bool{}
	for _, p := range parameters {
		known[p.Key] = true
	}
	var unknown []string
	for key := range values {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	return unknown
}

func findPreset(presets []model.Preset, name string) (model.Preset, bool) {
	for _, p := range presets {
		if p.Name == name {
			return p, true
		}
	}
	return model.Preset{}, false
}

func matchSnippet(snippet model.Snippet, terms []string) (bool, int) {
	raw := snippet.GetContent()
	peek, _ := validPeek(raw)
	title := strings.ToLower(snippet.GetTitle())
	tags := strings.ToLower(strings.Join(snippet.GetTags(), " "))
	peekText := strings.ToLower(peekSearchText(peek))
	// the text of a missing or outdated peek must not produce matches
	content := strings.ToLower(parser.RemovePeek(raw))

	score := 0
	for _, term := range terms {
		switch {
		case strings.Contains(title, term):
			score += 3
		case strings.Contains(tags, term), strings.Contains(peekText, term):
			score += 2
		case strings.Contains(content, term):
			score++
		default:
			return false, 0
		}
	}
	return true, score
}

func toSnippetList(snippets []managedSnippet, limit int) mcpSnippetList {
	if limit <= 0 {
		limit = mcpDefaultLimit
	}

	result := mcpSnippetList{Snippets: []mcpSnippetSummary{}, Total: len(snippets)}
	for i, s := range snippets {
		if i >= limit {
			result.Truncated = true
			break
		}
		result.Snippets = append(result.Snippets, toSnippetSummary(s))
	}
	return result
}

func toSnippetSummary(s managedSnippet) mcpSnippetSummary {
	parameters := s.snippet.GetParameters()
	names := make([]string, len(parameters))
	for i, p := range parameters {
		names[i] = p.Key
	}
	peek, peekStatus := validPeek(s.snippet.GetContent())
	summary := mcpSnippetSummary{
		ID:         s.snippet.GetID(),
		Title:      s.snippet.GetTitle(),
		Tags:       nonNil(s.snippet.GetTags()),
		Language:   languageName(s.snippet.GetLanguage()),
		Manager:    string(s.manager.Key()),
		Parameters: names,
		PeekStatus: peekStatus,
	}
	if peek != nil {
		summary.Purpose = peek.Purpose
		summary.Risk = peek.Risk
	}
	return summary
}

func toSnippetDetails(s managedSnippet) mcpSnippetDetails {
	content := s.snippet.GetContent()
	parameters := s.snippet.GetParameters()

	result := mcpSnippetDetails{
		ID:         s.snippet.GetID(),
		Title:      s.snippet.GetTitle(),
		Tags:       nonNil(s.snippet.GetTags()),
		Language:   languageName(s.snippet.GetLanguage()),
		Manager:    string(s.manager.Key()),
		Content:    content,
		Parameters: make([]mcpParameter, len(parameters)),
		Presets:    toMCPPresets(parameters, parser.ParsePresets(content)),
		Warnings:   parser.ValidateComments(content),
	}
	result.Peek, result.PeekStatus = validPeek(content)

	for i, p := range parameters {
		result.Parameters[i] = toMCPParameter(p)
	}
	return result
}

func toMCPParameter(p model.Parameter) mcpParameter {
	result := mcpParameter{
		Key:         p.Key,
		Name:        p.Name,
		Description: p.Description,
		Default:     p.DefaultValue,
		Values:      p.Values,
		Type:        parameterTypeName(p.Type),
	}
	if p.Type == model.ParameterTypePassword {
		if result.Default != "" {
			result.Default = mcpRedactedValue
		}
		result.Values = nil
	}
	return result
}

func toMCPPresets(parameters []model.Parameter, presets []model.Preset) []mcpPreset {
	passwords := passwordKeys(parameters)
	result := make([]mcpPreset, len(presets))
	for i, p := range presets {
		values := map[string]string{}
		for _, v := range p.Values {
			if passwords[v.Key] {
				values[v.Key] = mcpRedactedValue
			} else {
				values[v.Key] = v.Value
			}
		}
		result[i] = mcpPreset{Name: p.Name, Description: p.Description, Values: values}
	}
	return result
}

func redactedValues(parameters []model.Parameter, values []string) map[string]string {
	result := map[string]string{}
	for i, p := range parameters {
		if p.Type == model.ParameterTypePassword {
			result[p.Key] = mcpRedactedValue
		} else {
			result[p.Key] = values[i]
		}
	}
	return result
}

func passwordKeys(parameters []model.Parameter) map[string]bool {
	result := map[string]bool{}
	for _, p := range parameters {
		if p.Type == model.ParameterTypePassword {
			result[p.Key] = true
		}
	}
	return result
}

func parameterTypeName(t model.ParameterType) string {
	switch t {
	case model.ParameterTypePath:
		return "PATH"
	case model.ParameterTypePassword:
		return "PASSWORD"
	}
	return "TEXT"
}

func languageName(l model.Language) string {
	switch l {
	case model.LanguageBash:
		return "bash"
	case model.LanguageYAML:
		return "yaml"
	case model.LanguageMarkdown:
		return "markdown"
	case model.LanguageText:
		return "text"
	case model.LanguageTOML:
		return "toml"
	}
	return "unknown"
}

func containsFold(values []string, target string) bool {
	for _, v := range values {
		if strings.EqualFold(v, target) {
			return true
		}
	}
	return false
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
