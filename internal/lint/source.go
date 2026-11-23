package lint

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// readSource skips a genuinely absent path, but refuses a dangling link.
func readSource(root *os.Root, rel string) ([]byte, bool, error) {
	body, err := root.ReadFile(rel)
	if err == nil {
		return body, true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	absent, inspectErr := missingSource(root, rel)
	if inspectErr != nil {
		return nil, false, errors.Join(err, inspectErr)
	}
	if absent {
		return nil, false, nil
	}
	return nil, false, err
}

// missingSource checks every component so a dangling parent link cannot
// be mistaken for a deleted tracked file. Root keeps every lookup inside.
func missingSource(root *os.Root, rel string) (bool, error) {
	if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel {
		return false, fmt.Errorf("invalid source path %q", rel)
	}
	var current string
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if _, err := root.Stat(current); err != nil {
				return false, err
			}
		}
	}
	return false, nil
}
