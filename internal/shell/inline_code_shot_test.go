package shell

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

// TestInlineCodeShot captures chips beside a fenced block in both
// appearances, so the two grounds can be compared in one image.
func TestInlineCodeShot(t *testing.T) {
	if os.Getenv("PEEKDOWN_SHOT") == "" {
		t.Skip("set PEEKDOWN_SHOT=1 to write the inline code screenshots")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "inline.md")
	src := "# Inline code\n\n" +
		"`doc.Code` spans become `tk.inlineCode` chips, drawn in a `monospace` font.\n\n" +
		"Several chips in one paragraph (`spans()`, `walk()`, `tk.panel`) share the fenced block's ground.\n\n" +
		"```go\nfunc main() {\n\tfmt.Println(`code block`)\n}\n```\n\n" +
		"Pass `PEEKDOWN_SHOT=1` to write `C:/tmp/inline-code-light.png` and `C:/tmp/inline-code-dark.png`.\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	light, _ := newShell(t)
	light.Saved.AccentTheme = "paper"
	if err := light.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	tl := light.renderSize(t, 1100, 720)
	tl.Frame()
	writePng(t, tl.Image(), "C:/tmp/inline-code-light.png")

	dark, _ := newShell(t)
	dark.Saved.AccentTheme = "paper"
	if err := dark.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	td := dark.renderSize(t, 1100, 720)
	dark.SetTheme = func(src mygo.ThemeSource) { td.SetDark(src == mygo.ThemeDark) }
	td.SetDark(true)
	td.Frame()
	writePng(t, td.Image(), "C:/tmp/inline-code-dark.png")
}
