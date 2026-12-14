package fslibrary

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/lemoony/snipkit/internal/model"
	"github.com/lemoony/snipkit/internal/utils/system"
)

func newWriterTestManager(t *testing.T, cfg Config) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	cfg.Enabled = true
	cfg.LibraryPath = []string{dir}
	if cfg.SuffixRegex == nil {
		cfg.SuffixRegex = []string{".sh"}
	}
	manager, err := NewManager(WithSystem(system.NewSystem()), WithConfig(cfg))
	assert.NoError(t, err)
	return manager, dir
}

func Test_CreateSnippet(t *testing.T) {
	manager, dir := newWriterTestManager(t, Config{})

	result, err := manager.CreateSnippet(model.SnippetDraft{
		Title:   "Echo Something!",
		Content: "#!/bin/bash\n# ${MSG} Name: Message\necho ${MSG}\n",
	})
	assert.NoError(t, err)

	expectedPath := filepath.Join(dir, "echo-something.sh")
	assert.Equal(t, expectedPath, result.Path)
	assert.Equal(t, "Echo Something!", result.Snippet.GetTitle())
	assert.Len(t, result.Snippet.GetParameters(), 1)

	contents, err := os.ReadFile(expectedPath)
	assert.NoError(t, err)
	assert.Equal(t, "#!/bin/bash\n\n#\n# Echo Something!\n#\n\n# ${MSG} Name: Message\necho ${MSG}\n", string(contents))

	// the new snippet is visible with the same ID
	snippets := manager.GetSnippets()
	assert.Len(t, snippets, 1)
	assert.Equal(t, result.Snippet.GetID(), snippets[0].GetID())
}

func Test_CreateSnippet_subdirectory(t *testing.T) {
	manager, dir := newWriterTestManager(t, Config{})
	result, err := manager.CreateSnippet(model.SnippetDraft{Title: "x", Filename: "docker/prune.sh", Content: "echo"})
	assert.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "docker", "prune.sh"), result.Path)
	assert.FileExists(t, result.Path)
}

func Test_CreateSnippet_errors(t *testing.T) {
	tests := []struct {
		name     string
		draft    model.SnippetDraft
		expected error
	}{
		{"path escape", model.SnippetDraft{Title: "x", Filename: "../escape.sh"}, ErrPathOutsideLibrary},
		{"nested path escape", model.SnippetDraft{Title: "x", Filename: "a/../../escape.sh"}, ErrPathOutsideLibrary},
		{"absolute path", model.SnippetDraft{Title: "x", Filename: "/tmp/abs.sh"}, ErrInvalidFilename},
		{"wrong suffix", model.SnippetDraft{Title: "x", Filename: "foo.py"}, ErrInvalidFilename},
		{"empty title", model.SnippetDraft{Title: " "}, ErrInvalidTitle},
		{"title with line break", model.SnippetDraft{Title: "a\nb"}, ErrInvalidTitle},
		{"tags", model.SnippetDraft{Title: "x", Tags: []string{"a"}}, ErrTagsNotSupported},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manager, _ := newWriterTestManager(t, Config{})
			_, err := manager.CreateSnippet(tt.draft)
			assert.ErrorIs(t, err, tt.expected)
		})
	}
}

func Test_CreateSnippet_symlinkEscape(t *testing.T) {
	manager, dir := newWriterTestManager(t, Config{})
	outside := t.TempDir()
	assert.NoError(t, os.Symlink(outside, filepath.Join(dir, "link")))

	_, err := manager.CreateSnippet(model.SnippetDraft{Title: "x", Filename: "link/evil.sh", Content: "echo"})
	assert.ErrorIs(t, err, ErrPathOutsideLibrary)
	assert.NoFileExists(t, filepath.Join(outside, "evil.sh"))
}

func Test_CreateSnippet_doesNotOverwrite(t *testing.T) {
	manager, dir := newWriterTestManager(t, Config{})
	path := filepath.Join(dir, "exists.sh")
	assert.NoError(t, os.WriteFile(path, []byte("original"), 0o600))

	_, err := manager.CreateSnippet(model.SnippetDraft{Title: "x", Filename: "exists.sh", Content: "new"})
	assert.ErrorIs(t, err, ErrSnippetExists)

	contents, _ := os.ReadFile(path)
	assert.Equal(t, "original", string(contents))
}

func Test_CreateSnippet_invalidLibraryIndex(t *testing.T) {
	manager, _ := newWriterTestManager(t, Config{AssistantLibraryPathIndex: 3})
	_, err := manager.CreateSnippet(model.SnippetDraft{Title: "x", Content: "echo"})
	assert.ErrorIs(t, err, ErrNoLibraryPath)
}

func Test_UpdateSnippet(t *testing.T) {
	manager, dir := newWriterTestManager(t, Config{HideTitleInPreview: true})
	path := filepath.Join(dir, "snippet.sh")
	assert.NoError(t, os.WriteFile(path, []byte("#\n# Old title\n#\n\necho old\n"), 0o600))

	id := manager.GetSnippets()[0].GetID()

	// update content only: title header is kept
	newContent := "# ${A} Name: A\necho ${A}\n"
	result, err := manager.UpdateSnippet(id, model.SnippetUpdate{Content: &newContent})
	assert.NoError(t, err)
	assert.Equal(t, "Old title", result.Snippet.GetTitle())
	assert.Len(t, result.Snippet.GetParameters(), 1)
	contents, _ := os.ReadFile(path)
	assert.Equal(t, "#\n# Old title\n#\n\n# ${A} Name: A\necho ${A}\n", string(contents))

	// update title only: content is kept
	newTitle := "New title"
	result, err = manager.UpdateSnippet(id, model.SnippetUpdate{Title: &newTitle})
	assert.NoError(t, err)
	assert.Equal(t, "New title", result.Snippet.GetTitle())
	assert.Equal(t, "# ${A} Name: A\necho ${A}", result.Snippet.GetContent())
	assert.Equal(t, id, result.Snippet.GetID())
}

func Test_UpdateSnippet_errors(t *testing.T) {
	manager, dir := newWriterTestManager(t, Config{})
	assert.NoError(t, os.WriteFile(filepath.Join(dir, "a.sh"), []byte("echo"), 0o600))
	id := manager.GetSnippets()[0].GetID()

	_, err := manager.UpdateSnippet("unknown", model.SnippetUpdate{})
	assert.ErrorIs(t, err, ErrSnippetNotFound)

	tags := []string{"x"}
	_, err = manager.UpdateSnippet(id, model.SnippetUpdate{Tags: &tags})
	assert.ErrorIs(t, err, ErrTagsNotSupported)

	invalid := "a\nb"
	_, err = manager.UpdateSnippet(id, model.SnippetUpdate{Title: &invalid})
	assert.ErrorIs(t, err, ErrInvalidTitle)
}

func Test_UpdateSnippet_symlinkedFileOutsideLibrary(t *testing.T) {
	manager, dir := newWriterTestManager(t, Config{})
	outsideFile := filepath.Join(t.TempDir(), "outside.sh")
	assert.NoError(t, os.WriteFile(outsideFile, []byte("echo outside"), 0o600))
	assert.NoError(t, os.Symlink(outsideFile, filepath.Join(dir, "linked.sh")))

	id := manager.GetSnippets()[0].GetID()
	content := "echo changed"
	_, err := manager.UpdateSnippet(id, model.SnippetUpdate{Content: &content})
	assert.ErrorIs(t, err, ErrPathOutsideLibrary)

	contents, _ := os.ReadFile(outsideFile)
	assert.Equal(t, "echo outside", string(contents))
}
