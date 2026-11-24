package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDefault(t *testing.T) {
	s := Default()
	if s.Version != 1 || s.Theme != "Auto" || s.Layout != "centered" {
		t.Fatalf("defaults: %+v", s)
	}
	if s.AccentTheme != "paper" {
		t.Fatalf("default accent theme = %q, want paper", s.AccentTheme)
	}
	if s.FontSize != 16 || s.MonoFontSize != 13 || s.ScrollSpeed != 1 {
		t.Fatalf("default sizes: %+v", s)
	}
	if !s.InertiaScroll || !s.AutoRefresh || s.SidebarWidth != 200 ||
		s.OutlineWidth != 232 || !s.OutlineVisible {
		t.Fatalf("default behavior: %+v", s)
	}
	// The Rust implementation's default_project_root_markers(); VCS
	// markers stay hardcoded there and out of this list.
	want := []string{
		"Cargo.toml",
		"package.json",
		"pyproject.toml",
		"go.mod",
		"pom.xml",
		"build.gradle",
		"build.gradle.kts",
		"CMakeLists.txt",
	}
	if !reflect.DeepEqual(s.ProjectRootMarkers, want) {
		t.Fatalf("default markers: got %q, want %q", s.ProjectRootMarkers, want)
	}
}

// A file written when petal was the default keeps the user's choice;
// normalization only replaces ids this build does not know.
func TestLoadKeepsSavedPetalAccentTheme(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"version":1,"accent_theme":"petal"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccentTheme != "petal" {
		t.Fatalf("saved petal loaded as %q, want petal", got.AccentTheme)
	}
}

func TestLoadNormalizesUnknownAccentTheme(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"version":1,"accent_theme":"soup"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccentTheme != "paper" {
		t.Fatalf("unknown accent theme loaded as %q, want paper", got.AccentTheme)
	}
}

// The markers field follows serde's default semantics: a file that leaves
// it out gets the defaults, and an old file that pinned the shorter
// historic list keeps exactly what the user saved.
func TestLoadProjectRootMarkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.ProjectRootMarkers, Default().ProjectRootMarkers) {
		t.Fatalf("markers field omitted: got %q, want defaults", got.ProjectRootMarkers)
	}

	kept := []string{"Cargo.toml", "package.json", "pyproject.toml", "go.mod"}
	if err := Save(path, func() Settings {
		s := Default()
		s.ProjectRootMarkers = kept
		return s
	}()); err != nil {
		t.Fatal(err)
	}
	got, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.ProjectRootMarkers, kept) {
		t.Fatalf("markers field saved: got %q, want the user's %q", got.ProjectRootMarkers, kept)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Fatalf("load missing: got %+v, want defaults", got)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	want := Default()
	want.Theme = "Dark"
	want.FontFamily = "Georgia"
	want.FontSize = 18
	want.SidebarVisible = true
	want.SidebarWidth = 321
	want.OutlineVisible = false
	want.OutlineWidth = 287
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: got %+v, want %+v", got, want)
	}
}

func TestLoadIgnoresLegacyExpandedField(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	legacy := `{"version":1,"theme":"Dark","expanded_dirs":["/a","/b"]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("load legacy settings: %v", err)
	}
	want := Default()
	want.Theme = "Dark"
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("legacy load: got %+v, want %+v", got, want)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "expanded_dirs") {
		t.Fatalf("saved settings still carry expanded_dirs: %s", data)
	}
}

func TestUnknownKeysIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"theme":"light","something_new":42,"sidebar_tab":"outline"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "Light" || got.FontSize != 16 || got.Layout != "centered" {
		t.Fatalf("unknown keys: %+v", got)
	}
	if !got.OutlineVisible || got.OutlineWidth != 232 {
		t.Fatalf("the old sidebar_tab key changed the outline defaults: %+v", got)
	}
}

func TestLoadInvalidJSONReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("invalid JSON: want an error")
	}
	if _, err := os.Stat(path + ".bad"); err != nil {
		t.Fatalf("the corrupt file was not kept aside: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Fatalf("second load: got %+v, want defaults", got)
	}
}

func TestLoadEmptyFileReturnsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, Default()) {
		t.Fatalf("empty file: got %+v, want defaults", got)
	}
}

func TestLoadNewerVersionReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"version":99,"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("a newer version: want an error")
	}
}

func TestSaveReplacesTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	if err := Save(path, Default()); err != nil {
		t.Fatal(err)
	}
	second := Default()
	second.Theme = "Dark"
	if err := Save(path, second); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != FileName {
		t.Fatalf("save left %d files: %v", len(entries), entries)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != "Dark" {
		t.Fatalf("theme after the second save: %q", got.Theme)
	}
}

// TestLoadNormalizesLegacyTheme checks a file written before the theme's
// choices were Title Case loads as this build spells them, and that saving
// it writes the new spelling.
func TestLoadNormalizesLegacyTheme(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"theme":"auto"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme != ThemeAuto {
		t.Fatalf("legacy auto loaded as %q, want %q", got.Theme, ThemeAuto)
	}
	if err := Save(path, got); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"theme": "Auto"`) {
		t.Fatalf("saved file keeps the old spelling: %s", data)
	}

	// The other spellings, in either case, map the same way.
	for in, want := range map[string]string{
		"light":  ThemeLight,
		"DARK":   ThemeDark,
		"Auto":   ThemeAuto,
		"Light":  ThemeLight,
		"system": "system", // unknown values stay put
	} {
		if got := normalizeTheme(in); got != want {
			t.Errorf("normalizeTheme(%q) = %q, want %q", in, got, want)
		}
	}
}
