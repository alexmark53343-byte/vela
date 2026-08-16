package executor

import (
	"testing"
	"time"
)

// TestDateIsWrittenInTheUsersLanguage covers a complaint the user made in
// plain words: "mi risponde sempre in inglese". The title was translated, the
// date underneath it was not, which is arguably worse than not translating at
// all — it looks like an oversight because it was one.
func TestDateIsWrittenInTheUsersLanguage(t *testing.T) {
	when := time.Date(2026, time.August, 16, 23, 0, 0, 0, time.UTC) // a Sunday

	it := PhrasesFor("Italiano")
	got := it.FormatDate(when)
	if got != "domenica 16 agosto 2026" {
		t.Errorf("Italian date rendered as %q", got)
	}
	for _, label := range []string{it.LabelTime, it.LabelDate, it.LabelTimeZone} {
		if label == "" {
			t.Error("an Italian result row has no label at all")
		}
	}
	if it.LabelTimeZone == "Time zone" {
		t.Error("the time zone row is still labelled in English")
	}

	en := PhrasesFor("English")
	if got := en.FormatDate(when); got != "Sunday 16 August 2026" {
		t.Errorf("English date rendered as %q", got)
	}
}

// TestEveryLanguageHasEveryRowLabel stops a new phrase field from being added
// to English and quietly forgotten in Italian, which is how the last one
// happened.
func TestEveryLanguageHasEveryRowLabel(t *testing.T) {
	for _, lang := range []string{"English", "Italiano"} {
		p := PhrasesFor(lang)
		for name, value := range map[string]string{
			"LabelTime": p.LabelTime, "LabelDate": p.LabelDate,
			"LabelTimeZone": p.LabelTimeZone, "At": p.At,
			"TimeAndDate": p.TimeAndDate, "DiskSpace": p.DiskSpace,
		} {
			if value == "" {
				t.Errorf("%s: %s is empty", lang, name)
			}
		}
	}
}

// TestItalianWeekdaysAreSpeltCorrectly exists because they were not: an
// encoding mishap turned "lunedì" into mojibake, and the one test that touched
// dates happened to pick a Sunday and passed anyway.
func TestItalianWeekdaysAreSpeltCorrectly(t *testing.T) {
	it := PhrasesFor("Italiano")
	want := [7]string{"domenica", "lunedì", "martedì", "mercoledì",
		"giovedì", "venerdì", "sabato"}
	for i, w := range want {
		if it.Weekdays[i] != w {
			t.Errorf("weekday %d is %q, want %q", i, it.Weekdays[i], w)
		}
	}
	// A Monday, which is the day the earlier test never looked at.
	monday := time.Date(2026, time.August, 17, 9, 0, 0, 0, time.UTC)
	if got := it.FormatDate(monday); got != "lunedì 17 agosto 2026" {
		t.Errorf("Monday rendered as %q", got)
	}
}
