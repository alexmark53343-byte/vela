package executor

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"
)

const gib = 1 << 30

// runDiskUsage reports free and used space on every fixed drive.
func runDiskUsage(p Phrases) Result {
	out := Result{Title: p.DiskSpace}
	for _, root := range drives() {
		u, err := disk.Usage(root)
		if err != nil {
			continue
		}
		out.Facts = append(out.Facts, Fact{
			Label: strings.TrimSuffix(root, `\`),
			Value: fmt.Sprintf("%.0f GB free of %.0f GB (%.0f%% used)",
				float64(u.Free)/gib, float64(u.Total)/gib, u.UsedPercent),
		})
	}
	if len(out.Facts) == 0 {
		return Result{Failed: "no drives could be read"}
	}
	out.Summary = fmt.Sprintf("Read %d drive(s).", len(out.Facts))
	// The numbers were read from the live filesystem, which is the check.
	out.Verified = true
	return out
}

// runProcesses reports what is running, or details of one program.
func runProcesses(name string, p Phrases) Result {
	procs, err := process.Processes()
	if err != nil {
		return Result{Failed: "the process list could not be read"}
	}

	type entry struct {
		name string
		mem  uint64
		pid  int32
	}
	var found []entry
	want := strings.ToLower(strings.TrimSuffix(name, ".exe"))

	for _, p := range procs {
		n, err := p.Name()
		if err != nil {
			continue
		}
		if want != "" && !strings.Contains(strings.ToLower(n), want) {
			continue
		}
		mi, err := p.MemoryInfo()
		var rss uint64
		if err == nil && mi != nil {
			rss = mi.RSS
		}
		found = append(found, entry{name: n, mem: rss, pid: p.Pid})
	}

	if len(found) == 0 {
		if want != "" {
			return Result{Title: p.Running, Verified: true,
				Summary: fmt.Sprintf("%s is not running.", name)}
		}
		return Result{Failed: "nothing could be read from the process list"}
	}

	sort.Slice(found, func(i, j int) bool { return found[i].mem > found[j].mem })
	if len(found) > 12 {
		found = found[:12]
	}

	out := Result{Title: p.Running, Verified: true}
	for _, e := range found {
		out.Facts = append(out.Facts, Fact{
			Label: e.name,
			Value: fmt.Sprintf("%.0f MB · pid %d", float64(e.mem)/(1024*1024), e.pid),
		})
	}
	out.Summary = fmt.Sprintf("%d programs, heaviest first.", len(out.Facts))
	return out
}

// runSystem reports the live state of the machine.
func runSystem(p Phrases) Result {
	out := Result{Title: p.ThisPC, Verified: true}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if pcts, err := cpu.PercentWithContext(ctx, 400*time.Millisecond, false); err == nil && len(pcts) > 0 {
		out.Facts = append(out.Facts, Fact{
			Label: "Processor", Value: fmt.Sprintf("%.0f%% in use", pcts[0])})
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		out.Facts = append(out.Facts, Fact{
			Label: "Memory",
			Value: fmt.Sprintf("%.1f GB free of %.0f GB",
				float64(vm.Available)/gib, float64(vm.Total)/gib)})
	}
	if len(out.Facts) == 0 {
		return Result{Failed: "the system state could not be read"}
	}
	out.Summary = p.ReadLive
	return out
}

// runTime reports the clock and the date.
//
// Trivial, and worth having as its own tool: "what time is it" is a question
// about this machine, and answering it from the local clock is both instant and
// correct, where sending it to a model or the internet would be neither.
func runTime(p Phrases) Result {
	now := time.Now()
	_, offset := now.Zone()
	zone, _ := now.Zone()

	return Result{
		Title:    p.TimeAndDate,
		Summary:  now.Format("15:04") + " on " + now.Format("Monday 2 January 2006"),
		Verified: true,
		Facts: []Fact{
			{Label: "Time", Value: now.Format("15:04:05")},
			{Label: "Date", Value: now.Format("Monday 2 January 2006")},
			{Label: "Time zone", Value: fmt.Sprintf("%s (UTC%+d)", zone, offset/3600)},
		},
	}
}
