package model

// SnippetDraft describes a new snippet which should be created by a manager.
type SnippetDraft struct {
	Title    string
	Filename string
	Content  string
	Tags     []string
}

// SnippetUpdate describes changes to an existing snippet. Nil fields are left untouched.
type SnippetUpdate struct {
	Title   *string
	Content *string
	Tags    *[]string
}

// SnippetWriteResult is returned by managers after a snippet has been written.
type SnippetWriteResult struct {
	Snippet Snippet
	// Path is the file which holds the snippet (if the manager is file-based).
	Path string
}
