// Package tools is the allowlist.
//
// The executor can call what is in here and nothing else. Every entry declares
// its risk, whether it needs the user's agreement, and whether its effect can
// be checked afterwards — so those questions are answered once, in one place,
// rather than being re-decided at each call site where one of them could be
// forgotten.
package tools

import "sort"

// Risk is how much damage a tool could do if it were wrong.
type Risk string

const (
	// Safe reads state and changes nothing.
	Safe Risk = "SAFE"
	// Medium is consequential but not destructive: installs, configuration.
	Medium Risk = "MEDIUM"
	// Dangerous can lose data or destabilise the machine.
	Dangerous Risk = "DANGEROUS"
	// Forbidden is never available, whatever asks for it.
	Forbidden Risk = "FORBIDDEN"
)

// Level maps risk onto the specification's confirmation levels.
func (r Risk) Level() int {
	switch r {
	case Safe:
		return 0
	case Medium:
		return 1
	case Dangerous:
		return 2
	default:
		return 3
	}
}

// Category groups tools for diagnostics and for the settings screen.
type Category string

const (
	CatFile        Category = "file"
	CatSystem      Category = "system"
	CatProcess     Category = "process"
	CatApplication Category = "application"
	CatMedia       Category = "media"
	CatStreaming   Category = "streaming"
	CatMinecraft   Category = "minecraft"
	CatWeb         Category = "web"
)

// Tool is one thing Vela can do.
type Tool struct {
	Name string
	// Summary is the step label a user reads in the plan.
	Summary  string
	Category Category
	Risk     Risk
	// Confirm requires the user to agree before the tool runs.
	Confirm bool
	// Verify means the tool's effect is checked independently afterwards.
	//
	// Almost everything sets this. A tool whose result cannot be verified can
	// only ever be reported as attempted, never as done.
	Verify bool
	// Implemented reports whether the executor can actually run this yet.
	// Declaring a tool before it works is how a plan promises something the
	// product cannot deliver, so the planner checks this.
	Implemented bool
	// ReadsUserFiles marks tools that touch the user's own documents, which the
	// privacy screen lists explicitly.
	ReadsUserFiles bool
	// LeavesThePC marks tools that send something off the machine. Vela promises
	// to work locally, so the few that break that promise are labelled and the
	// panel says so where the result appears.
	LeavesThePC bool
}

// registry is the complete allowlist, keyed by name.
var registry = map[string]Tool{}

func register(t Tool) {
	if _, exists := registry[t.Name]; exists {
		panic("duplicate tool registered: " + t.Name)
	}
	// Nothing consequential may be silent, and nothing at all may be
	// unverifiable without saying so. Enforced at start-up rather than trusted.
	if t.Risk != Safe && !t.Confirm {
		panic("tool " + t.Name + " is risky but asks for no confirmation")
	}
	registry[t.Name] = t
}

func init() {
	// FILE — reading is safe; anything that writes needs agreement.
	register(Tool{Name: "search_files", Summary: "Search for files", Category: CatFile,
		Risk: Safe, Verify: true, Implemented: false, ReadsUserFiles: true})
	register(Tool{Name: "search_folders", Summary: "Search for folders", Category: CatFile,
		Risk: Safe, Verify: true, ReadsUserFiles: true})
	register(Tool{Name: "inspect_file", Summary: "Read file details", Category: CatFile,
		Risk: Safe, Verify: true, ReadsUserFiles: true})
	register(Tool{Name: "inspect_folder", Summary: "Read folder details", Category: CatFile,
		Risk: Safe, Verify: true, ReadsUserFiles: true})
	register(Tool{Name: "measure_folder_sizes", Summary: "Measure what is using space",
		Category: CatFile, Risk: Safe, Verify: true, ReadsUserFiles: true})
	register(Tool{Name: "open_folder", Summary: "Open the folder", Category: CatFile,
		Risk: Safe, Verify: true})
	register(Tool{Name: "open_file", Summary: "Open the file", Category: CatFile,
		Risk: Safe, Verify: true})
	register(Tool{Name: "copy_path", Summary: "Copy the path", Category: CatFile,
		Risk: Safe, Verify: true})
	register(Tool{Name: "create_folder", Summary: "Create a folder", Category: CatFile,
		Risk: Medium, Confirm: true, Verify: true, Implemented: true})
	register(Tool{Name: "create_file", Summary: "Create a file", Category: CatFile,
		Risk: Medium, Confirm: true, Verify: true, Implemented: true})
	register(Tool{Name: "rename_file", Summary: "Rename a file", Category: CatFile,
		Risk: Dangerous, Confirm: true, Verify: true})
	register(Tool{Name: "move_file", Summary: "Move a file", Category: CatFile,
		Risk: Dangerous, Confirm: true, Verify: true})
	register(Tool{Name: "delete_file", Summary: "Delete a file", Category: CatFile,
		Risk: Dangerous, Confirm: true, Verify: true})

	// SYSTEM — inspection only.
	register(Tool{Name: "get_cpu_usage", Summary: "Read processor load", Category: CatSystem,
		Risk: Safe, Verify: true})
	register(Tool{Name: "get_memory_usage", Summary: "Read memory use", Category: CatSystem,
		Risk: Safe, Verify: true})
	register(Tool{Name: "get_gpu_usage", Summary: "Read graphics load", Category: CatSystem,
		Risk: Safe, Verify: true})
	register(Tool{Name: "get_disk_usage", Summary: "Read disk space", Category: CatSystem,
		Risk: Safe, Verify: true})
	register(Tool{Name: "get_windows_version", Summary: "Read the Windows version",
		Category: CatSystem, Risk: Safe, Verify: true})
	register(Tool{Name: "get_time", Summary: "Read the clock", Category: CatSystem,
		Risk: Safe, Verify: true, Implemented: true})

	// PROCESS — reading is safe, changing another program's behaviour is not.
	register(Tool{Name: "get_running_processes", Summary: "List what is running",
		Category: CatProcess, Risk: Safe, Verify: true})
	register(Tool{Name: "inspect_process", Summary: "Inspect a program", Category: CatProcess,
		Risk: Safe, Verify: true})
	register(Tool{Name: "monitor_process", Summary: "Watch a program", Category: CatProcess,
		Risk: Safe, Verify: true})
	register(Tool{Name: "set_process_priority", Summary: "Change a program's priority",
		Category: CatProcess, Risk: Medium, Confirm: true, Verify: true})
	register(Tool{Name: "set_process_affinity", Summary: "Restrict a program to some cores",
		Category: CatProcess, Risk: Medium, Confirm: true, Verify: true})
	register(Tool{Name: "set_process_cpu_limit", Summary: "Limit a program's processor use",
		Category: CatProcess, Risk: Medium, Confirm: true, Verify: true})
	register(Tool{Name: "start_process", Summary: "Start a program", Category: CatProcess,
		Risk: Medium, Confirm: true, Verify: true})
	register(Tool{Name: "stop_process", Summary: "Close a program", Category: CatProcess,
		Risk: Dangerous, Confirm: true, Verify: true, Implemented: true})

	// APPLICATION
	register(Tool{Name: "detect_installed_application", Summary: "Check what is installed",
		Category: CatApplication, Risk: Safe, Verify: true})
	register(Tool{Name: "launch_application", Summary: "Open an application",
		Category: CatApplication, Risk: Medium, Confirm: true, Verify: true,
		Implemented: true})
	register(Tool{Name: "configure_application", Summary: "Change an application's settings",
		Category: CatApplication, Risk: Medium, Confirm: true, Verify: true})
	register(Tool{Name: "install_application", Summary: "Install an application",
		Category: CatApplication, Risk: Medium, Confirm: true, Verify: true})

	// MEDIA
	register(Tool{Name: "inspect_video", Summary: "Read video details", Category: CatMedia,
		Risk: Safe, Verify: true, ReadsUserFiles: true})
	register(Tool{Name: "inspect_image", Summary: "Read image details", Category: CatMedia,
		Risk: Safe, Verify: true, ReadsUserFiles: true})
	register(Tool{Name: "convert_media", Summary: "Convert a media file", Category: CatMedia,
		Risk: Medium, Confirm: true, Verify: true, ReadsUserFiles: true})

	// STREAMING
	register(Tool{Name: "detect_obs", Summary: "Find OBS", Category: CatStreaming,
		Risk: Safe, Verify: true})
	register(Tool{Name: "inspect_obs_configuration", Summary: "Read the OBS setup",
		Category: CatStreaming, Risk: Safe, Verify: true})
	register(Tool{Name: "configure_obs", Summary: "Change the OBS setup",
		Category: CatStreaming, Risk: Medium, Confirm: true, Verify: true})

	// WEB -- reading, never writing. The consent that matters is the setting
	// that enables internet access at all, not a prompt on every question.
	register(Tool{Name: "web_search", Summary: "Search the web", Category: CatWeb,
		Risk: Safe, Verify: true, Implemented: true, LeavesThePC: true})
	register(Tool{Name: "read_web_page", Summary: "Read a page", Category: CatWeb,
		Risk: Safe, Verify: true, Implemented: true, LeavesThePC: true})

	// MINECRAFT
	register(Tool{Name: "detect_minecraft", Summary: "Find Minecraft", Category: CatMinecraft,
		Risk: Safe, Verify: true})
	register(Tool{Name: "detect_curseforge", Summary: "Find CurseForge", Category: CatMinecraft,
		Risk: Safe, Verify: true})
	register(Tool{Name: "inspect_modpack", Summary: "Read a modpack", Category: CatMinecraft,
		Risk: Safe, Verify: true})
	register(Tool{Name: "validate_mod_dependencies", Summary: "Check mod dependencies",
		Category: CatMinecraft, Risk: Safe, Verify: true})
	register(Tool{Name: "install_mod", Summary: "Install a mod", Category: CatMinecraft,
		Risk: Medium, Confirm: true, Verify: true})
	register(Tool{Name: "create_modpack", Summary: "Build a modpack", Category: CatMinecraft,
		Risk: Medium, Confirm: true, Verify: true})
}

// Lookup returns a tool from the allowlist.
//
// A name that is not here is not a tool Vela has, however confidently anything
// asked for it.
func Lookup(name string) (Tool, bool) {
	t, ok := registry[name]
	return t, ok
}

// All returns every registered tool, ordered by name.
func All() []Tool {
	out := make([]Tool, 0, len(registry))
	for _, t := range registry {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// MarkImplemented records that the executor can now run a tool. It exists so
// the plan can distinguish "Vela will do this" from "Vela knows what this
// would be, but cannot do it yet".
func MarkImplemented(names ...string) {
	for _, n := range names {
		if t, ok := registry[n]; ok {
			t.Implemented = true
			registry[n] = t
		}
	}
}

// SetImplementedForTest flips the implemented flag. It exists so a test can
// restore the registry after exercising the runnable path, keeping tests from
// leaking state into one another.
func SetImplementedForTest(name string, implemented bool) {
	if t, ok := registry[name]; ok {
		t.Implemented = implemented
		registry[name] = t
	}
}

func init() {
	// Phase 4: these are wired to the executor and can genuinely run. The rest
	// stay declared but unavailable, and the planner marks any plan containing
	// them as not runnable rather than implying otherwise.
	MarkImplemented(
		"search_files", "search_folders", "inspect_folder", "inspect_file",
		"open_folder", "get_disk_usage", "get_running_processes",
		"inspect_process", "get_cpu_usage", "get_memory_usage",
	)
}
