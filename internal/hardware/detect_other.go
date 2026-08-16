//go:build !windows

package hardware

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
)

// Detect builds the hardware picture on everything that is not Windows.
//
// The Windows version reads WMI for adapter names and VRAM. There is no
// equivalent here that does not shell out to another program, and inventing a
// number would be worse than admitting there isn't one: the model chooser
// already treats absent VRAM as "fit it in RAM", which is the correct answer on
// a Mac anyway, where the graphics memory is the system memory.
func Detect(ctx context.Context, modelDir string) Profile {
	var p Profile
	warn := func(format string, args ...any) {
		p.Warnings = append(p.Warnings, fmt.Sprintf(format, args...))
	}

	p.CPU = detectCPU(ctx, warn)
	p.Memory = detectMemory(ctx, warn)
	p.GPUs = detectGPUs(ctx, warn)
	p.Storage = detectStorage(modelDir, warn)
	p.OS = detectOS(ctx, warn)
	return p
}

func detectCPU(ctx context.Context, warn func(string, ...any)) CPU {
	c := CPU{Architecture: runtime.GOARCH, LogCores: runtime.NumCPU()}

	if infos, err := cpu.InfoWithContext(ctx); err == nil && len(infos) > 0 {
		c.Vendor = infos[0].VendorID
		c.Model = strings.TrimSpace(infos[0].ModelName)
		c.MHz = infos[0].Mhz
	} else if err != nil {
		warn("processor details unavailable: %v", err)
	}

	if n, err := cpu.CountsWithContext(ctx, false); err == nil && n > 0 {
		c.PhysCores = n
	}
	if n, err := cpu.CountsWithContext(ctx, true); err == nil && n > 0 {
		c.LogCores = n
	}
	if pcts, err := cpu.PercentWithContext(ctx, 300*time.Millisecond, false); err == nil && len(pcts) > 0 {
		c.LoadPercent = pcts[0]
	} else if err != nil {
		warn("processor load unavailable: %v", err)
	}
	c.FreeCapacity = 100 - c.LoadPercent
	if c.FreeCapacity < 0 {
		c.FreeCapacity = 0
	}
	if c.Vendor == "" {
		c.Vendor = "unknown"
	}
	if c.Model == "" {
		c.Model = "Unknown processor"
	}
	return c
}

func detectMemory(ctx context.Context, warn func(string, ...any)) Memory {
	vm, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		warn("memory details unavailable: %v", err)
		return Memory{}
	}
	return Memory{Total: vm.Total, Available: vm.Available, Used: vm.Used}
}

// detectGPUs reports what can be known without shelling out.
//
// On Apple Silicon the graphics processor shares system memory, so there is no
// separate VRAM figure to report and pretending otherwise would make the model
// chooser believe in memory that does not exist. VRAM is left at zero and the
// adapter is marked integrated, which is the truth: llama.cpp's Metal backend
// decides for itself how much to offload, and it is better at that than a
// guess made here.
func detectGPUs(ctx context.Context, warn func(string, ...any)) []GPU {
	if runtime.GOOS != "darwin" {
		return nil
	}
	g := GPU{Vendor: "Apple", Model: "Apple integrated GPU", Discrete: false}
	if info, err := host.InfoWithContext(ctx); err == nil && info.Platform != "" {
		// The chip name is not exposed without calling out to sysctl, so the
		// platform is the closest honest label.
		g.DriverVersion = info.PlatformVersion
	} else if err != nil {
		warn("graphics details unavailable: %v", err)
	}
	return []GPU{g}
}

func detectStorage(modelDir string, warn func(string, ...any)) Storage {
	s := Storage{Path: modelDir}
	usage, err := disk.Usage(modelDir)
	if err != nil {
		warn("storage details unavailable: %v", err)
		return s
	}
	s.Total, s.Free = usage.Total, usage.Free
	return s
}

func detectOS(ctx context.Context, warn func(string, ...any)) OS {
	o := OS{Architecture: runtime.GOARCH, Name: runtime.GOOS}
	info, err := host.InfoWithContext(ctx)
	if err != nil {
		warn("system details unavailable: %v", err)
		return o
	}
	if info.Platform != "" {
		o.Name = info.Platform
	}
	o.Version = info.PlatformVersion
	o.Build = info.KernelVersion
	return o
}
