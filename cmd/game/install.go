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

// installVerb copies the running game to the chosen directory. --dir takes
// precedence over GAME_INSTALL_DIR, which takes precedence over ~/.local/bin.
func installVerb(_ repo.Repo, _ config.Config, call pzm.Call) error {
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
	source, err := os.Executable()
	if err != nil {
		return fmt.Errorf("install: find game: %w", err)
	}
	return installGame(source, dir, call.Out())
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
			fmt.Errorf("replace game: %w", err))
	}
	if backup != "" {
		if err := os.Remove(backup); err != nil {
			return fmt.Errorf("remove old signature %s: %w", backup, err)
		}
	}
	return nil
}

// installGame stages both files. Copying a signature does not vouch for it.
func installGame(source, dir string, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("install: make directory: %w", err)
	}
	binary, err := stageInstall(source, dir, 0o755, false)
	if err != nil {
		return fmt.Errorf("install: stage game: %w", err)
	}
	defer os.Remove(binary)
	signature, err := stageInstall(source+".sig", dir, 0o644, true)
	if err != nil {
		return fmt.Errorf("install: stage signature: %w", err)
	}
	if signature != "" {
		defer os.Remove(signature)
	}
	destination := filepath.Join(dir, "game")
	if err := installPair(binary, signature, destination); err != nil {
		return fmt.Errorf("install: %w", err)
	}
	_, err = fmt.Fprintf(out, "installed: %s\n", destination)
	return err
}
