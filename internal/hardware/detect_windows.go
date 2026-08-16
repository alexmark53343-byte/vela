//go:build windows

package hardware

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"golang.org/x/sys/windows/registry"
)

// Detect builds the hardware profile. Every probe is individually recoverable:
// a machine where one WMI class is unavailable still produces a usable profile
// with a warning rather than failing to start.
func Detect(ctx context.Context, modelDir string) Profile {
	var p Profile
	warn := func(format string, args ...any) {
		p.Warnings = append(p.Warnings, fmt.Sprintf(format, args...))
	}

	p.CPU = detectCPU(ctx, warn)
	p.Memory = detectMemory(ctx, warn)
	p.GPUs = detectGPUs(warn)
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

	// A short sample: long enough to be meaningful, short enough that startup
	// does not stall behind it.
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

func detectStorage(dir string, warn func(string, ...any)) Storage {
	if dir == "" {
		dir = os.Getenv("LOCALAPPDATA")
	}
	if dir == "" {
		dir = "C:\\"
	}
	u, err := disk.Usage(dir)
	if err != nil {
		warn("storage details unavailable: %v", err)
		return Storage{Path: dir}
	}
	return Storage{Path: dir, Total: u.Total, Free: u.Free}
}

func detectOS(ctx context.Context, warn func(string, ...any)) OS {
	o := OS{Name: "Windows", Architecture: runtime.GOARCH}
	info, err := host.InfoWithContext(ctx)
	if err != nil {
		warn("Windows version unavailable: %v", err)
		return o
	}
	o.Version = info.PlatformVersion
	o.Name = info.Platform
	if o.Name == "" {
		o.Name = "Windows"
	}
	// gopsutil returns things like "10.0.26200.8973 Build 26200.8973"; keep one
	// build number, not two.
	o.Build = strings.TrimPrefix(strings.Fields(info.KernelVersion + " ")[0], "10.0.")

	// gopsutil reports Windows 11 as 10.0.x; the marketing name comes from the
	// build number, and users recognise "Windows 11" and not "10.0.26200".
	if b, err := strconv.Atoi(firstField(info.KernelVersion, '.')); err == nil && b >= 22000 {
		if strings.Contains(o.Name, "10") {
			o.Name = strings.Replace(o.Name, "10", "11", 1)
		}
	}
	return o
}

func firstField(s string, sep byte) string {
	if i := strings.IndexByte(s, sep); i >= 0 {
		return s[:i]
	}
	return s
}

// videoController mirrors the subset of Win32_VideoController we consume.
type videoController struct {
	Name                        string
	AdapterCompatibility        string
	AdapterRAM                  uint32
	DriverVersion               string
	VideoProcessor              string
	PNPDeviceID                 string
	CurrentHorizontalResolution uint32
}

func detectGPUs(warn func(string, ...any)) []GPU {
	var controllers []videoController
	if err := wmiQuery("SELECT Name, AdapterCompatibility, AdapterRAM, DriverVersion, VideoProcessor, PNPDeviceID, CurrentHorizontalResolution FROM Win32_VideoController", &controllers); err != nil {
		warn("graphics details unavailable: %v", err)
		return nil
	}

	// The registry carries the true VRAM size as a 64-bit value; WMI's
	// AdapterRAM is a uint32 and silently saturates at 4 GB, which would
	// mis-tier every modern card.
	regVRAM := vramFromRegistry()

	gpus := make([]GPU, 0, len(controllers))
	for _, c := range controllers {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		g := GPU{
			Vendor:        strings.TrimSpace(c.AdapterCompatibility),
			Model:         name,
			VRAM:          uint64(c.AdapterRAM),
			DriverVersion: strings.TrimSpace(c.DriverVersion),
			Discrete:      isDiscrete(name, c.AdapterCompatibility),
		}
		if v, ok := regVRAM[strings.ToLower(name)]; ok && v > g.VRAM {
			g.VRAM = v
		}
		gpus = append(gpus, g)
	}
	return gpus
}

// displayClassGUID is the Windows device class holding display adapters.
const displayClassGUID = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`

func vramFromRegistry() map[string]uint64 {
	out := map[string]uint64{}
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClassGUID, registry.READ)
	if err != nil {
		return out
	}
	defer root.Close()

	subs, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return out
	}
	for _, name := range subs {
		k, err := registry.OpenKey(root, name, registry.READ)
		if err != nil {
			continue
		}
		size, _, err := k.GetIntegerValue("HardwareInformation.qwMemorySize")
		desc, _, derr := k.GetStringValue("DriverDesc")
		k.Close()
		if err != nil || derr != nil || size == 0 {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(desc))] = size
	}
	return out
}

// isDiscrete classifies an adapter. Integrated graphics carve their memory out
// of system RAM, so counting it as VRAM would double-count the same bytes.
func isDiscrete(name, vendor string) bool {
	n := strings.ToLower(name + " " + vendor)
	for _, integrated := range []string{
		"intel(r) uhd", "intel(r) hd graphics", "intel(r) iris",
		"radeon(tm) graphics", "radeon(tm) vega", "amd radeon(tm) graphics",
		"microsoft basic display", "microsoft remote display",
		"parsec", "virtual", "vmware", "citrix", "meta virtual",
	} {
		if strings.Contains(n, integrated) {
			return false
		}
	}
	for _, discrete := range []string{"nvidia", "geforce", "quadro", "rtx", "radeon rx", "arc(tm)"} {
		if strings.Contains(n, discrete) {
			return true
		}
	}
	return false
}
