package model

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/process"
)

// pidFile records the runtime Vela started, so a later run can clean up after a
// crash.
func (m *Manager) pidFile() string {
	return filepath.Join(m.paths.Runtime, "runtime.pid")
}

// recordRuntimePID remembers the child so it can be found again.
func (m *Manager) recordRuntimePID(pid int) {
	_ = os.WriteFile(m.pidFile(), []byte(strconv.Itoa(pid)), 0o644)
}

// KillOrphanedRuntime stops an inference server left behind by a previous run.
//
// The runtime is a child process stopped by a deferred call, which never runs
// when Vela is force-killed or crashes. The orphan keeps its several gigabytes
// and, worse, keeps the graphics card: a second Vela then loads a second copy
// that no longer fits in video memory and falls back to the processor. The
// symptom is the assistant becoming many times slower for no visible reason,
// which is exactly what happened.
func (m *Manager) KillOrphanedRuntime() {
	data, err := os.ReadFile(m.pidFile())
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		os.Remove(m.pidFile())
		return
	}

	proc, err := process.NewProcess(int32(pid))
	if err != nil {
		os.Remove(m.pidFile())
		return
	}
	// Check the name before killing: PIDs are reused, and terminating whatever
	// inherited this number would be considerably worse than a slow assistant.
	name, err := proc.Name()
	if err != nil || !strings.EqualFold(strings.TrimSuffix(name, ".exe"),
		strings.TrimSuffix(ServerExecutable, ".exe")) {
		os.Remove(m.pidFile())
		return
	}

	_ = proc.Kill()
	os.Remove(m.pidFile())
	m.log("runtime.orphan_killed", map[string]any{"pid": pid})
}
