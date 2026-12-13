package config

import (
	"emperror.dev/errors"
	"gopkg.in/yaml.v3"
)

const (
	VersionFrom = "1.3.0"
	VersionTo   = "1.4.0"
)

func Migrate(old []byte) []byte {
	var config versionWrapper

	if err := yaml.Unmarshal(old, &config); err != nil {
		panic(err)
	}

	if config.Version != VersionFrom {
		panic(errors.Errorf("Invalid version for migration to v1.4.0: %s", config.Version))
	}

	config.Version = VersionTo
	config.Config.MCP = map[string]interface{}{
		"allowExec":  false,
		"allowWrite": false,
		"gitCommit":  false,
	}

	configBytes, err := yaml.Marshal(config)
	if err != nil {
		panic(err)
	}
	return configBytes
}

type versionWrapper struct {
	Version string     `yaml:"version"`
	Config  configV140 `yaml:"config"`
}

type configV140 struct {
	Style              map[string]interface{} `yaml:"style"`
	Editor             string                 `yaml:"editor"`
	DefaultRootCommand string                 `yaml:"defaultRootCommand"`
	FuzzySearch        bool                   `yaml:"fuzzySearch"`
	SecretStorage      string                 `yaml:"secretStorage"`
	Script             map[string]interface{} `yaml:"scripts"`
	Assistant          map[string]interface{} `yaml:"assistant"`
	MCP                map[string]interface{} `yaml:"mcp"`
	Manager            map[string]interface{} `yaml:"manager"`
}
