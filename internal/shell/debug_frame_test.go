package shell

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestFrameCountsSummary(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	var counts frameCounts
	counts.reset(start)
	for i := range 10 {
		gapStart := start.Add(time.Duration(i) * 100 * time.Millisecond)
		counts.addGap(gapStart.Add(100*time.Millisecond), gapStart)
	}
	counts.addBuild(8 * time.Millisecond)
	counts.addBuild(20 * time.Millisecond)

	now := start.Add(2 * time.Second)
	line, ok := counts.summary(now)
	if !ok {
		t.Fatal("no summary after a two-second window")
	}
	for _, want := range []string{
		"avg=100.0ms", "max=100.0ms", "view_avg=14.0ms", "view_max=20.0ms",
		"fps=5.0", "uptime_m=", "phase=",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("summary %q missing %q", line, want)
		}
	}
	if _, ok := counts.summary(now); ok {
		t.Fatal("summary did not reset its window")
	}
}

func TestUptimePhase(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	if got := uptimeMinutesSince(start, start); got != 0 {
		t.Fatalf("uptime at start = %d, want 0", got)
	}
	if got := uptimeMinutesSince(start, start.Add(65*time.Minute)); got != 65 {
		t.Fatalf("uptime after 65m = %d, want 65", got)
	}
	for _, tc := range []struct {
		elapsed time.Duration
		want    string
	}{
		{59 * time.Second, "startup"},
		{time.Minute, "longrun"},
		{61 * time.Second, "longrun"},
	} {
		if got := uptimePhaseSince(start, start.Add(tc.elapsed)); got != tc.want {
			t.Errorf("phase after %s = %q, want %q", tc.elapsed, got, tc.want)
		}
	}
}

func TestSlowFrameLimiter(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	var limiter slowFrameLimiter
	for i := range maxSlowFramesPerSecond {
		if !limiter.allow(base.Add(time.Duration(i) * 10 * time.Millisecond)) {
			t.Fatalf("slow frame %d rejected inside the first second", i+1)
		}
	}
	if limiter.allow(base.Add(500 * time.Millisecond)) {
		t.Fatal("slow frames were not capped within one second")
	}
	if !limiter.allow(base.Add(time.Second)) {
		t.Fatal("slow frames were not allowed in the next second")
	}
}

func TestFrameDiagnosticsLogsSlowFrames(t *testing.T) {
	old := debugFrameSetting
	debugFrameSetting = func() bool { return true }
	defer func() { debugFrameSetting = old }()

	base := time.Now()
	var d frameDiagnostics
	out := captureStderr(t, func() {
		d.begin(base)
		d.begin(base.Add(150 * time.Millisecond))
		d.begin(base.Add(260 * time.Millisecond))
	})
	if got := strings.Count(out, "[frame] slow="); got != 2 {
		t.Fatalf("slow lines = %d, want 2: %q", got, out)
	}
	for _, want := range []string{"slow=150.0ms", "slow=110.0ms", "uptime_m=", "phase="} {
		if !strings.Contains(out, want) {
			t.Errorf("slow line %q missing %q", out, want)
		}
	}

	out = captureStderr(t, func() {
		d.build(12 * time.Millisecond)
		d.end(base.Add(1500 * time.Millisecond))
	})
	if !strings.Contains(out, "[frame] fps=") || !strings.Contains(out, "uptime_m=") {
		t.Fatalf("missing one-second summary: %q", out)
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = writer
	defer func() {
		os.Stderr = old
		reader.Close()
	}()
	fn()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
