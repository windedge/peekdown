package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync"
	"time"
)

type pprofMode uint8

const (
	pprofOff pprofMode = iota
	pprofCPU
	pprofAlloc
	pprofAll
	pprofAuto
)

// A long run may only stutter after hours. Auto mode leaves a short CPU
// profile in the temp directory every hour so the bad window is captured
// without anyone watching the process.
const (
	autoFirstProfile  = 5 * time.Minute
	autoProfileEvery  = time.Hour
	autoProfileLength = 30 * time.Second
	cpuProfileName    = "peekdown-cpu.pprof"
	allocProfileName  = "peekdown-allocs.pprof"
)

var debugPprofSetting = sync.OnceValue(func() pprofMode {
	return parsePprofMode(os.Getenv("PEEKDOWN_PPROF"))
})

func parsePprofMode(value string) pprofMode {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "cpu":
		return pprofCPU
	case "mem", "allocs":
		return pprofAlloc
	case "all":
		return pprofAll
	case "auto":
		return pprofAuto
	default:
		return pprofOff
	}
}

func pprofPath(name string) string { return filepath.Join(os.TempDir(), name) }

func autoProfileName(minute int64) string {
	return fmt.Sprintf("peekdown-cpu-%d.pprof", minute)
}

// pprofSession owns the global CPU profiler and the auto sampler. Sampling
// is shut down on the normal exit path, which closes the current segment.
type pprofSession struct {
	mu        sync.Mutex
	stop      chan struct{}
	done      chan struct{}
	cpu       *os.File
	recording bool
}

var profile pprofSession

// StartPprof starts the profile the environment asked for. It is safe to
// call with no mode set: nothing is written unless diagnostics are on.
func StartPprof() {
	switch debugPprofSetting() {
	case pprofCPU:
		startCPUProfile(pprofPath(cpuProfileName))
	case pprofAlloc:
		writeAllocProfile(pprofPath(allocProfileName))
	case pprofAll:
		startCPUProfile(pprofPath(cpuProfileName))
		writeAllocProfile(pprofPath(allocProfileName))
	case pprofAuto:
		profile.startAuto()
	}
}

// StopPprof ends the CPU profile and the auto sampler, if either is active.
func StopPprof() {
	profile.stopAuto()
	profile.stopCPU()
}

func startCPUProfile(path string) {
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[pprof] cpu %s: %v\n", path, err)
		return
	}
	profile.mu.Lock()
	defer profile.mu.Unlock()
	if err := pprof.StartCPUProfile(f); err != nil {
		f.Close()
		fmt.Fprintf(os.Stderr, "[pprof] cpu %s: %v\n", path, err)
		return
	}
	profile.cpu = f
	profile.recording = true
	fmt.Fprintf(os.Stderr, "[pprof] cpu=%s\n", path)
}

func (p *pprofSession) stopCPU() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.recording {
		return
	}
	pprof.StopCPUProfile()
	p.cpu.Close()
	p.cpu = nil
	p.recording = false
}

func writeAllocProfile(path string) {
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[pprof] allocs %s: %v\n", path, err)
		return
	}
	defer f.Close()
	if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
		fmt.Fprintf(os.Stderr, "[pprof] allocs %s: %v\n", path, err)
		return
	}
	fmt.Fprintf(os.Stderr, "[pprof] allocs=%s\n", path)
}

func (p *pprofSession) startAuto() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stop != nil {
		return
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	p.stop, p.done = stop, done
	go p.autoLoop(stop, done)
}

func (p *pprofSession) autoLoop(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	timer := time.NewTimer(autoFirstProfile)
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case <-timer.C:
		}
		p.capture(stop)
		timer.Reset(autoProfileEvery)
	}
}

func (p *pprofSession) capture(stop <-chan struct{}) {
	minute := uptimeMinutes(time.Now())
	path := pprofPath(autoProfileName(minute))
	startCPUProfile(path)
	defer p.stopCPU()
	timer := time.NewTimer(autoProfileLength)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-stop:
	}
	fmt.Fprintf(os.Stderr, "[pprof] auto minute=%d file=%s\n", minute, path)
}

func (p *pprofSession) stopAuto() {
	p.mu.Lock()
	stop, done := p.stop, p.done
	p.stop, p.done = nil, nil
	p.mu.Unlock()
	if stop == nil {
		return
	}
	close(stop)
	<-done
}
