package cmd

import (
	"testing"

	"github.com/verdverm/veg/pkg/config"
)

func TestImageRef(t *testing.T) {
	original := *config.Veg
	t.Cleanup(func() { *config.Veg = original })
	config.Veg.RegistryHost = "localhost:5000"
	config.Veg.RegistryDaggerHost = "host.docker.internal:5000"

	tests := map[string]string{
		"abc:2":                                 "host.docker.internal:5000/abc:2",
		"veg://abc:2":                           "host.docker.internal:5000/abc:2",
		"veg://localhost:5000/abc:2":            "host.docker.internal:5000/abc:2",
		"alpine:3.22":                           "host.docker.internal:5000/alpine:3.22",
		"docker.io/library/alpine:3.22":         "docker.io/library/alpine:3.22",
		"ghcr.io/owner/image:latest":            "ghcr.io/owner/image:latest",
		"registry.example.com/image@sha256:abc": "registry.example.com/image@sha256:abc",
	}
	for input, want := range tests {
		if got := imageRef(input); got != want {
			t.Errorf("imageRef(%q) = %q, want %q", input, got, want)
		}
	}
}
