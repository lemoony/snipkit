package parser

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"emperror.dev/errors"

	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/utils/stringutil"
	"github.com/lemoony/snipkit/internal/utils/titleheader"
)

const (
	PeekRiskReadOnly      = "read-only"
	PeekRiskChangesSystem = "changes-system"
	PeekRiskDestructive   = "destructive"

	peekFieldSummary  = "summary"
	peekFieldPurpose  = "purpose"
	peekFieldUseWhen  = "use-when"
	peekFieldInputs   = "inputs"
	peekFieldEffects  = "effects"
	peekFieldRisk     = "risk"
	peekFieldRequires = "requires"
	peekFieldOutline  = "outline"
	peekFieldRelated  = "related"
	peekFieldKeywords = "keywords"
	peekFieldHash     = "hash"

	peekHashLength = 12
)

var (
	peekRegex        = regexp.MustCompile(`^# @peek (?P<field>[a-z-]+): (?P<value>.*)$`)
	looksLikePeek    = regexp.MustCompile(`^#\s*@peek\b`)
	metadataComments = []*regexp.Regexp{hintRegex, presetRegex, peekRegex}

	ErrInvalidPeek = errors.New("invalid peek")
)

// ParsePeek returns the peek defined via "# @peek" comments. The bool result is false if the snippet has no peek.
func ParsePeek(snippet string) (model.Peek, bool) {
	var peek model.Peek
	found := false
	for _, line := range strings.Split(snippet, "\n") {
		match := peekRegex.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if match == nil {
			continue
		}
		found = true
		applyPeekField(&peek, match[1], strings.TrimSpace(match[2]))
	}
	return peek, found
}

func applyPeekField(peek *model.Peek, field, value string) {
	singles := map[string]*string{
		peekFieldSummary: &peek.Summary, peekFieldPurpose: &peek.Purpose, peekFieldUseWhen: &peek.UseWhen,
		peekFieldInputs: &peek.Inputs, peekFieldEffects: &peek.Effects, peekFieldRisk: &peek.Risk,
		peekFieldRequires: &peek.Requires, peekFieldHash: &peek.Hash,
	}
	if target, ok := singles[field]; ok {
		if *target != "" && field == peekFieldSummary {
			*target += " " + value
		} else {
			*target = value
		}
		return
	}
	switch field {
	case peekFieldOutline:
		peek.Outline = append(peek.Outline, value)
	case peekFieldRelated:
		peek.Related = append(peek.Related, stringutil.SplitWithEscape(value, ',', '\\', true)...)
	case peekFieldKeywords:
		peek.Keywords = append(peek.Keywords, stringutil.SplitWithEscape(value, ',', '\\', true)...)
	}
}

// PeekBodyHash returns a short hash of the snippet file body which a peek describes. Only the peek lines themselves,
// the title header, blank lines and trailing whitespace are ignored; any other change (including parameter and preset
// comments) changes the hash and invalidates the peek.
func PeekBodyHash(snippet string) string {
	var lines []string
	for _, line := range strings.Split(titleheader.PruneTitleHeader(snippet), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" || looksLikePeek.MatchString(line) {
			continue
		}
		lines = append(lines, line)
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])[:peekHashLength]
}

// SetPeek replaces the peek block of the snippet (or adds one) and stores the current body hash.
func SetPeek(snippet string, peek model.Peek) (string, error) {
	peek.Hash = PeekBodyHash(snippet)
	block, err := formatPeek(peek)
	if err != nil {
		return "", err
	}

	lines := strings.Split(snippet, "\n")
	var result []string
	insertAt := -1
	for _, line := range lines {
		if looksLikePeek.MatchString(line) {
			if insertAt < 0 {
				insertAt = len(result)
			}
			continue
		}
		result = append(result, line)
	}
	if insertAt < 0 {
		insertAt = headerEnd(result)
	}

	merged := make([]string, 0, len(result)+len(block))
	merged = append(merged, result[:insertAt]...)
	merged = append(merged, block...)
	merged = append(merged, result[insertAt:]...)
	return strings.Join(merged, "\n"), nil
}

// ValidPeekRisk returns true if the value is a supported risk level.
func ValidPeekRisk(risk string) bool {
	switch risk {
	case PeekRiskReadOnly, PeekRiskChangesSystem, PeekRiskDestructive:
		return true
	}
	return false
}

func formatPeek(peek model.Peek) ([]string, error) {
	if peek.Risk != "" && !ValidPeekRisk(peek.Risk) {
		return nil, errors.WithStack(fmt.Errorf(
			"%w: risk must be one of %s, %s, %s", ErrInvalidPeek, PeekRiskReadOnly, PeekRiskChangesSystem, PeekRiskDestructive,
		))
	}

	var lines []string
	add := func(field, value string) error {
		if value == "" {
			return nil
		}
		if strings.ContainsAny(value, "\r\n") {
			return errors.WithStack(fmt.Errorf("%w: %s must not contain line breaks", ErrInvalidPeek, field))
		}
		lines = append(lines, fmt.Sprintf("# @peek %s: %s", field, value))
		return nil
	}

	fields := []struct{ name, value string }{
		{peekFieldSummary, peek.Summary},
		{peekFieldPurpose, peek.Purpose},
		{peekFieldUseWhen, peek.UseWhen},
		{peekFieldInputs, peek.Inputs},
		{peekFieldEffects, peek.Effects},
		{peekFieldRisk, peek.Risk},
		{peekFieldRequires, peek.Requires},
	}
	for _, f := range fields {
		if err := add(f.name, f.value); err != nil {
			return nil, err
		}
	}
	for _, o := range peek.Outline {
		if err := add(peekFieldOutline, o); err != nil {
			return nil, err
		}
	}
	if err := add(peekFieldRelated, joinEscaped(peek.Related)); err != nil {
		return nil, err
	}
	if err := add(peekFieldKeywords, joinEscaped(peek.Keywords)); err != nil {
		return nil, err
	}
	if err := add(peekFieldHash, peek.Hash); err != nil {
		return nil, err
	}
	return lines, nil
}

func joinEscaped(values []string) string {
	escaped := make([]string, len(values))
	for i, v := range values {
		escaped[i] = strings.ReplaceAll(strings.TrimSpace(v), ",", "\\,")
	}
	return strings.Join(escaped, ", ")
}

// headerEnd returns the index of the first line after an optional shebang and title header.
func headerEnd(lines []string) int {
	i := 0
	if i < len(lines) && strings.HasPrefix(lines[i], "#!") {
		i++
	}
	j := i
	for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
		j++
	}
	const titleHeaderLines = 3
	if j+titleHeaderLines <= len(lines) && strings.TrimSpace(lines[j]) == "#" &&
		strings.HasPrefix(lines[j+1], "#") && strings.TrimSpace(lines[j+2]) == "#" {
		return j + titleHeaderLines
	}
	return i
}

func isMetadataComment(line string) bool {
	for _, r := range metadataComments {
		if r.MatchString(line) {
			return true
		}
	}
	return false
}

func validatePeekLine(lineNumber int, line string) []string {
	match := peekRegex.FindStringSubmatch(line)
	if match == nil {
		return []string{fmt.Sprintf("line %d: not a valid peek comment: %q", lineNumber, line)}
	}
	switch match[1] {
	case peekFieldSummary, peekFieldPurpose, peekFieldUseWhen, peekFieldInputs, peekFieldEffects, peekFieldRequires,
		peekFieldOutline, peekFieldRelated, peekFieldKeywords, peekFieldHash:
		return nil
	case peekFieldRisk:
		if !ValidPeekRisk(strings.TrimSpace(match[2])) {
			return []string{fmt.Sprintf("line %d: invalid peek risk %q", lineNumber, strings.TrimSpace(match[2]))}
		}
		return nil
	}
	return []string{fmt.Sprintf("line %d: unknown peek field %q", lineNumber, match[1])}
}

// RemovePeek returns the snippet without its peek lines.
func RemovePeek(snippet string) string {
	lines := strings.Split(snippet, "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		if !looksLikePeek.MatchString(line) {
			result = append(result, line)
		}
	}
	return strings.Join(result, "\n")
}
