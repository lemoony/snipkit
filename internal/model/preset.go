package model

// Preset is a named set of parameter values which is stored alongside a snippet.
type Preset struct {
	Name        string
	Description string
	Values      []ParameterValue
}
