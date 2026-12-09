package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/janearc/game/internal/leftover"
)

// stagedBuildDigest catches a binary changing while its signature is being
// checked or made, before either file can replace the previous build.
func stagedBuildDigest(path string) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	file, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return digest, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return digest, err
	}
	if !info.Mode().IsRegular() {
		return digest, errors.New("staged game is not a regular file")
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return digest, err
	}
	copy(digest[:], hash.Sum(nil))
	return digest, nil
}

// maxBuildSignature is far above an Ed25519 SSH signature, but keeps a
// malformed sidecar from making a build copy an arbitrarily large file.
const maxBuildSignature = 16 * 1024

// sayStayed says on errs that a staged copy could not be removed, if it
// could not. It is only said: no build fails for a copy it did not need.
func sayStayed(errs io.Writer, stayed error) {
	if stayed != nil {
		fmt.Fprintf(errs, "build: a staged signature stayed: %v\n", stayed)
	}
}

// reuseBuildSignature stages a copy of the existing sidecar and verifies it
// against the new binary and selected public key. A missing or nonmatching
// signature needs a new approval. Other I/O and verifier failures are errors,
// so they do not trigger an unexpected approval request.
func reuseBuildSignature(dir, binary, existing, public string,
	errs io.Writer) (string, error) {
	file, err := os.OpenFile(existing,
		os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("build: open existing signature: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("build: existing signature is not a regular file")
	}
	if info.Size() > maxBuildSignature {
		return "", nil
	}
	staged, err := stageCopy(io.LimitReader(file, maxBuildSignature+1),
		filepath.Dir(binary), 0o600)
	if err != nil {
		return "", fmt.Errorf("build: stage existing signature: %w", err)
	}
	if err := checkBuildSignature(dir, binary, staged, public); err != nil {
		stayed := leftover.Remove(staged)
		var failed *exec.ExitError
		if errors.As(err, &failed) &&
			(failed.ExitCode() == 1 || failed.ExitCode() == 255) {
			sayStayed(errs, stayed)
			return "", nil
		}
		return "", errors.Join(fmt.Errorf(
			"build: check existing signature: %w", err), stayed)
	}
	if err := os.Chmod(staged, 0o644); err != nil {
		return "", errors.Join(
			fmt.Errorf("build: prepare existing signature: %w", err),
			leftover.Remove(staged))
	}
	return staged, nil
}
