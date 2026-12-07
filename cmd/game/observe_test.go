package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.uber.org/mock/gomock"
)

func TestObservePublishesAValidatedPrivateSample(t *testing.T) {
	out := filepath.Join(t.TempDir(), "sample.txt")
	sampler := NewMockprocessSampler(gomock.NewController(t))
	sampler.EXPECT().Sample(gomock.Any(), 42, 3, gomock.Any()).DoAndReturn(
		func(_ context.Context, _ int, _ int, path string) error {
			return os.WriteFile(path, []byte("sample"), 0600)
		})
	if err := observeTo(context.Background(), sampler, 42, 3, out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || string(data) != "sample" {
		t.Fatalf("%q %v", data, err)
	}
	info, err := os.Stat(out)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("%v %v", info, err)
	}
	if err := observeTo(context.Background(), sampler, 42, 3, out); err == nil {
		t.Fatal("existing report was overwritten")
	}
}
