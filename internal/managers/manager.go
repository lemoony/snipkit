package managers

import "github.com/lemoony/snipkit/internal/model"

type Manager interface {
	Key() model.ManagerKey
	Info() []model.InfoLine
	GetSnippets() []model.Snippet
	Sync(model.SyncEventChannel)
	SaveAssistantSnippet(snippetTitle string, filename string, contents []byte)
}

// SnippetWriter is implemented by managers which can create and update snippets in place.
type SnippetWriter interface {
	CreateSnippet(draft model.SnippetDraft) (model.SnippetWriteResult, error)
	UpdateSnippet(id string, update model.SnippetUpdate) (model.SnippetWriteResult, error)
}

// SnippetLocator is implemented by file-based managers which can tell where a snippet is stored.
type SnippetLocator interface {
	SnippetPath(id string) (string, bool)
}
