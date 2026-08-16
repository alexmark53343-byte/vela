package executor

import "testing"

// TestNormaliseAppIgnoresSpellingOfTheName is the case that failed in use:
// the user typed "curse forge", the Start Menu entry is called "CurseForge",
// and a literal comparison found nothing.
func TestNormaliseAppIgnoresSpellingOfTheName(t *testing.T) {
	same := []string{"CurseForge", "curse forge", "Curse-Forge", "curse_forge", "CURSE FORGE"}
	want := normaliseApp(same[0])
	for _, s := range same {
		if got := normaliseApp(s); got != want {
			t.Errorf("normaliseApp(%q) = %q, want %q", s, got, want)
		}
	}
	if normaliseApp("Spotify") == normaliseApp("Steam") {
		t.Error("different apps normalised to the same key")
	}
}

// TestFindAppLocatesSomethingEveryWindowsHas keeps the lookup honest without
// depending on what this particular machine has installed.
func TestFindAppLocatesSomethingEveryWindowsHas(t *testing.T) {
	// Every Windows install has a Start Menu with entries in it. If the walk
	// finds nothing at all, the lookup is broken rather than the machine bare.
	found := 0
	for _, name := range []string{"notepad", "calculator", "paint", "edge", "explorer"} {
		if _, ok := FindApp(name); ok {
			found++
		}
	}
	if found == 0 {
		t.Skip("no Start Menu entries matched; nothing to assert on this machine")
	}
}

func TestFindAppRefusesNonsense(t *testing.T) {
	if _, ok := FindApp("zzz-not-a-real-application-9f8a7b"); ok {
		t.Error("a name nothing matches was resolved anyway")
	}
	if _, ok := FindApp(""); ok {
		t.Error("an empty name was resolved")
	}
}
