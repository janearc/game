package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/leftover"
	"github.com/janearc/game/internal/repo"
	"golang.org/x/crypto/ssh"
)

// isGameModule prevents another project named game from unexpectedly
// invoking the operator's signing agent. It identifies the module, not
// the repository's remote or the trustworthiness of its sources.
func isGameModule(here repo.Repo) bool {
	body, err := os.ReadFile(here.Path("go.mod"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "module" {
			continue
		}
		name := fields[1]
		if strings.HasPrefix(name, "\"") || strings.HasPrefix(name, "`") {
			name, err = strconv.Unquote(name)
			if err != nil {
				return false
			}
		}
		return name == "github.com/janearc/game"
	}
	return false
}

// gitSetting reads the effective Git configuration without treating an
// absent setting as an error. Other failures must not silently disable signing.
func gitSetting(dir, name string) (string, error) {
	cmd := exec.Command("git", "config", "--get", name)
	cmd.Dir = dir
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && errs.Len() == 0 {
			return "", nil
		}
		return "", fmt.Errorf("git config %s: %s: %w", name,
			strings.TrimSpace(errs.String()), err)
	}
	return strings.TrimSpace(out.String()), nil
}

// buildSigner is the SSH identity Git uses, if it has one.
type buildSigner struct {
	key string
}

// signerForBuild returns the SSH signing key Git is set to use in dir. It
// returns an empty signer, with no error, when Git does not sign with SSH or
// names no key.
func signerForBuild(dir string) (buildSigner, error) {
	format, err := gitSetting(dir, "gpg.format")
	if err != nil {
		return buildSigner{}, err
	}
	if format != "ssh" {
		return buildSigner{}, nil
	}
	key, err := gitSetting(dir, "user.signingkey")
	if err != nil || key == "" {
		return buildSigner{}, err
	}
	return buildSigner{key: key}, nil
}

// signingKey gives a signer a pathname. An inline public key is copied to a
// private temporary file; a configured pathname stays relative to the tree.
func signingKey(dir, key string) (string, func(), error) {
	key = strings.TrimPrefix(key, "key::")
	if !strings.HasPrefix(key, "ssh-") && !strings.HasPrefix(key, "sk-ssh-") {
		return key, func() {}, nil
	}
	file, err := os.CreateTemp("", "game-signing-public-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() {
		// a public key left in the temporary folder gives nothing away
		_ = os.Remove(file.Name())
	}
	_, err = io.WriteString(file, key+"\n")
	err = errors.Join(err, file.Close())
	if err != nil {
		return "", nil, errors.Join(err, leftover.Remove(file.Name()))
	}
	return file.Name(), cleanup, nil
}

// maxKeyFile is the most of a key file game reads: a public key is short.
const maxKeyFile = 16 * 1024

// readKeyFile is at most the first maxKeyFile bytes of the file at path.
func readKeyFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxKeyFile))
}

// signingPublic reads the configured public key without asking an agent to
// use the private one. A private-key path needs its usual .pub companion.
func signingPublic(dir, key string) (string, error) {
	key = strings.TrimPrefix(key, "key::")
	if strings.HasPrefix(key, "ssh-ed25519 ") {
		return canonicalPublic(key)
	}
	if strings.HasPrefix(key, "ssh-") || strings.HasPrefix(key, "sk-ssh-") {
		return "", errors.New("build signing requires an Ed25519 public key")
	}
	if !filepath.IsAbs(key) {
		key = filepath.Join(dir, key)
	}
	for _, path := range []string{key + ".pub", key} {
		body, err := readKeyFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(string(body), "ssh-ed25519 ") {
			return canonicalPublic(strings.TrimSpace(string(body)))
		}
	}
	return "", errors.New("build signing needs an Ed25519 public key " +
		"or a .pub beside the private key")
}

// canonicalPublic accepts exactly one plain Ed25519 public key. Comments
// are discarded before the key is put into an allowed-signers file.
func canonicalPublic(text string) (string, error) {
	if strings.ContainsAny(text, "\r\n") {
		return "", errors.New("build signing key contains multiple lines")
	}
	key, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(text))
	if err != nil || len(opts) != 0 || len(bytes.TrimSpace(rest)) != 0 ||
		key.Type() != ssh.KeyAlgoED25519 {
		return "", errors.New("build signing needs one plain Ed25519 public key")
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

// signatureForBuild asks ssh-keygen for a detached build signature.
// Its stdin is the binary, as for Git's signing protocol, and its stdout
// is the signature. A signer may ask the operator to approve the operation.
func signatureForBuild(dir, binary string, who buildSigner) (string, error) {
	public, err := signingPublic(dir, who.key)
	if err != nil {
		return "", err
	}
	key, clean, err := signingKey(dir, who.key)
	if err != nil {
		return "", err
	}
	defer clean()
	in, err := os.Open(binary)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(binary), ".game-build-signature-*")
	if err != nil {
		return "", err
	}
	path := out.Name()
	cmd := exec.Command("ssh-keygen", "-Y", "sign", "-n", "build", "-f", key)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, in, out, os.Stderr
	err = cmd.Run()
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", errors.Join(fmt.Errorf("build signer: %w", err),
			leftover.Remove(path))
	}
	if err := checkBuildSignature(dir, binary, path, public); err != nil {
		return "", errors.Join(err, leftover.Remove(path))
	}
	if err := os.Chmod(path, 0o644); err != nil {
		return "", errors.Join(err, leftover.Remove(path))
	}
	return path, nil
}

// checkBuildSignature rejects an empty, malformed or mismatched response
// before it can replace the signature of an installed build.
func checkBuildSignature(dir, binary, signature, public string) error {
	allowed, err := os.CreateTemp("", "game-build-allowed-*")
	if err != nil {
		return err
	}
	defer os.Remove(allowed.Name())
	_, err = io.WriteString(allowed, "game-build "+public+"\n")
	err = errors.Join(err, allowed.Close())
	if err != nil {
		return err
	}
	in, err := os.Open(binary)
	if err != nil {
		return err
	}
	defer in.Close()
	cmd := exec.Command("ssh-keygen", "-Y", "verify", "-n", "build",
		"-f", allowed.Name(), "-I", "game-build", "-s", signature)
	cmd.Dir, cmd.Stdin = dir, in
	var errs bytes.Buffer
	cmd.Stderr = &errs
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build signature did not verify: %s: %w",
			strings.TrimSpace(errs.String()), err)
	}
	return nil
}

// buildSelf stages Game and its signature before replacing either output.
// Without an SSH signing identity a blind build remains possible and is
// explicitly reported as unsigned.
func buildSelf(here repo.Repo, stamp string, by runner, out io.Writer) error {
	dir := here.Path("bin")
	file, err := os.CreateTemp(dir, ".game-build-*")
	if err != nil {
		return err
	}
	binary := file.Name()
	if err := file.Close(); err != nil {
		return errors.Join(err, leftover.Remove(binary))
	}
	defer os.Remove(binary)
	_, err = by(here.Dir(), "go", "build", "-trimpath", "-ldflags",
		stamp, "-o", binary, "./cmd/game")
	if err != nil {
		return err
	}
	if err := os.Chmod(binary, 0o755); err != nil {
		return fmt.Errorf("make staged game executable: %w", err)
	}
	if err := signGo(here.Dir(), binary, by, runtime.GOOS); err != nil {
		return err
	}
	who, err := signerForBuild(here.Dir())
	if err != nil {
		return err
	}
	destination := here.Path("bin", "game")
	signature := ""
	reused := false
	if who.key != "" {
		public, err := signingPublic(here.Dir(), who.key)
		if err != nil {
			return err
		}
		before, err := stagedBuildDigest(binary)
		if err != nil {
			return fmt.Errorf("build: read staged game: %w", err)
		}
		signature, err = reuseBuildSignature(here.Dir(), binary,
			destination+".sig", public, consoleOf(out).errs)
		if err != nil {
			return err
		}
		reused = signature != ""
		if !reused {
			signature, err = signatureForBuild(here.Dir(), binary, who)
			if err != nil {
				return err
			}
		}
		defer os.Remove(signature)
		err = checkBuildSignature(here.Dir(), binary, signature, public)
		if err != nil {
			return fmt.Errorf("build: final signature check: %w", err)
		}
		after, err := stagedBuildDigest(binary)
		if err != nil {
			return fmt.Errorf("build: read staged game: %w", err)
		}
		if before != after {
			return errors.New("build: staged game changed while " +
				"its signature was checked")
		}
	}
	if err := installPair(binary, signature, destination); err != nil {
		return fmt.Errorf("build game: %w", err)
	}
	if signature == "" {
		fmt.Fprintln(out, "build: no SSH signing key configured; game is unsigned")
	} else if reused {
		fmt.Fprintln(out, "build: signed bin/game (existing signature)")
	} else {
		fmt.Fprintln(out, "build: signed bin/game")
	}
	return nil
}
