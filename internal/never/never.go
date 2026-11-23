// Package never bakes game's never-words in. It reads the list that
// game's config names, ~/.config/game/sweep.words unless the config's
// words line says otherwise.
//
// It writes internal/sweep/never/hashes: a salt, then the salted sha-256
// of each word or name, one to a line. go embeds that file when game is
// built, so the binary carries hashes and never the words.
//
// game build calls it before it compiles game, in the process, with the
// words path its config holds and the directory it is building in.
//
// The salt is made once and kept beside the list, in sweep.salt, so the
// same list makes the same hashes and the same sources still build the
// same binary.
//
// With no list, or an empty one, it refuses to replace existing hashes.
// Without existing hashes, the game built does everything but release,
// and says why when asked to.
//
// An entry longer than three words is refused by its place in the list,
// never by its words, which are not printed anywhere.
package never

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/sweep"
)

// ownerOnly is the mode the hashes and the salt are written with: the
// owner alone reads and writes them, defined as 0600 in sys/stat.h's
// bits.
const ownerOnly = 0o600

// saltBytes is how long a fresh salt is: sixteen random bytes, defined
// here as more than anyone will guess.
const saltBytes = 16

// Bake writes the never-word hashes into the game directory dir, from
// the list at words, and says what it did.
func Bake(words, dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	inside := filepath.Join("internal", "sweep", "never")
	at := filepath.Join(dir, inside)
	if _, err := root.Stat(inside); err != nil {
		return "", fmt.Errorf("%s is not here; bake from game's "+
			"directory: %w", at, err)
	}
	output := filepath.Join(inside, "hashes")
	out := filepath.Join(dir, output)
	list, err := sweep.Words(words)
	if err != nil {
		return "", err
	}
	if count.None(len(list)) {
		if _, err := root.Stat(output); err == nil {
			return "", fmt.Errorf("no never-words at %s, but hashes "+
				"already exist at %s; configure the list or remove "+
				"the hashes before building", words, out)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return fmt.Sprintf("no never-words at %s, so none are "+
			"baked in; this game will build, and refuse to "+
			"release", words), nil
	}
	salt, err := saltBeside(words)
	if err != nil {
		return "", err
	}
	body, err := sweep.Bake(salt, list)
	if err != nil {
		return "", err
	}
	info, err := root.Lstat(output)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is a symbolic link", out)
	}
	var token [saltBytes]byte
	_, _ = rand.Read(token[:])
	temp := filepath.Join(inside, ".game-hashes-"+hex.EncodeToString(token[:]))
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		ownerOnly)
	if err != nil {
		return "", err
	}
	defer root.Remove(temp)
	_, writeErr := io.WriteString(file, body)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", err
	}
	if err := root.Rename(temp, output); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d never-words baked in, as hashes", len(list)), nil
}

// saltBeside gives the salt kept beside the list, making it on first use.
// it is sixteen random bytes, readable only by this user.
func saltBeside(list string) (string, error) {
	root, err := os.OpenRoot(filepath.Dir(list))
	if err != nil {
		return "", fmt.Errorf("opening sweep.salt directory: %w", err)
	}
	defer root.Close()
	salt, err := readSalt(root)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return salt, err
	}
	fresh := make([]byte, saltBytes)
	// Since Go 1.24 rand.Read stops the program if randomness is unavailable.
	_, _ = rand.Read(fresh)
	salt = hex.EncodeToString(fresh)
	nameBytes := make([]byte, saltBytes)
	_, _ = rand.Read(nameBytes)
	temp := ".game-salt-" + hex.EncodeToString(nameBytes)
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		ownerOnly)
	if err != nil {
		return "", fmt.Errorf("creating sweep.salt: %w", err)
	}
	defer root.Remove(temp)
	_, writeErr := io.WriteString(file, salt+"\n")
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", fmt.Errorf("writing sweep.salt: %w", err)
	}
	if err := root.Link(temp, "sweep.salt"); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return readSalt(root)
		}
		return "", fmt.Errorf("publishing sweep.salt: %w", err)
	}
	return salt, nil
}

// readSalt never follows a final symlink and preserves the salt's bytes.
func readSalt(root *os.Root) (string, error) {
	file, err := root.OpenFile("sweep.salt", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("sweep.salt is not a regular file")
	}
	kept, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	salt := strings.TrimSpace(string(kept))
	if salt == "" {
		return "", fmt.Errorf("sweep.salt is empty; move it aside and " +
			"build again to make a new salt")
	}
	if info.Mode().Perm() != ownerOnly {
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Nlink > 1 {
			return "", fmt.Errorf("sweep.salt has multiple hard links; " +
				"make a private copy before changing its permissions")
		}
		if err := file.Chmod(ownerOnly); err != nil {
			return "", fmt.Errorf("protecting sweep.salt: %w", err)
		}
	}
	return salt, nil
}
