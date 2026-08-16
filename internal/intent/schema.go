package intent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Schema is the JSON schema the runtime compiles into a grammar.
//
// additionalProperties stays false so the model cannot invent fields. What did
// change is the required list: it was every field, which forced the model to
// emit all ten on every request -- roughly ninety tokens where forty would do.
// At the nine tokens a second this machine manages, that padding was five
// seconds of every answer, spent writing empty strings.
//
// Only the three fields every intent needs are required now. The rest are
// optional and simply absent when they do not apply, which is also closer to
// what they mean.
func Schema() json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["intent","query","locations"],
  "properties": {
    "intent": {"type": "string", "enum": [%s]},
    "query": {"type": "string", "maxLength": %d},
    "locations": {"type": "array", "maxItems": %d,
                  "items": {"type": "string", "enum": [%s]}},
    "extensions": {"type": "array", "maxItems": %d,
                   "items": {"type": "string", "maxLength": %d}},
    "recursive": {"type": "boolean"},
    "min_size": {"type": "number", "minimum": 0},
    "size_unit": {"type": "string", "enum": ["MB","GB",""]},
    "modified_within_days": {"type": "integer", "minimum": 0, "maximum": %d},
    "process": {"type": "string", "maxLength": %d},
    "reason": {"type": "string", "maxLength": %d}
  }
}`,
		quotedKinds(), MaxQueryLength, MaxLocations, quotedLocations(),
		MaxExtensions, MaxExtensionLength, MaxWithinDays,
		MaxProcessLength, MaxReasonLength))
}

func quotedKinds() string {
	parts := make([]string, 0, len(AllKinds()))
	for _, k := range AllKinds() {
		parts = append(parts, `"`+string(k)+`"`)
	}
	return strings.Join(parts, ",")
}

func quotedLocations() string {
	parts := make([]string, 0, len(AllLocations()))
	for _, l := range AllLocations() {
		parts = append(parts, `"`+string(l)+`"`)
	}
	return strings.Join(parts, ",")
}

// SystemPrompt instructs the model.
//
// Deliberately compact. An earlier version grew rule by rule until a 14B began
// answering UNKNOWN to a request quoted verbatim in its own examples -- "che
// versione di minecraft siamo arrivati". The same model answered correctly from
// a prompt a quarter the length, so prompt size is a correctness property here
// and not only a latency one. TestPromptStaysShort holds the line.
//
// It stays blunt about two things: extract the search phrase rather than
// echoing the sentence, and offer UNKNOWN as an honest way out. A model with no
// way to say "I do not know" will always invent something instead.
const SystemPrompt = `Convert the user's request into one structured action. JSON only.

Pick the intent first:
- SEARCH_FILES  find something on this PC
- OPEN_FOLDER   open a folder
- INSPECT_FILE  details of one file
- GET_DISK_USAGE free and used disk space
- FIND_LARGE_ITEMS what is taking up space
- LIST_PROCESSES what is running
- INSPECT_SYSTEM processor, memory, graphics
- GET_TIME      the time or the date
- CREATE_FILE   make a file. query = name, locations = where
- CREATE_FOLDER make a folder. query = name, locations = where
- LAUNCH_APP    open a program. query = name
- WEB_LOOKUP    a question needing current info from the internet
- UNKNOWN       only when none of the above fits

Examples:
"where is my minecraft config" -> SEARCH_FILES, query "minecraft config", locations ["appdata"]
"mi cerchi il mio volo a parigi?" -> SEARCH_FILES, query "volo parigi"
"how much space is left" -> GET_DISK_USAGE
"che ore sono" -> GET_TIME
"crea un file note.txt sul desktop" -> CREATE_FILE, query "note.txt", locations ["desktop"]
"apri spotify" -> LAUNCH_APP, query "spotify"
"che versione di minecraft siamo arrivati" -> WEB_LOOKUP, query "latest Minecraft version"

Rules:
- "query" is the phrase alone, never the whole sentence. For WEB_LOOKUP write
  it in English whatever language the user used.
- "locations" holds the fewest places, never repeated. Prefer "user_profile"
  for anything called "my"; "all_drives" only for the whole computer.
- Omit fields that do not apply. Do not invent values.
- "reason" only for UNKNOWN.`

// SystemPromptFor returns the instructions with the reply language named.
//
// Only free text is affected: the intent, the locations and the rest are fixed
// enumerations and stay in English, because they are identifiers rather than
// prose. The one thing the user reads directly -- the explanation when Vela does
// not understand -- comes back in their own language.
func SystemPromptFor(language string) string {
	if language == "" || language == "English" {
		return SystemPrompt
	}
	return SystemPrompt + "\n\nWrite the \"reason\" field in " + language +
		", the language the user is using. Field names and enum values stay" +
		" exactly as specified."
}

// UserPrompt wraps the request so the model cannot mistake it for instructions.
//
// Whatever the user typed is data. Fencing it and naming it as a request is the
// cheap half of prompt-injection defence; the expensive half is that the reply
// is validated and the executor only accepts an allowlisted action anyway.
func UserPrompt(request string) string {
	request = strings.ReplaceAll(request, "\x00", "")
	return "Request:\n<<<\n" + request + "\n>>>"
}
