package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestResolveChoicesKeepOtherHunks(t *testing.T) {
	input := []byte("before\n<<<<<<< HEAD\nours one\n=======\n" +
		"theirs one\n>>>>>>> topic\nmiddle\n<<<<<<< HEAD\n" +
		"ours two\n=======\ntheirs two\n>>>>>>> topic\nafter\n")
	hunks, err := conflicts(input)
	if err != nil || len(hunks) != 2 {
		t.Fatalf("got %d, %v", len(hunks), err)
	}
	actual := takeConflict(input, hunks[0], false)
	if !bytes.HasPrefix(actual,
		[]byte("before\nours one\nmiddle\n<<<<<<< HEAD\n")) {
		t.Fatalf("lost context or the other hunk: %q", actual)
	}
	hunks, err = conflicts(actual)
	if err != nil || len(hunks) != 1 {
		t.Fatalf("got %d, %v", len(hunks), err)
	}
	actual = takeConflict(actual, hunks[0], true)
	if string(actual) != "before\nours one\nmiddle\ntheirs two\nafter\n" {
		t.Fatalf("got %q", actual)
	}
}

func TestResolveDiff3AndCRLF(t *testing.T) {
	input := []byte("pre\r\n<<<<<<< HEAD\r\na\r\n||||||| base\r\n" +
		"b\r\n=======\r\nc\r\n>>>>>>> topic\r\npost")
	hunks, err := conflicts(input)
	if err != nil || len(hunks) != 1 {
		t.Fatalf("%v, %v", hunks, err)
	}
	got := string(takeConflict(input, hunks[0], true))
	if got != "pre\r\nc\r\npost" {
		t.Fatalf("got %q", got)
	}
}

func TestResolveRefusesAmbiguousMarkers(t *testing.T) {
	for _, input := range []string{
		"<<<<<<< HEAD\na\n=======\nb\n", "=======\n",
		"<<<<<<< HEAD\n<<<<<<< nested\n=======\n>>>>>>> x\n",
		"abc\x00def",
	} {
		if _, err := conflicts([]byte(input)); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestResolveSafeLine(t *testing.T) {
	got := safeLine("x\x1b[31m\tfoo\r")
	if strings.ContainsAny(got, "\x1b\t\r") {
		t.Fatalf("control bytes remain: %q", got)
	}
}

func TestResolveRefusesEveryShortMarkerSize(t *testing.T) {
	for _, width := range []int{1, 2, 3, 4, 5, 6, 8, 9} {
		size := strings.Repeat("<", width)
		input := "<<<<<<< HEAD\nours\n=======\n" +
			"theirs\n>>>>>>> topic\n" + size +
			" HEAD\nshort ours\n" + strings.Repeat("=", width) +
			"\nshort theirs\n" + strings.Repeat(">", width) +
			" topic\n"
		if _, err := conflicts([]byte(input)); err == nil {
			t.Errorf("accepted marker width %d", width)
		}
	}
}

func TestResolveRecognizesBase(t *testing.T) {
	input := []byte("<<<<<<< HEAD\nours\n||||||| base\nold\n" +
		"=======\ntheirs\n>>>>>>> topic\n")
	hunks, err := conflicts(input)
	if err != nil || len(hunks) != 1 || string(hunks[0].base) != "old\n" {
		t.Fatalf("hunks %#v, %v", hunks, err)
	}
}

func TestResolveSafeLineUnicodeControls(t *testing.T) {
	got := safeLine("normal\x1b[31m\u202e\u009btext")
	if strings.ContainsAny(got, "\x1b\u202e\u009b") {
		t.Fatalf("control or bidi remains: %q", got)
	}
}

func TestResolveAllowsOrdinaryShortLines(t *testing.T) {
	input := []byte("> a Markdown blockquote\n< input.txt\n> output.txt\n" +
		"<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> topic\n")
	hunks, err := conflicts(input)
	if err != nil || len(hunks) != 1 {
		t.Fatalf("hunks %#v, %v", hunks, err)
	}
}
