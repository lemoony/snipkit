package parser

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/lemoony/snipkit/internal/model"
)

const testSnippetPresets = `#!/bin/bash
# ${HOST} Name: Host
# ${USER} Name: User
# @preset lab Description: The lab machine
# @preset lab: HOST=lab-01, USER=admin
# @preset csv: HOST=a\,b
# @preset csv: USER=me
ssh ${USER}@${HOST}
`

func Test_ParsePresets(t *testing.T) {
	presets := ParsePresets(testSnippetPresets)
	assert.Equal(t, []model.Preset{
		{
			Name:        "lab",
			Description: "The lab machine",
			Values:      []model.ParameterValue{{Key: "HOST", Value: "lab-01"}, {Key: "USER", Value: "admin"}},
		},
		{
			Name:   "csv",
			Values: []model.ParameterValue{{Key: "HOST", Value: "a,b"}, {Key: "USER", Value: "me"}},
		},
	}, presets)
}

func Test_ParsePresets_none(t *testing.T) {
	assert.Empty(t, ParsePresets(testSnippet1))
}

func Test_SetPreset_new(t *testing.T) {
	snippet := "#!/bin/bash\n# ${HOST} Name: Host\n# ${USER} Name: User\nssh ${USER}@${HOST}\n"
	result, err := SetPreset(snippet, model.Preset{
		Name:        "prod",
		Description: "Production",
		Values:      []model.ParameterValue{{Key: "HOST", Value: "x,y"}, {Key: "USER", Value: "root"}},
	})
	assert.NoError(t, err)
	assert.Equal(t, `#!/bin/bash
# ${HOST} Name: Host
# ${USER} Name: User
# @preset prod Description: Production
# @preset prod: HOST=x\,y, USER=root
ssh ${USER}@${HOST}
`, result)

	// round trip
	presets := ParsePresets(result)
	assert.Len(t, presets, 1)
	assert.Equal(t, "x,y", presets[0].Values[0].Value)
}

func Test_SetPreset_replaceExisting(t *testing.T) {
	result, err := SetPreset(testSnippetPresets, model.Preset{
		Name:   "lab",
		Values: []model.ParameterValue{{Key: "HOST", Value: "lab-02"}},
	})
	assert.NoError(t, err)
	assert.Equal(t, `#!/bin/bash
# ${HOST} Name: Host
# ${USER} Name: User
# @preset lab: HOST=lab-02
# @preset csv: HOST=a\,b
# @preset csv: USER=me
ssh ${USER}@${HOST}
`, result)
}

func Test_SetPreset_noParameterComments(t *testing.T) {
	result, err := SetPreset("#!/bin/sh\necho hi", model.Preset{
		Name: "x", Values: []model.ParameterValue{{Key: "A", Value: "1"}},
	})
	assert.NoError(t, err)
	assert.Equal(t, "#!/bin/sh\n# @preset x: A=1\necho hi", result)
}

func Test_SetPreset_invalid(t *testing.T) {
	tests := []struct {
		name   string
		preset model.Preset
	}{
		{name: "invalid name", preset: model.Preset{Name: "has space"}},
		{name: "invalid key", preset: model.Preset{Name: "a", Values: []model.ParameterValue{{Key: "1A", Value: "x"}}}},
		{name: "line break", preset: model.Preset{Name: "a", Values: []model.ParameterValue{{Key: "A", Value: "x\ny"}}}},
		{name: "trailing backslash", preset: model.Preset{Name: "a", Values: []model.ParameterValue{{Key: "A", Value: "x\\"}}}},
		{name: "description line break", preset: model.Preset{Name: "a", Description: "x\ny"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := SetPreset(testSnippetPresets, tt.preset)
			assert.Error(t, err)
		})
	}
}

func Test_ValidateComments(t *testing.T) {
	snippet := `# ${HOST} Name: Host
# ${HOST} Nam: typo
#${USER} Name: missing space
# @preset lab: HOST=lab, OTHER=x, broken
# @preset bad name: HOST=x
echo ${HOST}
`
	warnings := ValidateComments(snippet)
	assert.Equal(t, []string{
		`line 2: not a valid parameter comment: "# ${HOST} Nam: typo"`,
		`line 3: not a valid parameter comment: "#${USER} Name: missing space"`,
		`line 4: preset lab: unknown parameter OTHER`,
		`line 4: preset lab: invalid entry "broken" (expected KEY=value)`,
		`line 5: not a valid preset comment: "# @preset bad name: HOST=x"`,
	}, warnings)

	assert.Empty(t, ValidateComments(testSnippetPresets))
}

func Test_CreateSnippet_prunesPresetComments(t *testing.T) {
	snippet := "# ${A} Name: A\n# @preset x: A=1\necho ${A}"
	result := CreateSnippet(snippet, ParseParameters(snippet), []string{"v"}, model.SnippetFormatOptions{
		ParamMode: model.SnippetParamModeReplace,
	})
	assert.Equal(t, "echo v", result)
}
