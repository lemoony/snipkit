package parser

import (
	"fmt"
	"regexp"
	"strings"

	"emperror.dev/errors"

	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/utils/stringutil"
)

const (
	presetKeyword         = "@preset"
	presetHintDescription = "Description"
)

var (
	// presetRegex matches preset comment lines, e.g.:
	//
	//	# @preset lab: HOST=lab-01, USER=admin
	//	# @preset lab Description: Connect to the lab machine
	presetRegex = regexp.MustCompile(
		`^# @preset (?P<name>[A-Za-z0-9_.-]+)(?: (?P<key>` + presetHintDescription + `))?: (?P<value>.*)$`,
	)

	presetNameRegex    = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	parameterKeyRegex  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	looksLikeHintRegex = regexp.MustCompile(`^#\s*\$\{`)
	looksLikePreset    = regexp.MustCompile(`^#\s*` + presetKeyword + `\b`)

	ErrInvalidPresetName  = errors.New("invalid preset name: only letters, digits, '.', '_' and '-' are allowed")
	ErrInvalidPresetValue = errors.New("invalid preset value")
)

// ParsePresets returns all presets defined via preset comments in the given snippet.
func ParsePresets(snippet string) []model.Preset {
	var result []model.Preset
	index := map[string]int{}

	for _, line := range strings.Split(snippet, "\n") {
		name, isDescription, value, ok := parsePresetLine(strings.TrimRight(line, "\r"))
		if !ok {
			continue
		}

		i, exists := index[name]
		if !exists {
			result = append(result, model.Preset{Name: name})
			i = len(result) - 1
			index[name] = i
		}

		if isDescription {
			result[i].Description = value
		} else {
			result[i].Values = mergeParameterValues(result[i].Values, parsePresetValues(value))
		}
	}

	return result
}

// SetPreset adds the preset to the snippet or replaces an existing preset with the same name. The preset lines are
// placed where the preset was defined before or, for new presets, right after the last parameter comment.
func SetPreset(snippet string, preset model.Preset) (string, error) {
	newLines, err := formatPreset(preset)
	if err != nil {
		return "", err
	}

	lines := strings.Split(snippet, "\n")
	var result []string
	insertAt := -1
	lastHint := -1

	for _, line := range lines {
		trimmed := strings.TrimRight(line, "\r")
		if name, _, _, ok := parsePresetLine(trimmed); ok && name == preset.Name {
			if insertAt < 0 {
				insertAt = len(result)
			}
			continue
		}
		result = append(result, line)
		if hintRegex.MatchString(trimmed) || presetRegex.MatchString(trimmed) {
			lastHint = len(result) - 1
		}
	}

	if insertAt < 0 {
		insertAt = defaultPresetPosition(result, lastHint)
	}

	merged := make([]string, 0, len(result)+len(newLines))
	merged = append(merged, result[:insertAt]...)
	merged = append(merged, newLines...)
	merged = append(merged, result[insertAt:]...)
	return strings.Join(merged, "\n"), nil
}

// ValidateComments returns a list of human-readable warnings for comment lines which look like parameter or preset
// comments but cannot be parsed by SnipKit.
func ValidateComments(snippet string) []string {
	var warnings []string
	params := map[string]bool{}
	for _, p := range ParseParameters(snippet) {
		params[p.Key] = true
	}

	for i, line := range strings.Split(snippet, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case looksLikeHintRegex.MatchString(line):
			if !isValidHintLine(line) {
				warnings = append(warnings, fmt.Sprintf("line %d: not a valid parameter comment: %q", i+1, line))
			}
		case looksLikePreset.MatchString(line):
			warnings = append(warnings, validatePresetLine(i+1, line, params)...)
		case looksLikePeek.MatchString(line):
			warnings = append(warnings, validatePeekLine(i+1, line)...)
		}
	}

	return warnings
}

// ValidatePresetName checks if the name can be used for a preset.
func ValidatePresetName(name string) error {
	if !presetNameRegex.MatchString(name) {
		return errors.Wrapf(ErrInvalidPresetName, "preset %q", name)
	}
	return nil
}

func isValidHintLine(line string) bool {
	match := hintRegex.FindStringSubmatch(line)
	if match == nil {
		return false
	}
	switch hintTypeDescriptor(match[hintRegex.SubexpIndex(string(regexNamedGroupType))]) {
	case hintTypeName, hintTypeDescription, hintTypeDefaultValue, hintTypeParamType, hintTypeValues:
		return true
	}
	return false
}

func validatePresetLine(lineNumber int, line string, params map[string]bool) []string {
	name, isDescription, value, ok := parsePresetLine(line)
	if !ok {
		return []string{fmt.Sprintf("line %d: not a valid preset comment: %q", lineNumber, line)}
	}
	if isDescription {
		return nil
	}

	var warnings []string
	for _, entry := range stringutil.SplitWithEscape(value, ',', '\\', true) {
		key, _, found := strings.Cut(entry, "=")
		switch {
		case !found || !parameterKeyRegex.MatchString(key):
			warnings = append(warnings, fmt.Sprintf("line %d: preset %s: invalid entry %q (expected KEY=value)", lineNumber, name, entry))
		case !params[key]:
			warnings = append(warnings, fmt.Sprintf("line %d: preset %s: unknown parameter %s", lineNumber, name, key))
		}
	}
	return warnings
}

func parsePresetLine(line string) (string, bool, string, bool) {
	match := presetRegex.FindStringSubmatch(line)
	if match == nil {
		return "", false, "", false
	}
	name := match[presetRegex.SubexpIndex("name")]
	isDescription := match[presetRegex.SubexpIndex("key")] == presetHintDescription
	value := strings.TrimSpace(match[presetRegex.SubexpIndex("value")])
	return name, isDescription, value, true
}

func parsePresetValues(value string) []model.ParameterValue {
	var result []model.ParameterValue
	for _, entry := range stringutil.SplitWithEscape(value, ',', '\\', true) {
		if key, val, found := strings.Cut(entry, "="); found && parameterKeyRegex.MatchString(key) {
			result = append(result, model.ParameterValue{Key: key, Value: strings.TrimSpace(val)})
		}
	}
	return result
}

func mergeParameterValues(existing, added []model.ParameterValue) []model.ParameterValue {
	for _, a := range added {
		replaced := false
		for i := range existing {
			if existing[i].Key == a.Key {
				existing[i].Value = a.Value
				replaced = true
			}
		}
		if !replaced {
			existing = append(existing, a)
		}
	}
	return existing
}

func formatPreset(preset model.Preset) ([]string, error) {
	if err := ValidatePresetName(preset.Name); err != nil {
		return nil, err
	}

	entries := make([]string, len(preset.Values))
	for i, v := range preset.Values {
		if !parameterKeyRegex.MatchString(v.Key) {
			return nil, errors.Wrapf(ErrInvalidPresetValue, "invalid parameter key %q", v.Key)
		}
		if strings.ContainsAny(v.Value, "\r\n") || strings.HasSuffix(v.Value, "\\") {
			return nil, errors.Wrapf(
				ErrInvalidPresetValue, "value of %s must not contain line breaks or end with a backslash", v.Key,
			)
		}
		entries[i] = fmt.Sprintf("%s=%s", v.Key, strings.ReplaceAll(v.Value, ",", "\\,"))
	}

	var lines []string
	if preset.Description != "" {
		if strings.ContainsAny(preset.Description, "\r\n") {
			return nil, errors.Wrap(ErrInvalidPresetValue, "description must not contain line breaks")
		}
		lines = append(lines, fmt.Sprintf("# %s %s %s: %s", presetKeyword, preset.Name, presetHintDescription, preset.Description))
	}
	lines = append(lines, fmt.Sprintf("# %s %s: %s", presetKeyword, preset.Name, strings.Join(entries, ", ")))
	return lines, nil
}

func defaultPresetPosition(lines []string, lastHint int) int {
	if lastHint >= 0 {
		return lastHint + 1
	}
	if len(lines) > 0 && strings.HasPrefix(lines[0], "#!") {
		return 1
	}
	return 0
}
