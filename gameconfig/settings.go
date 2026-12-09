// Package gameconfig reads a builder's Game project settings.
package gameconfig

import "github.com/janearc/game/internal/config"

// ProjectSettings reads the Game config under configHome for project. Its
// path expansion uses home. Project settings override global settings.
// A missing config returns no settings. This reads no repository files
// and runs no hooks.
func ProjectSettings(configHome, home,
	project string) (map[string]string, error) {
	return config.ReadProjectSettings(configHome, home, project)
}
