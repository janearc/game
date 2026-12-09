package release

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/janearc/game/internal/repo"
)

// privateTag creates a real annotated or signed tag in an isolated Git
// repository. Its object is copied back; no shared tag ref is made.
func privateTag(here repo.Repo, asked Options, commit string) (
	object string, failure error,
) {
	format, err := here.Git("rev-parse", "--show-object-format")
	if err != nil {
		return "", err
	}
	objects, err := here.Git("rev-parse", "--path-format=absolute",
		"--git-path", "objects")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(objects, "\r\n") {
		return "", fmt.Errorf("object directory has a line break")
	}
	settings, err := here.Raw("config", "--includes", "--null", "--list")
	if err != nil {
		return "", err
	}
	configArgs, values, err := tagConfigArgs(settings)
	if err != nil {
		return "", err
	}
	ident, err := here.Git("var", "GIT_COMMITTER_IDENT")
	if err != nil {
		return "", fmt.Errorf("read tagger identity: %w", err)
	}

	dir, err := os.MkdirTemp("", "game-release-tag-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			failure = errors.Join(failure,
				fmt.Errorf("remove private tag repository: %w", err))
		}
	}()
	empty := filepath.Join(dir, "empty-template")
	if err := os.Mkdir(empty, 0o700); err != nil {
		return "", err
	}
	scratch := filepath.Join(dir, "repo.git")
	if err := os.Mkdir(scratch, 0o700); err != nil {
		return "", err
	}
	if _, err := privateGit(scratch, "", "init", "-q", "--bare",
		"--object-format="+format, "--template="+empty, "."); err != nil {
		return "", err
	}
	alternate := filepath.Join(scratch, "objects", "info", "alternates")
	if err := os.WriteFile(alternate, []byte(objects+"\n"), 0o600); err != nil {
		return "", err
	}
	identityArgs := append(append([]string{}, configArgs...),
		"var", "GIT_COMMITTER_IDENT")
	privateIdent, err := privateGit(scratch, "", identityArgs...)
	if err != nil {
		return "", fmt.Errorf("private tagger identity: %w", err)
	}
	if same, err := sameIdentity(ident, privateIdent); err != nil || !same {
		return "", fmt.Errorf("private tagger identity differs from the checkout")
	}
	err = validateTagSettings(scratch, configArgs, values, asked)
	if err != nil {
		return "", err
	}
	args := append(append([]string{}, configArgs...),
		"-c", "core.hooksPath="+os.DevNull,
		"tag", tagKind(asked), "-F", "-", "--", asked.tag, commit)
	signerDir, err := tagSignerDirectory(here)
	if err != nil {
		return "", err
	}
	signerPath, setPath, err := tagSignerPath(signerDir)
	if err != nil {
		return "", err
	}
	if _, err := privateGitPath(scratch, message(asked.name, asked.tag)+"\n",
		signerPath, setPath, args...); err != nil {
		return "", err
	}
	object, err = privateGit(scratch, "", "rev-parse", "--verify",
		"refs/tags/"+asked.tag+"^{tag}")
	if err != nil {
		return "", err
	}
	object = strings.TrimSpace(object)
	payload, err := privateGit(scratch, "", "cat-file", "tag", object)
	if err != nil {
		return "", err
	}
	imported, err := here.GitIn(payload, "hash-object", "-w", "-t", "tag",
		"--stdin")
	if err != nil {
		return "", err
	}
	if imported != object {
		return "", fmt.Errorf("private tag object changed during import")
	}
	return object, nil
}

// tagConfigArgs freezes the source repository's effective tagger and signing
// configuration. Relative commands and key paths could mean something else in
// the private repository, so they are refused.
func tagConfigArgs(list string) ([]string, map[string]string, error) {
	var args []string
	values := map[string]string{}
	for _, entry := range strings.Split(list, "\x00") {
		key, value, hasValue := strings.Cut(entry, "\n")
		if key == "" {
			continue
		}
		lower := strings.ToLower(key)
		values[lower] = value
		if !tagConfigKey(lower) || lower == "gpg.ssh.defaultkeycommand" {
			continue
		}
		argument := key
		if hasValue {
			argument += "=" + value
		}
		args = append(args, "-c", argument)
	}
	return args, values, nil
}

// validateTagSettings uses Git's own boolean parser on the frozen config.
// It refuses only relative paths used by the active signing format.
func validateTagSettings(dir string, args []string, values map[string]string,
	asked Options) error {
	signing := asked.signed
	if !signing {
		for _, key := range []string{"tag.gpgSign", "tag.forceSignAnnotated"} {
			query := append(append([]string{}, args...), "config", "--bool",
				"--default=false", "--get", key)
			value, err := privateGit(dir, "", query...)
			if err != nil {
				return fmt.Errorf("read frozen %s: %w", key, err)
			}
			if strings.TrimSpace(value) == "true" {
				signing = true
			}
		}
	}
	if !signing {
		return nil
	}
	format := strings.ToLower(values["gpg.format"])
	if format == "" {
		format = "openpgp"
	}
	program := ""
	switch format {
	case "openpgp":
		// gpg.program aliases gpg.openpgp.program; respect their config order.
		for i := 0; i+1 < len(args); i += 2 {
			key, value, _ := strings.Cut(args[i+1], "=")
			if strings.EqualFold(key, "gpg.program") ||
				strings.EqualFold(key, "gpg.openpgp.program") {
				program = value
			}
		}
	case "x509":
		program = values["gpg.x509.program"]
	case "ssh":
		program = values["gpg.ssh.program"]
		key := values["user.signingkey"]
		if key == "" && values["gpg.ssh.defaultkeycommand"] != "" {
			return fmt.Errorf("gpg.ssh.defaultKeyCommand needs an explicit " +
				"signing key for a private tag")
		}
		if key != "" && !publicSSHKey(key) && !filepath.IsAbs(key) &&
			!strings.HasPrefix(key, "~") {
			return fmt.Errorf("relative user.signingkey cannot be used " +
				"safely for a private tag")
		}
	default:
		return fmt.Errorf("unsupported private tag signing format %q", format)
	}
	if unsafeRelativePath(program) {
		return fmt.Errorf("relative signer program cannot be used safely " +
			"for a private tag")
	}
	return nil
}

// publicSSHKey recognizes literal SSH public keys accepted by Git.
func publicSSHKey(value string) bool {
	return strings.HasPrefix(value, "key::") ||
		strings.HasPrefix(value, "ssh-") ||
		strings.HasPrefix(value, "ecdsa-") || strings.HasPrefix(value, "sk-")
}

// unsafeRelativePath identifies paths that could change under the private repo.
func unsafeRelativePath(value string) bool {
	return value != "" && strings.ContainsAny(value, `/\`) &&
		!filepath.IsAbs(value) && !strings.HasPrefix(value, "~")
}

// tagConfigKey reports settings needed to create the private tag.
func tagConfigKey(key string) bool {
	switch key {
	case "committer.name", "committer.email", "user.name", "user.email",
		"user.signingkey", "user.useconfigonly",
		"gpg.format", "gpg.program", "gpg.openpgp.program", "gpg.x509.program",
		"gpg.ssh.program", "gpg.ssh.defaultkeycommand", "tag.gpgsign",
		"tag.forcesignannotated", "tag.sort", "tag.cleanup", "core.commentchar",
		"core.commentstring", "i18n.commitencoding", "i18n.logoutputencoding":
		return true
	}
	return false
}

// sameIdentity compares names and emails, not the time of the two reads.
func sameIdentity(a, b string) (bool, error) {
	trim := func(ident string) (string, error) {
		ident = strings.TrimSpace(ident)
		zone := strings.LastIndexByte(ident, ' ')
		if zone < 0 {
			return "", fmt.Errorf("invalid tagger identity")
		}
		stamp := strings.LastIndexByte(ident[:zone], ' ')
		if stamp < 0 {
			return "", fmt.Errorf("invalid tagger identity")
		}
		return ident[:stamp], nil
	}
	left, err := trim(a)
	if err != nil {
		return false, err
	}
	right, err := trim(b)
	if err != nil {
		return false, err
	}
	return left == right, nil
}

// tagSignerDirectory is where Git runs a signer: the worktree root for a
// checkout, or the invoking directory for a bare repository.
func tagSignerDirectory(here repo.Repo) (string, error) {
	bare, err := here.Git("rev-parse", "--is-bare-repository")
	if err != nil {
		return "", err
	}
	if bare == "true" {
		return here.Dir(), nil
	}
	if bare != "false" {
		return "", fmt.Errorf("invalid bare repository status %q", bare)
	}
	root, err := here.Raw("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	root = strings.TrimSuffix(root, "\n")
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("invalid worktree root %q", root)
	}
	return root, nil
}

// tagSignerPath anchors relative PATH entries where source Git signs, so the
// private tagger and commands it starts find the same programs as source Git.
func tagSignerPath(source string) (string, bool, error) {
	path, set := os.LookupEnv("PATH")
	if !set {
		return "", false, nil
	}
	if err := validateWindowsSignerPath(source, path, filepath.IsAbs(source),
		runtime.GOOS == "windows"); err != nil {
		return "", false, err
	}
	base := source
	if !filepath.IsAbs(base) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", false, err
		}
		if base == "" {
			base = cwd
		} else {
			base = cwd + string(os.PathSeparator) + base
		}
	}
	entries := strings.Split(path, string(os.PathListSeparator))
	for i, entry := range entries {
		if entry == "" {
			entries[i] = base
		} else if !filepath.IsAbs(entry) {
			if ambiguousWindowsPath(entry, runtime.GOOS == "windows") {
				return "", false, fmt.Errorf("cannot resolve "+
					"drive-relative or root-relative PATH entry %q", entry)
			}
			entries[i] = base + string(os.PathSeparator) + entry
		}
	}
	return strings.Join(entries, string(os.PathListSeparator)), true, nil
}

// validateWindowsSignerPath refuses source and PATH forms whose Windows
// resolution cannot be reproduced by anchoring entries to a directory.
func validateWindowsSignerPath(source, path string, absolute, windows bool,
) error {
	if windows && strings.Contains(path, `"`) {
		return fmt.Errorf("cannot resolve quoted Windows PATH entries")
	}
	if !absolute && ambiguousWindowsPath(source, windows) {
		return fmt.Errorf("cannot resolve drive-relative or root-relative "+
			"source directory %q", source)
	}
	return nil
}

// ambiguousWindowsPath recognizes relative forms based on a drive's cwd or
// root, which cannot be safely anchored by prefixing the worktree directory.
func ambiguousWindowsPath(entry string, windows bool) bool {
	if !windows || entry == "" {
		return false
	}
	if entry[0] == '\\' || entry[0] == '/' {
		return true
	}
	return len(entry) > 1 && entry[1] == ':' &&
		(entry[0] >= 'a' && entry[0] <= 'z' ||
			entry[0] >= 'A' && entry[0] <= 'Z')
}

// privateGit never inherits variables that redirect repository state. It also
// disables external config: tagConfigArgs supplies the captured settings.
func privateGit(dir, input string, args ...string) (string, error) {
	return privateGitPath(dir, input, "", false, args...)
}

// privateGitPath gives a signer the source repository's search path.
func privateGitPath(dir, input, path string, setPath bool,
	args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	for _, pair := range os.Environ() {
		name, _, _ := strings.Cut(pair, "=")
		if unsafeGitEnv(name) || strings.HasPrefix(name, "GIT_TRACE") ||
			name == "GIT_CONFIG_GLOBAL" || name == "GIT_CONFIG_SYSTEM" ||
			name == "GIT_CONFIG_NOSYSTEM" {
			continue
		}
		cmd.Env = append(cmd.Env, pair)
	}
	if setPath {
		cmd.Env = append(cmd.Env, "PATH="+path)
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
	cmd.Stdin = strings.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	// Signers sometimes print key material on failure. Do not copy their
	// diagnostic text into Game's output.
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("private git failed: %w", err)
	}
	return out.String(), nil
}

// unsafeGitEnv identifies variables that could redirect private Git state.
func unsafeGitEnv(name string) bool {
	name = strings.ToUpper(name)
	if strings.HasPrefix(name, "GIT_CONFIG_KEY_") ||
		strings.HasPrefix(name, "GIT_CONFIG_VALUE_") {
		return true
	}
	switch name {
	case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_NAMESPACE",
		"GIT_CONFIG", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS",
		"GIT_SHALLOW_FILE", "GIT_REPLACE_REF_BASE", "GIT_GRAFT_FILE",
		"GIT_CEILING_DIRECTORIES":
		return true
	}
	return false
}

// CheckGitEnvironment refuses inherited variables that redirect Git away from
// the repository Game was asked to release. Call it before any Git operation.
func CheckGitEnvironment() error {
	for _, pair := range os.Environ() {
		name, value, _ := strings.Cut(pair, "=")
		if value != "" && redirectsSourceGit(name) {
			return fmt.Errorf("release cannot run with %s set", name)
		}
	}
	return checkConfigEnvironment()
}

// checkConfigEnvironment accepts only the injected setting that disables
// automatic background maintenance. Git ignores keys without a count.
func checkConfigEnvironment() error {
	text := os.Getenv("GIT_CONFIG_COUNT")
	if text == "" {
		return nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 || n > 1000 {
		return fmt.Errorf("release cannot run with invalid GIT_CONFIG_COUNT")
	}
	for i := 0; i < n; i++ {
		key := os.Getenv(fmt.Sprintf("GIT_CONFIG_KEY_%d", i))
		value := os.Getenv(fmt.Sprintf("GIT_CONFIG_VALUE_%d", i))
		if !strings.EqualFold(key, "maintenance.auto") || value != "false" {
			return fmt.Errorf("release cannot run with injected Git config %q", key)
		}
	}
	return nil
}

// redirectsSourceGit identifies variables that could redirect release Git.
func redirectsSourceGit(name string) bool {
	name = strings.ToUpper(name)
	switch name {
	case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_NAMESPACE",
		"GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
		"GIT_SHALLOW_FILE", "GIT_REPLACE_REF_BASE", "GIT_GRAFT_FILE":
		return true
	}
	return false
}

// rejectGitRedirects applies the environment check inside release operations.
func rejectGitRedirects() error { return CheckGitEnvironment() }
