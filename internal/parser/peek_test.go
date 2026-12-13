package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/lemoony/snipkit/internal/model"
)

const testSnippetPeek = `#!/bin/bash

#
# Backup home
#

# @peek summary: Creates a tarball of the home directory.
# @peek summary: The archive is written to /tmp.
# @peek purpose: Back up the home directory
# @peek risk: read-only
# @peek outline: collect files
# @peek outline: write archive
# @peek keywords: backup, tar\, gzip
# @peek related: Restore home, Prune backups
# ${TARGET} Name: Target
tar czf ${TARGET} ~
`

func Test_ParsePeek(t *testing.T) {
	peek, found := ParsePeek(testSnippetPeek)
	assert.True(t, found)
	assert.Equal(t, model.Peek{
		Summary:  "Creates a tarball of the home directory. The archive is written to /tmp.",
		Purpose:  "Back up the home directory",
		Risk:     "read-only",
		Outline:  []string{"collect files", "write archive"},
		Keywords: []string{"backup", "tar, gzip"},
		Related:  []string{"Restore home", "Prune backups"},
	}, peek)

	_, found = ParsePeek(testSnippet1)
	assert.False(t, found)
}

func Test_PeekBodyHash(t *testing.T) {
	body := "# ${TARGET} Name: Target\ntar czf ${TARGET} ~\n"

	// title header, peek lines, blank lines and trailing whitespace are ignored
	same := "#\n# Title\n#\n\n# @peek purpose: y\n# @peek hash: abc\n\n# ${TARGET} Name: Target  \ntar czf ${TARGET} ~\n\n"
	assert.Equal(t, PeekBodyHash(body), PeekBodyHash(same))

	// any other change of the file invalidates the hash
	assert.NotEqual(t, PeekBodyHash(body), PeekBodyHash("# ${TARGET} Name: Target\nrm -rf ~\n"))
	assert.NotEqual(t, PeekBodyHash(body), PeekBodyHash("# ${TARGET} Name: Destination\ntar czf ${TARGET} ~\n"))
	assert.NotEqual(t, PeekBodyHash(body), PeekBodyHash(body+"# @preset p: TARGET=x\n"))
	assert.Len(t, PeekBodyHash(body), peekHashLength)
}

func Test_RemovePeek(t *testing.T) {
	assert.Equal(t, "#!/bin/sh\necho", RemovePeek("#!/bin/sh\n# @peek purpose: x\n#@peek broken\necho"))
}

func Test_SetPeek_new(t *testing.T) {
	snippet := "#!/bin/bash\n\n#\n# Title\n#\n\n# ${A} Name: A\necho ${A}\n"
	result, err := SetPeek(snippet, model.Peek{Purpose: "Echo", Risk: PeekRiskReadOnly, Keywords: []string{"a,b", "c"}})
	assert.NoError(t, err)
	assert.Equal(t, "#!/bin/bash\n\n#\n# Title\n#\n"+
		"# @peek purpose: Echo\n# @peek risk: read-only\n# @peek keywords: a\\,b, c\n# @peek hash: "+PeekBodyHash(snippet)+"\n"+
		"\n# ${A} Name: A\necho ${A}\n", result)

	peek, found := ParsePeek(result)
	assert.True(t, found)
	assert.Equal(t, PeekBodyHash(result), peek.Hash)
}

func Test_SetPeek_replacesExisting(t *testing.T) {
	result, err := SetPeek(testSnippetPeek, model.Peek{Purpose: "New"})
	assert.NoError(t, err)
	peek, _ := ParsePeek(result)
	assert.Equal(t, "New", peek.Purpose)
	assert.Empty(t, peek.Summary)
	assert.Contains(t, result, "#\n\n# @peek purpose: New\n# @peek hash: ")
}

func Test_SetPeek_noHeader(t *testing.T) {
	result, err := SetPeek("echo hi", model.Peek{Purpose: "Greet"})
	assert.NoError(t, err)
	assert.Equal(t, "# @peek purpose: Greet\n# @peek hash: "+PeekBodyHash("echo hi")+"\necho hi", result)
}

func Test_SetPeek_invalid(t *testing.T) {
	_, err := SetPeek("echo", model.Peek{Risk: "dangerous"})
	assert.ErrorIs(t, err, ErrInvalidPeek)
	_, err = SetPeek("echo", model.Peek{Purpose: "a\nb"})
	assert.ErrorIs(t, err, ErrInvalidPeek)
}

func Test_ValidateComments_peek(t *testing.T) {
	warnings := ValidateComments("# @peek risk: dangerous\n# @peek flavor: blue\n#@peek purpose missing colon\necho")
	assert.Equal(t, []string{
		`line 1: invalid peek risk "dangerous"`,
		`line 2: unknown peek field "flavor"`,
		`line 3: not a valid peek comment: "#@peek purpose missing colon"`,
	}, warnings)
	assert.Empty(t, ValidateComments(testSnippetPeek))
}

func Test_CreateSnippet_prunesPeekComments(t *testing.T) {
	snippet := "# @peek purpose: x\n# ${A} Name: A\necho ${A}"
	result := CreateSnippet(snippet, ParseParameters(snippet), []string{"v"}, model.SnippetFormatOptions{
		ParamMode: model.SnippetParamModeReplace,
	})
	assert.Equal(t, "echo v", result)
}
