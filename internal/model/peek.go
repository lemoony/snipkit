package model

// Peek is a short structured description of a snippet which allows to understand what a snippet does without
// reading the full script. It is stored as "# @peek <field>: <value>" comments in the snippet.
type Peek struct {
	Summary  string
	Purpose  string
	UseWhen  string
	Inputs   string
	Effects  string
	Risk     string
	Requires string
	Outline  []string
	Related  []string
	Keywords []string
	// Hash is the hash of the snippet body at the time the peek was written.
	Hash string
}
