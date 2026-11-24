package shell

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePprofMode(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  pprofMode
	}{
		{"", pprofOff},
		{"0", pprofOff},
		{"off", pprofOff},
		{"1", pprofCPU},
		{"cpu", pprofCPU},
		{" CPU ", pprofCPU},
		{"mem", pprofAlloc},
		{"allocs", pprofAlloc},
		{"all", pprofAll},
		{"auto", pprofAuto},
		{"AUTO", pprofAuto},
		{"auto,mem", pprofOff},
	} {
		if got := parsePprofMode(tc.value); got != tc.want {
			t.Errorf("parsePprofMode(%q) = %d, want %d", tc.value, got, tc.want)
		}
	}
}

func TestAutoProfileName(t *testing.T) {
	if got := autoProfileName(5); got != "peekdown-cpu-5.pprof" {
		t.Fatalf("autoProfileName(5) = %q", got)
	}
	if got := autoProfileName(125); got != "peekdown-cpu-125.pprof" {
		t.Fatalf("autoProfileName(125) = %q", got)
	}
	path := pprofPath(autoProfileName(65))
	if !filepath.IsAbs(path) || !strings.HasSuffix(path, "peekdown-cpu-65.pprof") {
		t.Fatalf("auto profile path = %q", path)
	}
}

func TestPprofSessionStopWithoutStart(t *testing.T) {
	var session pprofSession
	session.stopAuto()
	session.stopCPU()
}
