//go:build !windows

package locale

import (
	"os"
	"strings"
)

// System returns the user's locale tag on macOS and Linux, such as "it-IT".
//
// macOS sets LANG for terminal sessions and AppleLocale in its own defaults
// database. Only the environment is read here: reaching into the defaults
// database means shelling out to another program at startup, and a wrong
// language is a smaller failure than a slow one.
func System() string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			continue
		}
		// "it_IT.UTF-8" -> "it_IT"; the charset is not part of the language.
		if i := strings.IndexByte(v, '.'); i > 0 {
			v = v[:i]
		}
		if v == "C" || v == "POSIX" {
			continue
		}
		return v
	}
	return "en-US"
}
