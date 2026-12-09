package priority

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/janearc/game/internal/leftover"
	"golang.org/x/crypto/ssh"
)

// Policy is the one machine-trusted identity allowed to request priority.
// Its key is public. The policy is distinct from build signers and Git's
// repository-local signing configuration.
type Policy struct {
	principal string
	key       ssh.PublicKey
}

// PolicyPath is the machine user's priority policy, shared by its queues.
func PolicyPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "game", "priority-signers"), nil
}

// ReadPolicy reads exactly one `principal ssh-ed25519 BASE64` line, with
// optional comments and blank lines. It refuses links and writable-by-others
// files. A same-user process can still edit the file; this is a cooperative
// queue policy, not isolation from other processes sharing the user's UID.
func ReadPolicy(path string) (Policy, error) {
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	file, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return Policy{}, fmt.Errorf("priority policy %s: %w", path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Policy{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 {
		return Policy{}, errors.New(
			"priority policy must be a regular file not writable by others")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return Policy{}, errors.New("priority policy must belong to this user")
	}
	body, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return Policy{}, err
	}
	if len(body) > 4096 {
		return Policy{}, errors.New("priority policy is too large")
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, named) {
		return Policy{}, errors.New("priority policy changed while being read")
	}
	return parsePolicy(string(body))
}

// parsePolicy reads the text of a policy file. Blank lines and lines that
// start with # are skipped, and exactly one line must remain, naming a
// principal and one plain Ed25519 public key with no options.
func parsePolicy(text string) (Policy, error) {
	var line string
	for _, raw := range strings.Split(text, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		if line != "" {
			return Policy{}, errors.New(
				"priority policy must name exactly one signer")
		}
		line = raw
	}
	name, keyText, found := strings.Cut(line, " ")
	if !found || !validPrincipal(name) {
		return Policy{}, errors.New(
			"priority policy needs one plain principal and an Ed25519 key")
	}
	fields := strings.Fields(keyText)
	if len(fields) < 2 || fields[0] != ssh.KeyAlgoED25519 {
		return Policy{}, errors.New(
			"priority policy needs one plain Ed25519 public key")
	}
	key, _, options, rest, err := ssh.ParseAuthorizedKey(
		[]byte(strings.TrimSpace(keyText)))
	if err != nil || len(options) != 0 ||
		len(strings.TrimSpace(string(rest))) != 0 ||
		key.Type() != ssh.KeyAlgoED25519 {
		return Policy{}, errors.New(
			"priority policy needs one plain Ed25519 public key")
	}
	return Policy{principal: name, key: key}, nil
}

// validPrincipal reports whether name is one to 128 letters, digits and the
// characters . _ @ + and hyphen.
func validPrincipal(name string) bool {
	return name != "" && len(name) <= 128 &&
		strings.IndexFunc(name, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
				r >= '0' && r <= '9' || strings.ContainsRune("._@+-", r))
		}) < 0
}

// Principal is the exact identity trusted for priority.
func (policy Policy) Principal() string { return policy.principal }

// Fingerprint identifies the pinned principal and its canonical public key.
// A queue compares it with the live policy before granting priority.
func (policy Policy) Fingerprint() string {
	if policy.key == nil {
		return ""
	}
	body := append([]byte(policy.principal+"\x00"), policy.key.Marshal()...)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Files creates a public-key file for the SSH agent and an allowed-signers
// file for verification. Both must be removed with cleanup after use.
func (policy Policy) Files(dir string) (key, signers string,
	cleanup func(), err error) {
	if policy.key == nil || !validPrincipal(policy.principal) {
		return "", "", nil, errors.New("priority policy is not configured")
	}
	keyBytes := ssh.MarshalAuthorizedKey(policy.key)
	key, err = temporary(dir, "game-priority-key-*", keyBytes)
	if err != nil {
		return "", "", nil, err
	}
	allowed := append([]byte(policy.principal+" "), keyBytes...)
	signers, err = temporary(dir, "game-priority-signers-*", allowed)
	if err != nil {
		return "", "", nil, errors.Join(err, leftover.Remove(key))
	}
	cleanup = func() {
		// both files hold only public keys, so one left behind in the
		// temporary folder gives nothing away
		_ = os.Remove(key)
		_ = os.Remove(signers)
	}
	return key, signers, cleanup, nil
}

// temporary writes body to a new file made from pattern in dir and returns
// its path. An empty dir means the system's temporary folder. A failed write
// removes the file.
func temporary(dir, pattern string, body []byte) (string, error) {
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	_, err = file.Write(body)
	err = errors.Join(err, file.Close())
	if err != nil {
		return "", errors.Join(err, leftover.Remove(file.Name()))
	}
	return file.Name(), nil
}
