package config

import (
	"fmt"

	"cuelang.org/go/cue"
)

// Decode pulls the `tui` field off the loaded CUE value and overwrites the
// config it was decoded into. This runs once, after the core runtime has
// loaded the config, so every command gets the same values.
func Decode(value cue.Value) error {
	tui := value.LookupPath(cue.ParsePath("tui"))
	if !tui.Exists() {
		tui = value.LookupPath(cue.ParsePath("veg.tui"))
	}
	if !tui.Exists() {
		return nil
	}

	if err := tui.Decode(&Veg.Tui); err != nil {
		return fmt.Errorf("while decoding tui config: %w", err)
	}

	return nil
}
