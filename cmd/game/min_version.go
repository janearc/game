package main

import (
	"fmt"
	"io"
	"path/filepath"
	"runtime/debug"

	"github.com/janearc/game/internal/config"
)

// stampedVersion is the release game was built from, written in when game
// is built at a release's tag. a game built anywhere else, or built by go
// rather than by game, has none.
//
//ninja:vow decoy a test's child takes the version it is told to be
var stampedVersion = ""

// installNewer is the command that fetches the newest game.
const installNewer = "go install github.com/janearc/game/cmd/game@latest"

// gameVersion is the release this game is, as the stamp or go recorded
// it, or nothing when neither can say.
func gameVersion() string {
	recorded := recordedOf(debug.ReadBuildInfo())
	return versionOf(stampedVersion, recorded)
}

// recordedOf is the version go recorded of the main module, as
// debug.ReadBuildInfo gives it, or nothing when it gave no build info.
func recordedOf(info *debug.BuildInfo, ok bool) string {
	if !ok {
		return ""
	}
	return info.Main.Version
}

// versionOf is the stamped version when it is a release, else the one go
// recorded when it is a release, else nothing. go records a pseudo
// version or "(devel)" for a tree that is not at a tag, and neither says
// which release it is.
func versionOf(stamped, recorded string) string {
	for _, text := range []string{stamped, recorded} {
		_, ok := config.ParseVersion(text)
		if ok {
			return text
		}
	}
	return ""
}

// needGame refuses a game older than the dotfile or the .game asks for,
// saying which file asked, what it asked, what this game is and where a
// newer one is.
//
// a game built from the road has no release by design: game is pushed to
// the road, tested, then distributed, so a road build runs and says
// nothing.
func needGame(cfg config.Config, running string, errs io.Writer) error {
	least, asked := cfg.MinGame()
	if !asked {
		return nil
	}
	have, known := config.ParseVersion(running)
	if !known {
		return nil
	}
	if have.Before(least) {
		return tooOld(cfg.AskedBy(), least, have)
	}
	return nil
}

// tooOld is the refusal for a game older than a file asks for.
func tooOld(by string, least, have config.Version) error {
	return fmt.Errorf("%s asks for game %s or newer and this "+
		"game is %s. a newer one: %s", by, least, have, installNewer)
}

// olderThanAsked is what to show when loading failed with loadErr.
//
// an older game stops at the first key it does not know, before it
// reaches a game line, so each file's game line is read on its own.
//
// the ask that stands is the .game's when it has one and the dotfile's
// otherwise, as it is when both files load. if that asks for a game newer
// than this one, its refusal is shown. otherwise, or when this game
// cannot tell its version, the error is loadErr as it was.
func olderThanAsked(loadErr error, whose, repoDir, running string) error {
	have, known := config.ParseVersion(running)
	if !known {
		return loadErr
	}
	var stands error
	for _, ask := range []struct{ by, path string }{
		{"your game config",
			filepath.Join(whose, ".config", "game", "config")},
		{".game", filepath.Join(repoDir, ".game")},
	} {
		least, asked := config.GameAsked(ask.path)
		if !asked {
			continue
		}
		stands = nil
		if have.Before(least) {
			stands = tooOld(ask.by, least, have)
		}
	}
	if stands == nil {
		return loadErr
	}
	return stands
}
