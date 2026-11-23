package main

import (
	"fmt"
	"io"

	"github.com/janearc/game/internal/config"
	"github.com/janearc/game/internal/count"
	"github.com/janearc/game/internal/repo"
	"github.com/janearc/game/internal/signature"
	"github.com/janearc/puzzlemouth/pzm"
)

// aboutSignature is what signature does, for the refusal of a word it
// does not take.
const aboutSignature = "counts the lines of the files git tracks; " +
	"--write also writes " + signature.Analysis

// signatureVerb is game signature: the lines of the repository by
// directory and language, printed, and with --write filed too.
func signatureVerb(here repo.Repo, _ config.Config, call pzm.Call) error {
	if count.Positive(len(call.Args())) {
		return fmt.Errorf("signature takes no words: it %s",
			aboutSignature)
	}
	return sign(here, call.On("write"), call.Out())
}

// sign prints the signature of the repository, and files it when asked.
// a signature that cannot be taken is an error and nothing is written.
func sign(here repo.Repo, write bool, out io.Writer) error {
	sig, err := signature.Measure(here)
	if err != nil {
		return fmt.Errorf("signature: %w", err)
	}
	_, err = io.WriteString(out, sig.Text())
	if err != nil || !write {
		return err
	}
	err = signature.Write(here, sig)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "wrote %s\n", signature.Analysis)
	return err
}
