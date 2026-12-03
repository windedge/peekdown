//go:build windows

package register

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func readString(root registry.Key, path, name string) (string, error) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	return v, err
}

func mustString(t *testing.T, path, name string) string {
	t.Helper()
	v, err := readString(registry.CURRENT_USER, path, name)
	if err != nil {
		t.Fatalf("read %s %s: %v", path, name, err)
	}
	return v
}

// TestRegister reads back the keys written for a throwaway extension and
// a fake exe. It never writes the real markdown ProgIDs: the test binary
// is deleted after the run, so leaving its path there breaks double-click.
func TestRegister(t *testing.T) {
	const ext = "zktestassoc"
	const fakeExe = `C:\peekdown-register-test\peekdown-fake.exe`
	progID := appProgID(ext)
	exeName := filepath.Base(fakeExe)
	class := `Software\Classes\` + progID
	extKey := `Software\Classes\.` + ext
	apps := `Software\Classes\Applications\` + exeName
	t.Cleanup(func() {
		deleteTree(registry.CURRENT_USER, class)
		deleteTree(registry.CURRENT_USER, extKey)
		deleteTree(registry.CURRENT_USER, apps)
	})

	type realCommand struct{ ext, path, before string }
	var realCommands []realCommand
	for _, realExt := range []string{"md", "markdown"} {
		path := appProgID(realExt) + `\shell\open\command`
		before, err := readString(registry.CLASSES_ROOT, path, "")
		if err != nil {
			// A machine that never registered Peekdown has no real
			// command to guard; the check only applies when it exists.
			continue
		}
		realCommands = append(realCommands, realCommand{realExt, path, before})
	}
	if len(realCommands) == 0 {
		t.Log("no real .md/.markdown command keys found; rewrite guard skipped")
	}

	note, err := register(fakeExe, []string{"." + ext})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	_ = note

	for _, real := range realCommands {
		got, err := readString(registry.CLASSES_ROOT, real.path, "")
		if err != nil {
			t.Errorf("read real .%s command: %v", real.ext, err)
			continue
		}
		if got != real.before {
			t.Errorf("real .%s command changed: before %q, after %q", real.ext, real.before, got)
		}
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, class, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("open ProgID key: %v", err)
	}
	k.Close()
	if progID != "com.windedge.peekdown."+ext {
		t.Errorf("progID for .%s: %q", ext, progID)
	}
	if got := mustString(t, class, ""); got != "Markdown Document" {
		t.Errorf("ProgID default: %q", got)
	}
	if got := mustString(t, class, "FriendlyAppName"); got != "Peekdown" {
		t.Errorf("FriendlyAppName: %q", got)
	}
	if got := mustString(t, class+`\DefaultIcon`, ""); got != fakeExe+",0" {
		t.Errorf("DefaultIcon: %q", got)
	}
	if got := mustString(t, class+`\shell\open`, "FriendlyAppName"); got != "Peekdown" {
		t.Errorf("shell open FriendlyAppName: %q", got)
	}
	if got := mustString(t, class+`\shell\open\command`, ""); got != `"`+fakeExe+`" "%1"` {
		t.Errorf("shell open command: %q", got)
	}
	if got := mustString(t, extKey, ""); got != progID {
		t.Errorf("extension default: %q", got)
	}
	if got := mustString(t, extKey+`\OpenWithProgids`, progID); got != "" {
		t.Errorf("OpenWithProgids %s: %q", progID, got)
	}
	k, err = registry.OpenKey(registry.CURRENT_USER, extKey+`\OpenWithProgids`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf("open OpenWithProgids: %v", err)
	}
	if _, _, err := k.GetStringValue(legacyProgID); err != nil {
		t.Errorf("OpenWithProgids %s: %v", legacyProgID, err)
	}
	k.Close()
	if got := mustString(t, apps, "FriendlyAppName"); got != "Peekdown" {
		t.Errorf("Applications FriendlyAppName: %q", got)
	}
	if got := mustString(t, apps+`\shell\open`, "FriendlyAppName"); got != "Peekdown" {
		t.Errorf("Applications shell open FriendlyAppName: %q", got)
	}
	if got := mustString(t, apps+`\shell\open\command`, ""); got != `"`+fakeExe+`" "%1"` {
		t.Errorf("Applications command: %q", got)
	}
}

// TestDeleteOrphanUserChoice exercises the orphaned-choice removal on a
// throwaway extension, never on the real .md state.
func TestDeleteOrphanUserChoice(t *testing.T) {
	const ext = "zktestassociation"
	base := `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.` + ext
	path := base + `\UserChoice`
	progID := appProgID(ext)
	class := `Software\Classes\` + progID
	otherProgID := "Other.Association.Test"
	otherClass := `Software\Classes\` + otherProgID
	t.Cleanup(func() {
		deleteTree(registry.CURRENT_USER, class)
		deleteTree(registry.CURRENT_USER, otherClass)
		deleteTree(registry.CURRENT_USER, base)
	})

	mkChoice := func(progid string) {
		t.Helper()
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
		if err := k.SetStringValue("ProgId", progid); err != nil {
			t.Fatalf("set ProgId: %v", err)
		}
		k.Close()
	}
	choiceExists := func() bool {
		_, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
		return err == nil
	}

	// A ghost ProgID has no defining key, so the choice is dropped.
	mkChoice("Ghost.ProgID")
	if got := userChoice(ext, progID); got != choiceOrphan {
		t.Errorf("ghost choice classified as %v", got)
	}
	deleteOrphanUserChoice(ext, progID)
	if choiceExists() {
		t.Errorf("orphaned UserChoice still present at %s", path)
	}

	// A choice naming a ProgID another app still defines is kept and
	// answered with a hint instead of a dialog.
	if _, _, err := registry.CreateKey(registry.CURRENT_USER, otherClass, registry.SET_VALUE); err != nil {
		t.Fatalf("create %s: %v", otherClass, err)
	}
	mkChoice(otherProgID)
	if got := userChoice(ext, progID); got != choiceOther {
		t.Errorf("other app choice classified as %v", got)
	}
	deleteOrphanUserChoice(ext, progID)
	if !choiceExists() {
		t.Errorf("other app UserChoice deleted at %s", path)
	}
	hint := choiceHint(ext, choiceOther)
	if !strings.Contains(hint, "Windows UserChoice") || !strings.Contains(hint, "Windows settings") {
		t.Errorf("other app hint: %q", hint)
	}
	registry.DeleteKey(registry.CURRENT_USER, path)
}

func TestChoiceHint(t *testing.T) {
	for _, c := range []choice{choiceMissing, choiceOurs} {
		if hint := choiceHint("md", c); hint != "" {
			t.Errorf("hint for %v: %q", c, hint)
		}
	}
	if hint := choiceHint("md", choiceOrphan); !strings.Contains(hint, "Removed a stale default for .md") {
		t.Errorf("orphan hint: %q", hint)
	}
}

// deleteTree removes key and its subkeys: DeleteKey refuses a key that
// has children, so the tree is walked bottom-up. Best effort: a
// failure only leaves a stale throwaway key behind.
func deleteTree(root registry.Key, path string) {
	if k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS); err == nil {
		subs, _ := k.ReadSubKeyNames(-1)
		for _, sub := range subs {
			deleteTree(root, path+"\\"+sub)
		}
		k.Close()
	}
	registry.DeleteKey(root, path)
}
