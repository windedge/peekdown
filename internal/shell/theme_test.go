package shell

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestThemeSource(t *testing.T) {
	cases := map[string]mygo.ThemeSource{
		"":      mygo.ThemeSystem,
		"auto":  mygo.ThemeSystem,
		"light": mygo.ThemeLight,
		"dark":  mygo.ThemeDark,
		"other": mygo.ThemeSystem,
		// The dialog's spellings, and an old file's lowercase ones above:
		// both map to the same appearance.
		"Auto":  mygo.ThemeSystem,
		"Light": mygo.ThemeLight,
		"Dark":  mygo.ThemeDark,
	}
	for in, want := range cases {
		if got := ThemeSource(in); got != want {
			t.Errorf("ThemeSource(%q) = %q, want %q", in, got, want)
		}
	}
}
