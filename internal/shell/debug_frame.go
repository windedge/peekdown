package shell

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// Diagnostics are opt-in: a frame-by-frame trace is only useful while
// reproducing a stutter, and printing one costs frames on every other run.
const (
	frameSummaryEvery      = time.Second
	slowFrameAfter         = 100 * time.Millisecond
	maxSlowFramesPerSecond = 10
	startupPhaseSpan       = time.Minute
)

var debugFrameSetting = sync.OnceValue(func() bool {
	return os.Getenv("PEEKDOWN_DEBUG_FRAME") == "1"
})

// debugProcessStart is read once so every diagnostic reports the same
// uptime, however long the process has been running.
var debugProcessStart = sync.OnceValue(time.Now)()

func debugFrameEnabled() bool { return debugFrameSetting() }

// A field build may be started without ever drawing a frame; one line at
// startup confirms the trace is armed and marks the uptime's origin.
func init() {
	if debugFrameEnabled() {
		debugFrameLog("enabled uptime_m=0 phase=startup")
	}
}

func debugFrameLog(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[frame] "+format+"\n", args...)
}

func uptimeMinutesSince(start, now time.Time) int64 {
	if !now.After(start) {
		return 0
	}
	return int64(now.Sub(start) / time.Minute)
}

func uptimePhaseSince(start, now time.Time) string {
	if !now.After(start) || now.Sub(start) < startupPhaseSpan {
		return "startup"
	}
	return "longrun"
}

func uptimeMinutes(now time.Time) int64 {
	return uptimeMinutesSince(debugProcessStart, now)
}

func uptimePhase(now time.Time) string {
	return uptimePhaseSince(debugProcessStart, now)
}

// frameCounts aggregates one second of frame gaps and view builds. Gaps
// come from the frame clock, builds from the view: the two together tell
// whether a slow frame was the engine's or the document layout's.
type frameCounts struct {
	since    time.Time
	frames   int
	gaps     int
	gapSum   time.Duration
	gapMax   time.Duration
	builds   int
	buildSum time.Duration
	buildMax time.Duration
}

func (c *frameCounts) reset(now time.Time) {
	*c = frameCounts{since: now}
}

func (c *frameCounts) addGap(now, last time.Time) {
	if c.since.IsZero() {
		c.reset(now)
	}
	c.frames++
	gap := now.Sub(last)
	if gap <= 0 {
		return
	}
	c.gaps++
	c.gapSum += gap
	if gap > c.gapMax {
		c.gapMax = gap
	}
}

func (c *frameCounts) addBuild(d time.Duration) {
	if d <= 0 {
		return
	}
	if c.since.IsZero() {
		c.reset(time.Now())
	}
	c.builds++
	c.buildSum += d
	if d > c.buildMax {
		c.buildMax = d
	}
}

// summary formats and clears the window. One line per second keeps a
// long-running trace readable, while slow frames are logged as they happen.
func (c *frameCounts) summary(now time.Time) (string, bool) {
	if c.since.IsZero() || now.Sub(c.since) < frameSummaryEvery {
		return "", false
	}
	span := now.Sub(c.since)
	fps := float64(c.frames) / span.Seconds()
	avg := time.Duration(0)
	if c.gaps > 0 {
		avg = c.gapSum / time.Duration(c.gaps)
	}
	buildAvg := time.Duration(0)
	if c.builds > 0 {
		buildAvg = c.buildSum / time.Duration(c.builds)
	}
	line := fmt.Sprintf("fps=%.1f avg=%.1fms max=%.1fms view_avg=%.1fms view_max=%.1fms uptime_m=%d phase=%s",
		fps, ms(avg), ms(c.gapMax), ms(buildAvg), ms(c.buildMax),
		uptimeMinutes(now), uptimePhase(now))
	c.reset(now)
	return line, true
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// slowFrameLimiter caps the burst a genuine stall causes: a renderer that
// wakes every 100ms after a long pause would otherwise drown the summary.
type slowFrameLimiter struct {
	second int64
	used   int
}

func (l *slowFrameLimiter) allow(now time.Time) bool {
	second := now.Unix()
	if second != l.second {
		l.second = second
		l.used = 0
	}
	if l.used >= maxSlowFramesPerSecond {
		return false
	}
	l.used++
	return true
}

// frameDiagnostics is owned by the shell's frame, the only thread that
// samples it.
type frameDiagnostics struct {
	counts frameCounts
	slow   slowFrameLimiter
	last   time.Time
}

func (d *frameDiagnostics) begin(now time.Time) {
	if !debugFrameEnabled() {
		return
	}
	if d.last.IsZero() {
		d.last = now
		d.counts.reset(now)
		return
	}
	previous := d.last
	d.last = now
	gap := now.Sub(previous)
	d.counts.addGap(now, previous)
	if gap > slowFrameAfter && d.slow.allow(now) {
		debugFrameLog("slow=%.1fms uptime_m=%d phase=%s", ms(gap), uptimeMinutes(now), uptimePhase(now))
	}
}

func (d *frameDiagnostics) build(elapsed time.Duration) {
	if debugFrameEnabled() {
		d.counts.addBuild(elapsed)
	}
}

func (d *frameDiagnostics) end(now time.Time) {
	if !debugFrameEnabled() {
		return
	}
	if line, ok := d.counts.summary(now); ok {
		debugFrameLog("%s", line)
	}
}
