package environ

import (
	"context"
	"os"
	"testing"

	dagclient "dagger.io/dagger"
	dagger "dagger.io/dagger/core"
	"github.com/verdverm/veg/pkg/config"
)

func TestPublishedImageExec(t *testing.T) {
	if os.Getenv("VEG_TEST_DAGGER") != "1" {
		t.Skip("set VEG_TEST_DAGGER=1 to run the Dagger integration test")
	}

	ctx := context.Background()
	t.Setenv("_EXPERIMENTAL_DAGGER_RUNNER_HOST", DAGGER_HOST)
	conn, err := dagclient.Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	image := os.Getenv("VEG_TEST_IMAGE")
	if image == "" {
		image = daggerRef(config.Veg.RegistryHost + "/veg-dev:latest")
	}
	ctr := dagger.NewQuery(conn).Container().From(image, dagger.ContainerFromOpts{NoLock: true})
	result, err := ctr.WithExec([]string{"sh", "-c", "#!/bin/sh\nset -euo pipefail\n\nprintf exec-ok"}, dagger.ContainerWithExecOpts{
		Expect:         dagger.ReturnTypeAny,
		RedirectStdout: "/stdout.txt",
		RedirectStderr: "/stderr.txt",
		Expand:         true,
	}).Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}

	exitCode, err := result.ExitCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if exitCode != 0 {
		stderr, _ := result.File("/stderr.txt").Contents(ctx)
		t.Fatalf("exit code %d: %s", exitCode, stderr)
	}
	stdout, err := result.File("/stdout.txt").Contents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "exec-ok" {
		t.Fatalf("stdout %q, want exec-ok", stdout)
	}
}
