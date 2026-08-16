// Package intent turns a sentence into a structured, validated action.
//
// The division of labour here is the whole point of the architecture. The
// grammar the runtime compiles from the schema guarantees the *shape* of what
// comes back: it will be JSON, it will have these fields, the enums will hold.
// It guarantees nothing about the *meaning* — a real reply from a 14B model
// listed "program_files" twice in the same array, which is valid against the
// schema and wrong. Everything past Parse exists to catch that.
package intent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Kind is the action the user is asking for.
type Kind string

const (
	SearchFiles   Kind = "SEARCH_FILES"
	OpenFolder    Kind = "OPEN_FOLDER"
	InspectFile   Kind = "INSPECT_FILE"
	DiskUsage     Kind = "GET_DISK_USAGE"
	LargestFolder Kind = "FIND_LARGE_ITEMS"
	ListProcesses Kind = "LIST_PROCESSES"
	InspectSystem Kind = "INSPECT_SYSTEM"
	// WebLookup answers a question that needs the internet. It is the one
	// intent that sends anything off this PC, so it is named explicitly rather
	// than hidden inside a general question-answering path.
	WebLookup Kind = "WEB_LOOKUP"
	// GetTime answers the clock and the date. It reads the machine, so it never
	// needs the internet.
	GetTime Kind = "GET_TIME"
	// CreateFile and CreateFolder are the first intents that change the disk.
	CreateFile   Kind = "CREATE_FILE"
	CreateFolder Kind = "CREATE_FOLDER"
	// LaunchApp starts a program.
	LaunchApp Kind = "LAUNCH_APP"
	// CloseApp stops a running program. Its opposite exists as a separate
	// intent because a model with no way to say "close" will say "open".
	CloseApp Kind = "CLOSE_APP"
	// Unknown is what the model must answer when it does not understand.
	// Offering it an honest way out is what stops it inventing an action.
	Unknown Kind = "UNKNOWN"
)

// AllKinds lists every intent the model may produce.
func AllKinds() []Kind {
	return []Kind{SearchFiles, OpenFolder, InspectFile, DiskUsage,
		LargestFolder, ListProcesses, InspectSystem, WebLookup, GetTime,
		CreateFile, CreateFolder, LaunchApp, CloseApp, Unknown}
}

// Location is a coarse, named place to look. The model never sees or writes a
// filesystem path: it picks from this list and the executor resolves it. A
// model that cannot name a path cannot be talked into naming C:\Windows.
type Location string

const (
	LocUserProfile  Location = "user_profile"
	LocAppData      Location = "appdata"
	LocDocuments    Location = "documents"
	LocDownloads    Location = "downloads"
	LocDesktop      Location = "desktop"
	LocPictures     Location = "pictures"
	LocVideos       Location = "videos"
	LocProgramFiles Location = "program_files"
	LocAllDrives    Location = "all_drives"
)

// AllLocations lists every place the model may name.
func AllLocations() []Location {
	return []Location{LocUserProfile, LocAppData, LocDocuments, LocDownloads,
		LocDesktop, LocPictures, LocVideos, LocProgramFiles, LocAllDrives}
}

// SizeUnit is the unit of a size filter.
type SizeUnit string

const (
	UnitMB SizeUnit = "MB"
	UnitGB SizeUnit = "GB"
)

// Intent is the validated result. Fields not relevant to the Kind are zero.
type Intent struct {
	Kind Kind `json:"intent"`
	// Query is the search term, not the user's whole sentence.
	Query string `json:"query,omitempty"`
	// Locations are the places to look, deduplicated and ordered.
	Locations []Location `json:"locations,omitempty"`
	// Extensions filters by file type, without the dot.
	Extensions []string `json:"extensions,omitempty"`
	Recursive  bool     `json:"recursive,omitempty"`
	// MinSize and SizeUnit express "larger than 2 GB".
	MinSize  float64  `json:"min_size,omitempty"`
	SizeUnit SizeUnit `json:"size_unit,omitempty"`
	// ModifiedWithinDays expresses "downloaded yesterday" or "last week".
	ModifiedWithinDays int `json:"modified_within_days,omitempty"`
	// Process names the target of a process intent.
	Process string `json:"process,omitempty"`
	// Reason explains an UNKNOWN, in the user's language.
	Reason string `json:"reason,omitempty"`

	// Warnings records what validation had to correct. They are shown under
	// "Show details" rather than hidden, because a silently repaired plan is
	// how a wrong plan survives.
	Warnings []string `json:"warnings,omitempty"`
}

// raw mirrors exactly what the schema permits. It is deliberately separate from
// Intent: this is untrusted input, and it is never used directly.
type raw struct {
	Intent             string   `json:"intent"`
	Query              string   `json:"query"`
	Locations          []string `json:"locations"`
	Extensions         []string `json:"extensions"`
	Recursive          bool     `json:"recursive"`
	MinSize            float64  `json:"min_size"`
	SizeUnit           string   `json:"size_unit"`
	ModifiedWithinDays int      `json:"modified_within_days"`
	Process            string   `json:"process"`
	Reason             string   `json:"reason"`
}

// Limits keep a plausible-looking reply from becoming an unreasonable action.
const (
	MaxQueryLength     = 120
	MaxExtensions      = 8
	MaxExtensionLength = 12
	MaxLocations       = 4
	MaxProcessLength   = 64
	MaxWithinDays      = 3650
	MaxReasonLength    = 240
)

// Parse decodes and validates a model reply.
//
// It never fails on a merely odd answer: an intent that cannot be repaired
// becomes UNKNOWN with a reason, which the panel can show honestly. Returning an
// error here would turn a confused model into a broken product.
func Parse(data []byte) (Intent, error) {
	var r raw
	if err := json.Unmarshal(data, &r); err != nil {
		return Intent{Kind: Unknown, Reason: "the reply was not readable"},
			fmt.Errorf("decode intent: %w", err)
	}
	return Validate(r), nil
}

// Validate turns a raw reply into an Intent, correcting what it can and
// recording every correction.
func Validate(r raw) Intent {
	out := Intent{Kind: Unknown}
	warn := func(format string, args ...any) {
		out.Warnings = append(out.Warnings, fmt.Sprintf(format, args...))
	}

	kind := Kind(strings.TrimSpace(r.Intent))
	if !validKind(kind) {
		return Intent{
			Kind:     Unknown,
			Reason:   "Vela did not recognise that as something it can do yet",
			Warnings: []string{fmt.Sprintf("unknown intent %q", r.Intent)},
		}
	}
	out.Kind = kind

	out.Query = clip(strings.TrimSpace(r.Query), MaxQueryLength)
	if len(strings.TrimSpace(r.Query)) > MaxQueryLength {
		warn("the search term was longer than %d characters and was shortened", MaxQueryLength)
	}

	out.Locations = normaliseLocations(r.Locations, warn)
	out.Extensions = normaliseExtensions(r.Extensions, warn)
	out.Recursive = r.Recursive

	out.MinSize, out.SizeUnit = normaliseSize(r.MinSize, r.SizeUnit, warn)

	switch {
	case r.ModifiedWithinDays < 0:
		warn("a negative time filter was ignored")
	case r.ModifiedWithinDays > MaxWithinDays:
		out.ModifiedWithinDays = MaxWithinDays
		warn("the time filter was capped at %d days", MaxWithinDays)
	default:
		out.ModifiedWithinDays = r.ModifiedWithinDays
	}

	out.Process = clip(sanitiseProcess(strings.TrimSpace(r.Process), warn), MaxProcessLength)
	out.Reason = clip(strings.TrimSpace(r.Reason), MaxReasonLength)

	out = clearIrrelevantFields(out)
	return requireFields(out)
}

// requireFields checks the parts each intent cannot do without. The schema
// cannot express "query is required only when the intent is SEARCH_FILES", so
// it is expressed here.
func requireFields(in Intent) Intent {
	warn := func(format string, args ...any) {
		in.Warnings = append(in.Warnings, fmt.Sprintf(format, args...))
	}
	switch in.Kind {
	case SearchFiles:
		if in.Query == "" && len(in.Extensions) == 0 && in.MinSize == 0 && in.ModifiedWithinDays == 0 {
			warn("a search was requested with nothing to search for")
			return Intent{Kind: Unknown,
				Reason:   "Vela could not tell what to search for",
				Warnings: in.Warnings}
		}
		if len(in.Locations) == 0 {
			// Somewhere has to be searched, and the user's own folders are the
			// only default that is both useful and safe.
			in.Locations = []Location{LocUserProfile}
			warn("no place to search was given; the user folder was assumed")
		}
	case OpenFolder:
		if in.Query == "" && len(in.Locations) == 0 {
			return Intent{Kind: Unknown,
				Reason:   "Vela could not tell which folder to open",
				Warnings: in.Warnings}
		}
	case LargestFolder:
		if len(in.Locations) == 0 {
			in.Locations = []Location{LocUserProfile}
			warn("no place was given; the user folder was assumed")
		}
	case InspectFile:
		if in.Query == "" {
			return Intent{Kind: Unknown,
				Reason:   "Vela could not tell which file to inspect",
				Warnings: in.Warnings}
		}
	case WebLookup, LaunchApp, CloseApp:
		if in.Query == "" {
			return Intent{Kind: Unknown,
				Reason:   "Vela could not tell what you meant",
				Warnings: in.Warnings}
		}
	case CreateFile, CreateFolder:
		if in.Query == "" {
			return Intent{Kind: Unknown,
				Reason:   "Vela could not tell what to name it",
				Warnings: in.Warnings}
		}
		if len(in.Locations) == 0 {
			// Creating something needs a place. The Desktop is where a person
			// who did not say expects to find it.
			in.Locations = []Location{LocDesktop}
			warn("no place was given; the Desktop was used")
		}
	}
	return in
}

func validKind(k Kind) bool {
	for _, known := range AllKinds() {
		if k == known {
			return true
		}
	}
	return false
}

// normaliseLocations deduplicates and bounds the places to look.
//
// The duplicate is not hypothetical: asked to find a Minecraft config, a real
// 14B reply named program_files twice. Searching a directory tree twice is
// wasted minutes on a large disk.
func normaliseLocations(in []string, warn func(string, ...any)) []Location {
	seen := map[Location]bool{}
	var out []Location
	dupes, unknown := 0, 0

	for _, s := range in {
		loc := Location(strings.ToLower(strings.TrimSpace(s)))
		if !validLocation(loc) {
			unknown++
			continue
		}
		if seen[loc] {
			dupes++
			continue
		}
		seen[loc] = true
		out = append(out, loc)
	}

	if dupes > 0 {
		warn("the same place was listed %d extra time(s) and was searched once", dupes)
	}
	if unknown > 0 {
		warn("%d unrecognised place(s) were ignored", unknown)
	}

	// all_drives makes every other entry redundant, and scanning every disk for
	// a request that named a folder is exactly the "do not blindly scan the
	// whole disk" case.
	if seen[LocAllDrives] && len(out) > 1 {
		warn("a whole-disk search was requested alongside specific folders; the folders were kept")
		filtered := out[:0]
		for _, loc := range out {
			if loc != LocAllDrives {
				filtered = append(filtered, loc)
			}
		}
		out = filtered
	}

	if len(out) > MaxLocations {
		warn("%d places were requested; the first %d were kept", len(out), MaxLocations)
		out = out[:MaxLocations]
	}
	return out
}

func validLocation(l Location) bool {
	for _, known := range AllLocations() {
		if l == known {
			return true
		}
	}
	return false
}

func normaliseExtensions(in []string, warn func(string, ...any)) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range in {
		ext := strings.ToLower(strings.TrimSpace(raw))
		ext = strings.TrimPrefix(ext, "*")
		ext = strings.TrimPrefix(ext, ".")
		if ext == "" || len(ext) > MaxExtensionLength {
			continue
		}
		// Anything that is not a bare extension is a path fragment or worse.
		if strings.ContainsAny(ext, `\/:*?"<>| `) {
			warn("an unusable file type %q was ignored", raw)
			continue
		}
		if seen[ext] {
			continue
		}
		seen[ext] = true
		out = append(out, ext)
		if len(out) == MaxExtensions {
			break
		}
	}
	return out
}

// sanitiseProcess strips anything that is not a plain executable name.
//
// A process field carrying a path or an argument list is either a confused
// model or an attempt to smuggle a command through, and neither should reach
// the executor.
func sanitiseProcess(name string, warn func(string, ...any)) string {
	if name == "" {
		return ""
	}
	if strings.ContainsAny(name, `\/:*?"<>|&;`) || strings.Contains(name, "..") {
		warn("an unusable process name was ignored")
		return ""
	}
	// A process name is a name. Anything with whitespace is a sentence the model
	// put in the wrong field: a real reply placed the user's entire request here
	// on a request that had nothing to do with processes.
	if strings.ContainsAny(name, " \t\r\n") {
		warn("a process name containing spaces was ignored")
		return ""
	}
	return name
}

func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.TrimSpace(s[:max])
}

// MaxSizeMB bounds a size filter at a terabyte. Nothing a user asks for on a
// desktop is larger, and a bigger number always means the model produced a unit
// it did not label.
const MaxSizeMB = 1024 * 1024

// normaliseSize repairs the size filter.
//
// Asked for "bigger than 2 gb", a real 14B reply returned min_size 2147483648
// with size_unit "MB": it had converted the value to bytes and then labelled it
// megabytes. The schema cannot catch that — a number is a number — so the
// magnitude is checked against the unit here.
func normaliseSize(value float64, unit string, warn func(string, ...any)) (float64, SizeUnit) {
	if value < 0 {
		warn("a negative size filter was ignored")
		return 0, ""
	}
	if value == 0 {
		return 0, ""
	}

	out := SizeUnit(strings.ToUpper(strings.TrimSpace(unit)))
	switch out {
	case UnitGB, UnitMB:
	default:
		out = UnitMB
		warn("an unrecognised size unit %q was read as MB", unit)
	}

	// A value this large in the stated unit is not a size a person asks for;
	// it is a byte count wearing the wrong label.
	if value > MaxSizeMB {
		const bytesPerMB = 1024 * 1024
		converted := value / bytesPerMB
		if out == UnitGB {
			converted = value / (1024 * bytesPerMB)
		}
		if converted > 0 && converted <= MaxSizeMB {
			warn("a size of %.0f was read as bytes and converted to %.1f %s", value, converted, out)
			return converted, out
		}
		warn("an implausible size filter was ignored")
		return 0, ""
	}
	return value, out
}

// clearIrrelevantFields zeroes everything the chosen intent does not use.
//
// The same reply that mislabelled the size also put the user's entire sentence
// into "process" — on a file search, where no process is involved. The schema
// requires every field to be present, so the model always fills them; deciding
// which ones actually mean anything is this layer's job.
// Warnings are appended to the returned value rather than through a closure:
// these helpers work on a copy, so a warning recorded elsewhere would be
// overwritten by the copy they return -- which is how the corrections this
// layer exists to surface were silently vanishing.
func clearIrrelevantFields(in Intent) Intent {
	uses := func(fields ...string) map[string]bool {
		m := make(map[string]bool, len(fields))
		for _, f := range fields {
			m[f] = true
		}
		return m
	}

	var allowed map[string]bool
	switch in.Kind {
	case SearchFiles:
		allowed = uses("query", "locations", "extensions", "recursive", "size", "days")
	case LargestFolder:
		allowed = uses("locations", "recursive", "size")
	case OpenFolder:
		allowed = uses("query", "locations")
	case InspectFile:
		allowed = uses("query", "locations")
	case ListProcesses:
		allowed = uses("process")
	case WebLookup, LaunchApp, CloseApp:
		allowed = uses("query")
	case CreateFile, CreateFolder:
		allowed = uses("query", "locations")
	case DiskUsage, InspectSystem, GetTime:
		allowed = uses()
	default: // Unknown keeps only its reason
		allowed = uses()
	}

	dropped := 0
	if !allowed["query"] && in.Query != "" {
		in.Query, dropped = "", dropped+1
	}
	if !allowed["locations"] && len(in.Locations) > 0 {
		in.Locations, dropped = nil, dropped+1
	}
	if !allowed["extensions"] && len(in.Extensions) > 0 {
		in.Extensions, dropped = nil, dropped+1
	}
	if !allowed["recursive"] {
		in.Recursive = false
	}
	if !allowed["size"] && in.MinSize > 0 {
		in.MinSize, in.SizeUnit, dropped = 0, "", dropped+1
	}
	if !allowed["days"] && in.ModifiedWithinDays > 0 {
		in.ModifiedWithinDays, dropped = 0, dropped+1
	}
	if !allowed["process"] && in.Process != "" {
		in.Process, dropped = "", dropped+1
	}

	if dropped > 0 {
		in.Warnings = append(in.Warnings,
			fmt.Sprintf("%d field(s) that do not apply to this action were discarded", dropped))
	}
	return in
}
