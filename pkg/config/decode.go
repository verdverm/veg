package config

import (
	"fmt"

	"cuelang.org/go/cue"
)

// Decode pulls the `tui` and `web` fields off the loaded CUE value and
// overwrites the config they were decoded into. This runs once, after the core
// runtime has loaded the config, so every command gets the same values.
func Decode(value cue.Value) error {
	lookup := func(paths ...string) cue.Value {
		for _, p := range paths {
			v := value.LookupPath(cue.ParsePath(p))
			if v.Exists() {
				return v
			}
		}
		return cue.Value{}
	}

	tui := lookup("tui", "veg.tui")
	if tui.Exists() {
		if err := tui.Decode(&Veg.Tui); err != nil {
			return fmt.Errorf("while decoding tui config: %w", err)
		}
	}

	web := lookup("web", "veg.web")
	if web.Exists() {
		if err := web.Decode(&Veg.Web); err != nil {
			return fmt.Errorf("while decoding web config: %w", err)
		}
	}

	return nil
}
