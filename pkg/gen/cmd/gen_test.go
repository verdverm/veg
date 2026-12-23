package cmd

import (
	"testing"
	"time"

	"github.com/verdverm/veg/cmd/veg/flags"
	"github.com/verdverm/veg/pkg/runtime"
)

func TestRunGenWatchDisabledRunsOnceAndReturns(t *testing.T) {
	R := NewGenRuntime(&runtime.Runtime{Stats: make(runtime.RuntimeStats)}, flags.GenFlagpole{Watch: true})
	R.Flags.Verbosity = 0

	done := make(chan error, 1)
	go func() { done <- R.runGen() }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runGen returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runGen blocked in watch mode")
	}
}
