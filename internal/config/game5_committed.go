package config

import (
	"fmt"
	"path"
	"strings"
)

// Game5Source is one regular configuration file from a committed tree.
// Path is slash-separated and begins with .game5/.
type Game5Source struct {
	Path string
	Body string
}

// Game5Part keeps the settings and source of one committed .game5 file.
type Game5Part struct {
	Path     string
	Settings Config
}

// ParseGame5Sources reads committed files with the directory's normal
// ordering, variable scope and folder rules, without reading the worktree.
// It keeps each file's settings separate so a caller can name their source.
func ParseGame5Sources(repo string, files []Game5Source) ([]Game5Part, error) {
	bodies := make(map[string]string, len(files))
	var names []string
	for _, file := range files {
		rel := file.Path
		if path.Clean(rel) != rel || !strings.HasPrefix(rel, Game5+"/") ||
			!strings.HasSuffix(rel, game5File) {
			return nil, fmt.Errorf("invalid .game5 source path %q", rel)
		}
		if !Game5Reads(rel) {
			continue
		}
		if _, found := bodies[rel]; found {
			return nil, fmt.Errorf("duplicate .game5 source %q", rel)
		}
		bodies[rel] = file.Body
		names = append(names, rel)
	}
	read := directory{repo: repo, said: map[string]string{}}
	var parts []Game5Part
	for _, rel := range ordered(names) {
		var cfg Config
		read.cfg = &cfg
		read.file(rel, bodies[rel])
		if len(read.failed) > 0 {
			return nil, read.failed[len(read.failed)-1]
		}
		parts = append(parts, Game5Part{Path: rel, Settings: cfg})
	}
	return parts, nil
}

// containsSkipped says whether the directory holds results, not settings.
func containsSkipped(folder string) bool {
	for _, each := range skipped {
		if folder == each {
			return true
		}
	}
	return false
}

// Game5Reads says whether a regular path is read as a .game5 setting.
func Game5Reads(rel string) bool {
	if path.Clean(rel) != rel || !strings.HasPrefix(rel, Game5+"/") ||
		!strings.HasSuffix(rel, game5File) {
		return false
	}
	folders := strings.Split(path.Dir(rel), "/")
	if len(folders) == 1 {
		return true
	}
	if containsSkipped(folders[1]) {
		return false
	}
	_, ok := KeyFor(folders[1])
	return ok
}
