package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/leftover"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/puzzlemouth/pzm"
)

// installVerb installs what this directory makes: in another Go module,
// each command game build left in bin/; in game's own, or outside any
// module, the running game.
//
// --dir takes precedence over GAME_INSTALL_DIR, then ~/.local/bin.
func installVerb(here repo.Repo, _ config.Config, call pzm.Call) error {
	if len(call.Args()) != 0 {
		return fmt.Errorf("install takes no arguments")
	}
	dir := installDir(call.Value("dir"), os.Getenv("GAME_INSTALL_DIR"))
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("install: find home: %w", err)
		}
		dir = filepath.Join(home, ".local", "bin")
	}
	if isOtherModule(here) {
		return installCommands(here, dir, call.Out())
	}
	source, err := os.Executable()
	if err != nil {
		return fmt.Errorf("install: find game: %w", err)
	}
	return installGame(source, dir, call.Out())
}

// isOtherModule reports a Go module that is not game's own. Until it did,
// game install run in barkeep's checkout reinstalled game.
func isOtherModule(here repo.Repo) bool {
	if _, err := os.Stat(here.Path("go.mod")); err != nil {
		listed, _ := commandsOf(here.Dir())
		return len(listed) > 0
	}
	return !isGameModule(here)
}

// installCommands installs bin/<name> for every cmd/<name>, as game build
// names them. It builds nothing: if any command is not built, it says
// which and installs none.
func installCommands(here repo.Repo, dir string, out io.Writer) error {
	listed, err := commandsOf(here.Dir())
	if err != nil {
		return fmt.Errorf("install: %w", err)
	}
	if _, err := os.ReadDir(here.Path("cmd")); err != nil && len(listed) == 0 {
		return fmt.Errorf("install: no commands under cmd: %w", err)
	}
	var names []string
	for _, each := range listed {
		name := each.Name
		if _, err := os.Stat(here.Path("bin", name)); err != nil {
			return fmt.Errorf("install: bin/%s is not built; "+
				"run game build first", name)
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return errors.New("install: no module of this repository has " +
			"commands under its cmd")
	}
	for _, name := range names {
		built := here.Path("bin", name)
		if err := installProgram(built, dir, name, out); err != nil {
			return err
		}
	}
	return nil
}

// installDir resolves the explicit directory and the machine's default.
func installDir(flag, environment string) string {
	if flag != "" {
		return flag
	}
	return environment
}

// stageCopy puts a file beside its destination before it is installed.
func stageCopy(in io.Reader, dir string, mode os.FileMode) (string, error) {
	file, err := os.CreateTemp(dir, ".game-install-*")
	if err != nil {
		return "", err
	}
	if _, err = io.Copy(file, in); err == nil {
		err = file.Chmod(mode)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", errors.Join(err, leftover.Remove(file.Name()))
	}
	return file.Name(), nil
}

// stageInstall opens and copies the executable or its optional sidecar.
func stageInstall(source, dir string, mode os.FileMode,
	optional bool) (string, error) {
	in, err := os.Open(source)
	if optional && errors.Is(err, os.ErrNotExist) {
		_, statErr := os.Lstat(source)
		if errors.Is(statErr, os.ErrNotExist) {
			return "", nil
		}
		if statErr != nil {
			return "", statErr
		}
	}
	if err != nil {
		return "", err
	}
	defer in.Close()
	return stageCopy(in, dir, mode)
}

// signatureBackup reserves a temporary name for an existing signature.
func signatureBackup(dir string) (string, error) {
	file, err := os.CreateTemp(dir, ".game-signature-*")
	if err != nil {
		return "", fmt.Errorf("stage old signature: %w", err)
	}
	backup := file.Name()
	if err := file.Close(); err != nil {
		return "", errors.Join(
			fmt.Errorf("stage old signature: %w", err),
			leftover.Remove(backup))
	}
	return backup, nil
}

// holdSignature moves an existing regular signature aside while a new pair
// is installed. It refuses symlinks and directories rather than replacing
// or removing something whose owner may not mean it to be replaced.
func holdSignature(path, dir string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect old signature: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("existing signature is not a regular file")
	}
	backup, err := signatureBackup(dir)
	if err != nil {
		return "", err
	}
	if err := os.Rename(path, backup); err != nil {
		return "", errors.Join(
			fmt.Errorf("move old signature: %w", err),
			leftover.Remove(backup))
	}
	return backup, nil
}

// restoreSignature returns the previous sidecar after a failed replacement.
// If it cannot, its backup remains on disk and the error names it.
func restoreSignature(path, backup string, installed bool, cause error) error {
	if installed {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			cause = errors.Join(cause, fmt.Errorf("remove new signature: %w", err))
		}
	}
	if backup != "" {
		if err := os.Rename(backup, path); err != nil {
			cause = errors.Join(cause,
				fmt.Errorf("restore signature from %s: %w", backup, err))
		}
	}
	return cause
}

// installPair changes the sidecar first, then replaces the executable.
// A reader racing the two renames may see a mismatch, which fails closed.
func installPair(binary, signature, destination string) error {
	oldSig := destination + ".sig"
	backup, err := holdSignature(oldSig, filepath.Dir(destination))
	if err != nil {
		return err
	}
	if signature != "" {
		if err := os.Rename(signature, oldSig); err != nil {
			return restoreSignature(oldSig, backup, false,
				fmt.Errorf("replace signature: %w", err))
		}
	}
	if err := os.Rename(binary, destination); err != nil {
		return restoreSignature(oldSig, backup, signature != "",
			fmt.Errorf("replace %s: %w", filepath.Base(destination), err))
	}
	if backup != "" {
		if err := os.Remove(backup); err != nil {
			return fmt.Errorf("remove old signature %s: %w", backup, err)
		}
	}
	return nil
}

// installGame installs the running game's binary and signature as game.
func installGame(source, dir string, out io.Writer) error {
	return installProgram(source, dir, "game", out)
}

// installProgram stages both files and installs them under name. Copying a
// signature does not vouch for it.
func installProgram(source, dir, name string, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("install: make directory: %w", err)
	}
	binary, err := stageInstall(source, dir, 0o755, false)
	if err != nil {
		return fmt.Errorf("install: stage %s: %w", name, err)
	}
	defer os.Remove(binary)
	signature, err := stageInstall(source+".sig", dir, 0o644, true)
	if err != nil {
		return fmt.Errorf("install: stage signature: %w", err)
	}
	if signature != "" {
		defer os.Remove(signature)
	}
	destination := filepath.Join(dir, name)
	if err := installPair(binary, signature, destination); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	_, err = fmt.Fprintf(out, "installed: %s\n", destination)
	return err
}
