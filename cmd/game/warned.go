package main

import (
	"fmt"
	"io"

	"github.com/janearc/game/internal/config"
)

// sayWarnings says on errs, once, each thing reading the repository's
// settings read past: one line each, naming the file and the line.
func sayWarnings(cfg config.Config, errs io.Writer) {
	for _, warning := range cfg.Warnings() {
		fmt.Fprintf(errs, "game: warning: %s\n", warning)
	}
}
