package main

import (
	"io"
	"strings"
	"testing"
)

func TestSettleReportsInvalidEnvironmentValue(t *testing.T) {
	cfg := configOf(t, []string{"set GAME_BAD_TEST bad\x00value"},
		[]string{"needs GAME_BAD_TEST a setting"})
	err := settle(cfg, "run", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "GAME_BAD_TEST") {
		t.Fatalf("setenv failure not reported: %v", err)
	}
	if strings.Contains(err.Error(), "bad") {
		t.Fatalf("error leaked value: %v", err)
	}
}
