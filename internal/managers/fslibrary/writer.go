package fslibrary

import (
	"path/filepath"
	"regexp"
	"strings"

	"emperror.dev/errors"
	"github.com/phuslu/log"

	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/utils/idutil"
	"github.com/lemoony/snipkit/internal/utils/titleheader"
)

const defaultSuffix = ".sh"

var (
	ErrPathOutsideLibrary = errors.New("path is outside of the file system library")
	ErrSnippetExists      = errors.New("a snippet file with this name already exists")
	ErrTagsNotSupported   = errors.New("the file system library does not support tags")
	ErrInvalidTitle       = errors.New("invalid title: must not be empty or contain line breaks")
	ErrInvalidFilename    = errors.New("invalid filename")
	ErrSnippetNotFound    = errors.New("snippet not found in file system library")
	ErrNoLibraryPath      = errors.New("no library path configured for the file system library")

	nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)
)

// CreateSnippet writes a new snippet file into the library path which is also used for assistant snippets
// (see assistantLibraryPathIndex). Existing files are never overwritten.
func (m *Manager) CreateSnippet(draft model.SnippetDraft) (model.SnippetWriteResult, error) {
	if len(draft.Tags) > 0 {
		return model.SnippetWriteResult{}, ErrTagsNotSupported
	}
	if err := validateTitle(draft.Title); err != nil {
		return model.SnippetWriteResult{}, err
	}

	libraryDir, err := m.writeLibraryDir()
	if err != nil {
		return model.SnippetWriteResult{}, err
	}

	filename := draft.Filename
	if filename == "" {
		filename = slugify(draft.Title) + defaultSuffix
	}

	filePath, err := m.resolveNewFilePath(libraryDir, filename)
	if err != nil {
		return model.SnippetWriteResult{}, err
	}

	log.Debug().Str("path", filePath).Str("title", draft.Title).Msg("Creating snippet in file system library")
	m.system.CreatePath(filePath)
	m.system.WriteFile(filePath, []byte(withTitleHeader(draft.Content, draft.Title)))

	return model.SnippetWriteResult{Snippet: m.newSnippet(filePath), Path: filePath}, nil
}

// UpdateSnippet updates title and/or content of an existing snippet file in place.
func (m *Manager) UpdateSnippet(id string, update model.SnippetUpdate) (model.SnippetWriteResult, error) {
	if update.Tags != nil {
		return model.SnippetWriteResult{}, ErrTagsNotSupported
	}

	filePath, libraryDir, ok := m.findSnippetPath(id)
	if !ok {
		return model.SnippetWriteResult{}, errors.WithStack(ErrSnippetNotFound)
	}
	if err := ensureWithin(libraryDir, filePath); err != nil {
		return model.SnippetWriteResult{}, err
	}

	raw := string(m.system.ReadFile(filePath))

	content := raw
	if update.Content != nil {
		content = *update.Content
	}

	title, hasTitle := titleheader.ParseTitleFromHeader(raw)
	if contentTitle, hasContentTitle := titleheader.ParseTitleFromHeader(content); hasContentTitle {
		title, hasTitle = contentTitle, true
	}
	if update.Title != nil {
		if err := validateTitle(*update.Title); err != nil {
			return model.SnippetWriteResult{}, err
		}
		title, hasTitle = *update.Title, true
	}

	newContent := titleheader.PruneTitleHeader(content)
	if hasTitle {
		newContent = withTitleHeader(content, title)
	}

	log.Debug().Str("path", filePath).Msg("Updating snippet in file system library")
	m.system.WriteFile(filePath, []byte(newContent))

	return model.SnippetWriteResult{Snippet: m.newSnippet(filePath), Path: filePath}, nil
}

func (m *Manager) writeLibraryDir() (string, error) {
	index := m.config.AssistantLibraryPathIndex
	if index < 0 || index >= len(m.config.LibraryPath) {
		return "", ErrNoLibraryPath
	}
	return m.config.LibraryPath[index], nil
}

func (m *Manager) resolveNewFilePath(libraryDir, filename string) (string, error) {
	if filepath.IsAbs(filename) || strings.ContainsAny(filename, "\r\n\x00") {
		return "", errors.Wrapf(ErrInvalidFilename, "%q must be a relative path", filename)
	}

	cleaned := filepath.Clean(filename)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", errors.Wrapf(ErrPathOutsideLibrary, "%q", filename)
	}

	if !checkSuffix(filepath.Base(cleaned), m.suffixRegex) {
		return "", errors.Wrapf(
			ErrInvalidFilename, "%q does not match any configured suffix [%s]", filename, strings.Join(m.config.SuffixRegex, ", "),
		)
	}

	filePath := filepath.Join(libraryDir, cleaned)
	if err := ensureWithin(libraryDir, filePath); err != nil {
		return "", err
	}

	if m.system.FileExists(filePath) {
		return "", errors.Wrapf(ErrSnippetExists, "%s", filePath)
	}

	return filePath, nil
}

func (m *Manager) findSnippetPath(id string) (string, string, bool) {
	for _, dir := range m.config.LibraryPath {
		for _, s := range m.snippetsFromDir(dir) {
			if impl, ok := s.(*snippetImpl); ok && impl.GetID() == id {
				return impl.path, dir, true
			}
		}
	}
	return "", "", false
}

// ensureWithin checks that target (after resolving symlinks) is located inside root.
func ensureWithin(root, target string) error {
	realRoot := resolveExisting(root)
	realTarget := resolveExisting(target)

	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.Wrapf(ErrPathOutsideLibrary, "%s is not inside %s", target, root)
	}
	return nil
}

// resolveExisting returns the absolute path with all symlinks resolved for the longest existing prefix of p.
func resolveExisting(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}

	current := abs
	var rest []string
	for {
		if resolved, evalErr := filepath.EvalSymlinks(current); evalErr == nil {
			return filepath.Join(append([]string{resolved}, rest...)...)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return abs
		}
		rest = append([]string{filepath.Base(current)}, rest...)
		current = parent
	}
}

func withTitleHeader(content, title string) string {
	body := titleheader.PruneTitleHeader(content)
	// formatSnippet adds a blank line after the shebang itself, so drop blank lines which follow the shebang
	if shebang, rest, found := strings.Cut(body, "\n"); found && strings.HasPrefix(shebang, "#!") {
		body = shebang + "\n" + strings.TrimLeft(rest, "\n")
	}
	result := formatSnippet(body, title)
	if !strings.HasSuffix(result, "\n") {
		result += "\n"
	}
	return result
}

func validateTitle(title string) error {
	if strings.TrimSpace(title) == "" || strings.ContainsAny(title, "\r\n") {
		return ErrInvalidTitle
	}
	return nil
}

func slugify(title string) string {
	slug := strings.Trim(nonSlugChars.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if slug == "" {
		return "snippet"
	}
	return slug
}

func (m *Manager) newSnippet(filePath string) model.Snippet {
	fileName := filepath.Base(filePath)
	return &snippetImpl{
		id:   idutil.FormatSnippetID(filePath, idPrefix),
		path: filePath,
		tags: []string{},
		contentFunc: func() string {
			contents := string(m.system.ReadFile(filePath))
			if m.config.HideTitleInPreview {
				contents = pruneTitleHeader(strings.NewReader(contents))
			}
			return contents
		},
		titleFunc: func() string {
			if m.config.LazyOpen {
				return fileName
			}
			return m.getSnippetName(filePath)
		},
	}
}

// SnippetPath returns the file which holds the snippet with the given ID.
func (m *Manager) SnippetPath(id string) (string, bool) {
	filePath, _, ok := m.findSnippetPath(id)
	return filePath, ok
}
