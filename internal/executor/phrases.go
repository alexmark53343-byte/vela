package executor

import (
	"fmt"
	"time"
)

// Phrases are the result sentences the user reads. They live here rather than
// as literals at each call site so a second language is a table, not a hunt
// through the executor.
//
// Only text the user sees is translated. Log events, tool names and intent
// identifiers stay English: they are identifiers, and translating them would
// break the things that match on them.
type Phrases struct {
	FoundIt       string
	FoundN        string // %d
	NothingFound  string
	LookedThrough string // %d, %s
	Denied        string // %d
	MoreThanShown string
	RanOutOfTime  string
	TimeAndDate   string
	DiskSpace     string
	Running       string
	ThisPC        string
	LookedItUp    string
	LeftYourPC    string // %d
	ReadLive      string
	Offline       string
	WebOff        string
	CreatedFile   string
	CreatedFolder string
	Opened        string
	ConfirmCreate string // %s
	ConfirmOpen   string // %s
	Cancelled     string
	NotInstalled  string // %s
	NotRunning    string // %s
	Closed        string
	StillRunning  string // %d

	// LabelTime and friends are the row labels on a result. They were English
	// literals at the call site, which is how an Italian desktop ended up being
	// told "Time zone".
	LabelTime     string
	LabelDate     string
	LabelTimeZone string
	// At joins a time to a date: "23:00 on Sunday" / "23:00 di domenica".
	At string
	// Weekdays and Months are the calendar in the user's language. Go formats
	// dates in English and offers no way to ask for another, so the names are
	// carried here. Empty means "use Go's English".
	Weekdays [7]string
	Months   [12]string
}

// FormatDate writes a date the way this language writes one.
func (p Phrases) FormatDate(t time.Time) string {
	if p.Weekdays[0] == "" {
		return t.Format("Monday 2 January 2006")
	}
	return fmt.Sprintf("%s %d %s %d",
		p.Weekdays[int(t.Weekday())], t.Day(), p.Months[int(t.Month())-1], t.Year())
}

var phrasesEN = Phrases{
	FoundIt:       "Found it.",
	FoundN:        "Found %d matches.",
	NothingFound:  "Nothing matched.",
	LookedThrough: "Looked through %d items in %s.",
	Denied:        "%d folders could not be opened; Windows denied access.",
	MoreThanShown: "There were more matches than could be listed.",
	RanOutOfTime:  "The search ran out of time, so this may be incomplete.",
	TimeAndDate:   "Time and date",
	LabelTime:     "Time",
	LabelDate:     "Date",
	LabelTimeZone: "Time zone",
	At:            "on",
	DiskSpace:     "Disk space",
	Running:       "Running programs",
	ThisPC:        "This PC",
	LookedItUp:    "Looked it up",
	LeftYourPC:    "Answered from %d web page(s). This request left your PC.",
	ReadLive:      "Read live.",
	Offline:       "Internet access isn't available right now.",
	WebOff:        "Internet access is switched off. Turn it on in Settings to let Vela look things up.",
	CreatedFile:   "Created",
	CreatedFolder: "Folder created",
	Opened:        "Opened",
	ConfirmCreate: "Vela will create %s. Nothing has been written yet.",
	ConfirmOpen:   "Vela will open %s.",
	Cancelled:     "Cancelled. Nothing was changed.",
	NotInstalled:  "Vela could not find %s installed on this PC.",
	NotRunning:    "%s is not running.",
	Closed:        "Closed",
	StillRunning:  "%d window(s) refused to close, probably with unsaved work.",
}

var phrasesIT = Phrases{
	FoundIt:       "Trovato.",
	FoundN:        "Trovati %d risultati.",
	NothingFound:  "Nessun risultato.",
	LookedThrough: "Esaminati %d elementi in %s.",
	Denied:        "%d cartelle non si sono potute aprire: Windows ha negato l'accesso.",
	MoreThanShown: "C'erano più risultati di quelli elencabili.",
	RanOutOfTime:  "La ricerca è scaduta, quindi potrebbe essere incompleta.",
	TimeAndDate:   "Ora e data",
	LabelTime:     "Ora",
	LabelDate:     "Data",
	LabelTimeZone: "Fuso orario",
	At:            "di",
	Weekdays: [7]string{"domenica", "lunedì", "martedì", "mercoledì",
		"giovedì", "venerdì", "sabato"},
	Months: [12]string{"gennaio", "febbraio", "marzo", "aprile", "maggio",
		"giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"},
	DiskSpace:     "Spazio su disco",
	Running:       "Programmi in esecuzione",
	ThisPC:        "Questo PC",
	LookedItUp:    "Cercato online",
	LeftYourPC:    "Risposta da %d pagina/e web. Questa richiesta è uscita dal tuo PC.",
	ReadLive:      "Letto in tempo reale.",
	Offline:       "L'accesso a internet non è disponibile in questo momento.",
	WebOff:        "L'accesso a internet è disattivato. Attivalo nelle Impostazioni per far cercare Vela.",
	CreatedFile:   "Creato",
	CreatedFolder: "Cartella creata",
	Opened:        "Aperto",
	ConfirmCreate: "Vela creerà %s. Non è stato ancora scritto niente.",
	ConfirmOpen:   "Vela aprirà %s.",
	Cancelled:     "Annullato. Non è stato modificato niente.",
	NotInstalled:  "Vela non ha trovato %s installato su questo PC.",
	NotRunning:    "%s non è in esecuzione.",
	Closed:        "Chiuso",
	StillRunning:  "%d finestra/e hanno rifiutato di chiudersi, probabilmente con lavoro non salvato.",
}

// PhrasesFor returns the table for a language name, falling back to English.
func PhrasesFor(language string) Phrases {
	if language == "Italiano" {
		return phrasesIT
	}
	return phrasesEN
}
