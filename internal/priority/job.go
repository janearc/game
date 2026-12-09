package priority

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Job is a command request as the operator sees it. Its digest identifies the
// requested directory and exact argument boundaries. It does not attest to
// executable bytes, inherited environment, mutable files or later behavior.
type Job struct {
	Directory string   `json:"directory"`
	Arguments []string `json:"arguments"`
}

// Describe prepares the exact readable summary to show before asking a person
// to sign, and the corresponding digest to bind into their approval.
func Describe(lane, dir string, args []string) (string, string, error) {
	if !validLane(lane) || dir == "" || len(args) == 0 || args[0] == "" {
		return "", "", errors.New("priority needs a lane, directory and command")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", err
	}
	job := Job{Directory: abs, Arguments: append([]string(nil), args...)}
	body, err := json.Marshal(job)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(body)
	words := make([]string, len(args))
	for i, word := range args {
		words[i] = strconv.Quote(word)
	}
	summary := fmt.Sprintf(
		"priority request for %s lane\n  directory: %s\n  command: %s",
		lane, strconv.Quote(abs), strings.Join(words, " "))
	return hex.EncodeToString(sum[:]), summary, nil
}
