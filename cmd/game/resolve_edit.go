package main

import (
	"fmt"
	"os"
	"os/exec"
)

type editRecoveryError struct{ err error }

// Error says why editing stopped.
func (err editRecoveryError) Error() string { return err.err.Error() }

// Unwrap gives the underlying editing failure.
func (err editRecoveryError) Unwrap() error { return err.err }

type editTerminal interface {
	Stop() error
	Start() error
}

// editCandidate gives the editor a private copy; it never sees the checkout.
func editCandidate(t editTerminal, body []byte) ([]byte, error) {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return nil, fmt.Errorf("set VISUAL or EDITOR to an " +
			"editor executable")
	}
	file, err := os.CreateTemp("", "game-conflict-edit-*")
	if err != nil {
		return nil, err
	}
	remove := true
	defer func() {
		if remove {
			_ = os.Remove(file.Name())
		}
	}()
	if _, err = file.Write(body); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err = file.Close(); err != nil {
		return nil, err
	}
	if err = t.Stop(); err != nil {
		remove = false
		return nil, editRecoveryError{fmt.Errorf(
			"terminal stop: %v; candidate kept at %s",
			err, file.Name())}
	}
	cmd := exec.Command(editor, file.Name())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	editErr := cmd.Run()
	startErr := t.Start()
	if startErr != nil {
		remove = false
		return nil, editRecoveryError{fmt.Errorf(
			"terminal restart: %v; edited copy kept at %s",
			startErr, file.Name())}
	}
	if editErr != nil {
		remove = false
		return nil, editRecoveryError{fmt.Errorf(
			"editor: %v; edited copy kept at %s",
			editErr, file.Name())}
	}
	edited, err := os.ReadFile(file.Name())
	if err != nil {
		remove = false
		return nil, editRecoveryError{fmt.Errorf(
			"reading edited copy: %v; kept at %s",
			err, file.Name())}
	}
	return edited, nil
}
