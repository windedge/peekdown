package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/windedge/peekdown/internal/settings"
)

// countStats delegates to the real filesystem and records every lookup made
// by sameFile, which the tree calls for its rows on each frame.
func countStats(t *testing.T) *int {
	t.Helper()
	original := statFile
	calls := 0
	statFile = func(path string) (os.FileInfo, error) {
		calls++
		return original(path)
	}
	t.Cleanup(func() { statFile = original })
	return &calls
}

func mixedCase(path string) string {
	if runtime.GOOS != "windows" {
		return path
	}
	return strings.ToUpper(path)
}

// aliasPath spells path differently so identity checks cannot win by
// comparing characters: relative to cwd, or on Windows the verbatim \\?\
// prefix, because the runner's temp drive can differ from the repo drive
// and filepath.Rel refuses to bridge drives.
func aliasPath(t *testing.T, path string) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(cwd, path)
		if err != nil {
			t.Fatal(err)
		}
		return rel
	}
	return `\\?\` + path
}

func TestSameFileFastPathNoStat(t *testing.T) {
	calls := countStats(t)
	if runtime.GOOS == "windows" {
		if !sameFile("C:/A/B.md", "c:/a/b.md") {
			t.Fatal("Windows spelling-only difference must be the same file")
		}
	}
	path := filepath.Join(t.TempDir(), "note.md")
	if !sameFile(path, mixedCase(path)) {
		t.Fatal("same spelling must match without a disk lookup")
	}
	if *calls != 0 {
		t.Fatalf("fast path made %d Stat calls, want 0", *calls)
	}
}

func TestSameFileDifferentSpellingSlowPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	alias := aliasPath(t, path)
	if samePathSpelling(filepath.Clean(path), filepath.Clean(alias)) {
		t.Skipf("alias spelling matches: %q", alias)
	}

	calls := countStats(t)
	if !sameFile(path, alias) {
		t.Fatalf("same file through different spellings must match: %q vs %q", path, alias)
	}
	if *calls < 2 {
		t.Fatalf("slow path made %d Stat calls, want both files checked", *calls)
	}
}

// TestIdentityCacheRemembersMissingFile keeps a negative result so a path
// that vanished does not cost two stats on every frame.
func TestIdentityCacheRemembersMissingFile(t *testing.T) {
	s := &Shell{}
	missing1 := filepath.Join(t.TempDir(), "gone.md")
	missing2 := filepath.Join(t.TempDir(), "gone.md")
	calls := countStats(t)
	if s.cachedSameFile(missing1, missing2) {
		t.Fatal("missing paths must not match")
	}
	if *calls == 0 {
		t.Fatal("first comparison must have asked the disk")
	}
	*calls = 0
	if s.cachedSameFile(missing1, missing2) {
		t.Fatal("cached missing paths must not match")
	}
	if *calls != 0 {
		t.Fatalf("cached missing paths made %d Stat calls, want 0", *calls)
	}
}

func TestExpandedDirFromMemoryNoStat(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notes")
	s := &Shell{}
	s.tree.expanded = map[string]string{identityKey(dir): dir}

	calls := countStats(t)
	for _, p := range []string{dir, mixedCase(dir), filepath.Join(dir, ".", "..", "notes")} {
		if !s.expandedDir(p) {
			t.Fatalf("expandedDir(%q) missed the in-memory entry %q", p, dir)
		}
	}
	if *calls != 0 {
		t.Fatalf("expandedDir made %d Stat calls, want 0", *calls)
	}

	s.toggleDir(treeRow{Path: dir, Dir: true})
	if s.expandedDir(dir) {
		t.Fatal("toggleDir did not close the directory")
	}
	if *calls != 0 {
		t.Fatalf("toggleDir made %d Stat calls, want 0", *calls)
	}
}

// TestExpandedDirClicksTwoLevelsNoStat expands a real tree twice and checks
// that both levels live in memory and cost no disk lookup to query.
func TestExpandedDirClicksTwoLevelsNoStat(t *testing.T) {
	s, dir := newShell(t)
	proj := treeFixture(t, dir)
	tt := openTree(t, s, proj)
	for _, label := range []string{"a", "a/b"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if len(s.tree.expanded) != 2 {
		t.Fatalf("expanded = %v, want two directories", s.tree.expanded)
	}
	calls := countStats(t)
	for _, p := range []string{filepath.Join(proj, "a"), filepath.Join(proj, "a", "b")} {
		if !s.expandedDir(p) || !s.expandedDir(mixedCase(p)) {
			t.Fatalf("expandedDir(%q) missed the in-memory entry", p)
		}
	}
	if *calls != 0 {
		t.Fatalf("two-level tree query made %d Stat calls, want 0", *calls)
	}
}

// TestIdentityCacheClearedOnRootChange switches to another project tree and
// checks that the cached identity results do not follow the old root.
func TestIdentityCacheClearedOnRootChange(t *testing.T) {
	s, dir := newShell(t)
	proj1 := treeFixture(t, dir)
	proj2 := treeFixture(t, t.TempDir())
	tt := openTree(t, s, proj1)
	root1 := s.tree.root

	first := filepath.Join(proj1, "a", "b", "x.md")
	oldKey := [2]string{filepath.Clean(filepath.Join(proj1, "root.md")), filepath.Clean(first)}
	s.cachedSameFile(oldKey[0], oldKey[1])
	if _, ok := s.tree.sameFileCache[oldKey]; !ok {
		t.Fatalf("cache = %v, want the old root's result", s.tree.sameFileCache)
	}

	second := filepath.Join(proj2, "root.md")
	if err := s.OpenFile(second); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.tree.root == root1 {
		t.Fatalf("root stayed %q after switching tabs", root1)
	}
	if _, ok := s.tree.sameFileCache[oldKey]; ok {
		t.Fatalf("old root's result survived the switch: %v", s.tree.sameFileCache)
	}

	alias := aliasPath(t, second)
	calls := countStats(t)
	if !s.cachedSameFile(second, alias) {
		t.Fatalf("identity lookup after the switch failed: %q vs %q", second, alias)
	}
	if *calls < 2 {
		t.Fatalf("lookup after the switch made %d Stat calls, want a fresh stat", *calls)
	}
	newKey := [2]string{filepath.Clean(second), filepath.Clean(alias)}
	if _, ok := s.tree.sameFileCache[newKey]; !ok {
		t.Fatalf("cache = %v, want the new root's result", s.tree.sameFileCache)
	}
}

// TestToggleDirDoesNotSave checks that opening and closing a directory never
// writes settings: expansion is session state only.
func TestToggleDirDoesNotSave(t *testing.T) {
	s, dir := newShell(t)
	proj := treeFixture(t, dir)
	openTree(t, s, proj)
	saves := 0
	s.Save = func(settings.Settings) error {
		saves++
		return nil
	}

	row := s.tree.rows[0]
	if !row.Dir {
		t.Fatalf("first row %q is not a directory", row.Path)
	}
	s.toggleDir(row)
	s.toggleDir(treeRow{Path: filepath.Join(proj, "a", "b"), Dir: true})
	if saves != 0 {
		t.Fatalf("toggleDir called Save %d times, want 0", saves)
	}
	if len(s.tree.expanded) != 2 {
		t.Fatalf("expanded = %v, want a and a/b", s.tree.expanded)
	}
}

// TestTreeRowStatCounts measures the per-row disk cost of identity checks:
// the old uncached path, then the first frame and the steady-state frame
// with the tree's memo in place.
func TestTreeRowStatCounts(t *testing.T) {
	const rows = 20
	dir := t.TempDir()
	paths := make([]string, rows)
	want := make([]bool, rows)
	aliases := make([]string, rows)
	for i := range paths {
		path := filepath.Join(dir, fmt.Sprintf("note-%02d.md", i))
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths[i] = path
		aliases[i] = aliasPath(t, path)
		if samePathSpelling(filepath.Clean(path), filepath.Clean(aliases[i])) {
			t.Skipf("alias spelling matches: %q", aliases[i])
		}
		want[i] = i == 0
	}
	s := &Shell{}
	s.Tabs = []Tab{{Path: paths[0]}}

	calls := countStats(t)
	for i := range paths {
		if got := sameFile(paths[0], aliases[i]); got != want[i] {
			t.Fatalf("uncached sameFile(%d) = %v, want %v", i, got, want[i])
		}
	}
	before := *calls

	*calls = 0
	for i := range paths {
		if got := s.cachedSameFile(paths[0], aliases[i]); got != want[i] {
			t.Fatalf("cached sameFile(%d) = %v, want %v", i, got, want[i])
		}
	}
	first := *calls

	*calls = 0
	for i := range paths {
		if got := s.cachedSameFile(paths[0], aliases[i]); got != want[i] {
			t.Fatalf("repeat sameFile(%d) = %v, want %v", i, got, want[i])
		}
	}
	steady := *calls

	t.Logf("%d rows per frame: before %d Stats, first cached frame %d, each later frame %d",
		rows, before, first, steady)
	if first != before || steady != 0 {
		t.Fatalf("Stat counts = %d/%d/%d, want %d/%d/0", before, first, steady, before, before)
	}
}
