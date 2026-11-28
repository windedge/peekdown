package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TestAccentCodeThemeCachedByThemeAndAppearance checks that repeated frames
// reuse one palette while a theme or appearance change gets its own.
func TestAccentCodeThemeCachedByThemeAndAppearance(t *testing.T) {
	s := New()
	var light, same, meadow, dark *editor.Theme
	step := 0
	tt := ui.NewTester(func(c *ui.Context) {
		switch step {
		case 0:
			light = s.accentCodeTheme(c)
			same = s.accentCodeTheme(c)
		case 1:
			meadow = s.accentCodeTheme(c)
		case 2:
			dark = s.accentCodeTheme(c)
		}
	}, 400, 300)
	tt.Frame()
	if light != same || len(s.codeThemes) != 1 {
		t.Fatalf("same frame: themes %p/%p, cache %d entries, want one shared", light, same, len(s.codeThemes))
	}
	s.Saved.AccentTheme = "meadow"
	step = 1
	tt.Frame()
	if meadow == light || len(s.codeThemes) != 2 {
		t.Fatalf("theme change: theme %p, cache %d entries, want a new second", meadow, len(s.codeThemes))
	}
	step = 2
	tt.SetDark(true)
	tt.Frame()
	if dark == meadow || len(s.codeThemes) != 3 {
		t.Fatalf("dark change: theme %p, cache %d entries, want a new third", dark, len(s.codeThemes))
	}
}
