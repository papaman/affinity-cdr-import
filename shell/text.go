package shell

import (
	"fmt"
	"strings"
)

// Text holds every sentence of the interface. To add a language, fill another Text and add it
// to texts; the test checks that nothing is missing and that the %s and %d match the English.
type Text struct {
	FileType       string
	AppDescription string

	WindowHead, WindowInstalled, WindowDefault, WindowNotInstalled string
	BtnConvert, BtnInstall, BtnRepair, BtnDefault, BtnRemove       string
	ShowNotes                                                      string
	Choose, FilterCDR, FilterAll                                   string

	Converting, ConvertingN, Opening string // name; number, count, name
	Cancel, Close                    string

	ErrorHead, ErrorsHead   string // count
	NotCDR                  string
	NoAccess, NotFound      string
	DiskFull                string
	Details, HideDetails    string
	NotesHead               string
	NotesAlso               string
	More                    string // count
	DontShow                string
	BtnShowAll, BtnKeepPage string
	NoAffinityHead          string
	NoAffinityViewer        string // path
	NoAffinityFolder        string // path

	InstalledHead, Installed11, Installed10 string
	OpenSettings                            string
	RemoveHead, RemoveText, BtnRemoveYes    string
	RemovedHead, RemovedText                string
	RepairedHead, RepairedText              string
	InstallFailed, RemoveFailed             string
	BadArgs                                 string
}

var texts = map[string]*Text{"en": &english, "el": &greek}

// language chooses by an explicit code or by the Windows language number (LANGID).
func language(code string, langID uint16) *Text {
	if t := texts[strings.ToLower(code)]; t != nil {
		return t
	}
	if code == "" && langID&0x3ff == 0x08 {
		return &greek
	}
	return &english
}

var english = Text{
	FileType:       "CorelDRAW drawing",
	AppDescription: "Opens CorelDRAW drawings in Affinity",

	WindowHead:         "Open CorelDRAW files in Affinity",
	WindowInstalled:    "CDR to Affinity is installed. To open a drawing, right-click it and choose Open with > CDR to Affinity.",
	WindowDefault:      "CDR to Affinity is installed. Double-click a CDR file to open it in Affinity.",
	WindowNotInstalled: "You can also drop CDR files on this program. Your CDR files are never changed.",
	BtnConvert:         "Open a CDR file\nConvert a drawing and open it in Affinity",
	BtnInstall:         "Install\nAdd CDR to Affinity to the Open with menu, for you only",
	BtnRepair:          "Install again\nRepair or update the installed program",
	BtnDefault:         "Use for double-click\nChoose CDR to Affinity as the default for CDR files",
	BtnRemove:          "Remove\nTake CDR to Affinity off this computer",
	ShowNotes:          "Tell me when something could not be converted exactly",
	Choose:             "Choose CDR files",
	FilterCDR:          "CorelDRAW files (*.cdr)",
	FilterAll:          "All files",

	Converting:  "Converting %s",
	ConvertingN: "Converting %d of %d: %s",
	Opening:     "Opening %s in Affinity",
	Cancel:      "Cancel",
	Close:       "Close",

	ErrorHead:        "This file could not be opened",
	ErrorsHead:       "%d files could not be opened",
	NotCDR:           "This is not a CDR file.",
	NoAccess:         "Windows did not allow access to the file.",
	NotFound:         "The file was not found.",
	DiskFull:         "The disk is full.",
	Details:          "Show details",
	HideDetails:      "Hide details",
	NotesHead:        "Opened, but some things may look different",
	NotesAlso:        "Notes on the files that did open:",
	More:             "... and %d more",
	DontShow:         "Don't show this again",
	BtnShowAll:       "Artwork outside the page: hidden\nClick to make the page large enough to show everything",
	BtnKeepPage:      "Artwork outside the page: shown\nClick to keep CorelDRAW's page size instead",
	NoAffinityHead:   "Affinity was not found",
	NoAffinityViewer: "The drawing was converted and opened in your PDF program instead. The PDF is here:\n%s",
	NoAffinityFolder: "The drawing was converted. Open this PDF in Affinity:\n%s",

	InstalledHead: "Installed. One step is left.",
	Installed11:   "Only you can choose what double-click does:\n\n1. Click the button below.\n2. In Windows Settings, click .cdr.\n3. Choose CDR to Affinity and click Set default.\n\nWithout this step, you can still right-click a CDR file and choose Open with > CDR to Affinity.",
	Installed10:   "Only you can choose what double-click does:\n\n1. Right-click any CDR file and choose Open with > Choose another app.\n2. Choose CDR to Affinity.\n3. Tick \"Always use this app\" and click OK.\n\nYou can also do it in Windows Settings, under \"Set defaults by app\".",
	OpenSettings:  "Open Windows Settings",
	RemoveHead:    "Remove CDR to Affinity?",
	RemoveText:    "This also deletes the PDF files it made. Your CDR files, and anything you saved yourself, stay.",
	BtnRemoveYes:  "Remove",
	RemovedHead:   "CDR to Affinity was removed",
	RemovedText:   "If you no longer need it, you can delete this program file too:\n%s",
	RepairedHead:  "CDR to Affinity was repaired",
	RepairedText:  "The installed program had been moved or changed. It works again now.",
	InstallFailed: "CDR to Affinity could not be installed",
	RemoveFailed:  "CDR to Affinity could not be removed completely",
	BadArgs:       "The command was not understood",
}

var greek = Text{
	FileType:       "Σχέδιο CorelDRAW",
	AppDescription: "Ανοίγει σχέδια CorelDRAW στο Affinity",

	WindowHead:         "Άνοιγμα αρχείων CorelDRAW στο Affinity",
	WindowInstalled:    "Το CDR to Affinity είναι εγκατεστημένο. Για να ανοίξετε ένα σχέδιο, κάντε δεξί κλικ και επιλέξτε Άνοιγμα με > CDR to Affinity.",
	WindowDefault:      "Το CDR to Affinity είναι εγκατεστημένο. Κάντε διπλό κλικ σε ένα αρχείο CDR για να ανοίξει στο Affinity.",
	WindowNotInstalled: "Μπορείτε επίσης να σύρετε αρχεία CDR επάνω στο πρόγραμμα. Τα αρχεία CDR δεν αλλάζουν ποτέ.",
	BtnConvert:         "Άνοιγμα αρχείου CDR\nΜετατροπή ενός σχεδίου και άνοιγμα στο Affinity",
	BtnInstall:         "Εγκατάσταση\nΠροσθήκη στο μενού «Άνοιγμα με», μόνο για εσάς",
	BtnRepair:          "Εγκατάσταση ξανά\nΕπιδιόρθωση ή ενημέρωση του προγράμματος",
	BtnDefault:         "Χρήση με διπλό κλικ\nΕπιλογή του CDR to Affinity ως προεπιλογή για αρχεία CDR",
	BtnRemove:          "Κατάργηση\nΑφαίρεση του CDR to Affinity από τον υπολογιστή",
	ShowNotes:          "Να ενημερώνομαι όταν κάτι δεν μετατράπηκε με ακρίβεια",
	Choose:             "Επιλογή αρχείων CDR",
	FilterCDR:          "Αρχεία CorelDRAW (*.cdr)",
	FilterAll:          "Όλα τα αρχεία",

	Converting:  "Μετατροπή: %s",
	ConvertingN: "Μετατροπή %d από %d: %s",
	Opening:     "Άνοιγμα στο Affinity: %s",
	Cancel:      "Άκυρο",
	Close:       "Κλείσιμο",

	ErrorHead:        "Δεν ήταν δυνατό το άνοιγμα του αρχείου",
	ErrorsHead:       "Δεν ήταν δυνατό το άνοιγμα %d αρχείων",
	NotCDR:           "Αυτό δεν είναι αρχείο CDR.",
	NoAccess:         "Τα Windows δεν επέτρεψαν την πρόσβαση στο αρχείο.",
	NotFound:         "Το αρχείο δεν βρέθηκε.",
	DiskFull:         "Ο δίσκος είναι γεμάτος.",
	Details:          "Εμφάνιση λεπτομερειών",
	HideDetails:      "Απόκρυψη λεπτομερειών",
	NotesHead:        "Το αρχείο άνοιξε, αλλά κάποια στοιχεία ίσως διαφέρουν",
	NotesAlso:        "Σημειώσεις για τα αρχεία που άνοιξαν:",
	More:             "... και άλλα %d",
	DontShow:         "Να μην εμφανιστεί ξανά",
	BtnShowAll:       "Αντικείμενα εκτός σελίδας: κρυφά\nΚλικ για να μεγαλώνει η σελίδα ώστε να φαίνονται όλα",
	BtnKeepPage:      "Αντικείμενα εκτός σελίδας: εμφανή\nΚλικ για να διατηρείται το μέγεθος σελίδας του CorelDRAW",
	NoAffinityHead:   "Το Affinity δεν βρέθηκε",
	NoAffinityViewer: "Το σχέδιο μετατράπηκε και άνοιξε στο πρόγραμμα PDF που χρησιμοποιείτε. Το PDF βρίσκεται εδώ:\n%s",
	NoAffinityFolder: "Το σχέδιο μετατράπηκε. Ανοίξτε αυτό το PDF στο Affinity:\n%s",

	InstalledHead: "Η εγκατάσταση έγινε. Μένει ένα βήμα.",
	Installed11:   "Μόνο εσείς μπορείτε να επιλέξετε τι κάνει το διπλό κλικ:\n\n1. Πατήστε το παρακάτω κουμπί.\n2. Στις Ρυθμίσεις των Windows, πατήστε .cdr.\n3. Επιλέξτε CDR to Affinity και ορίστε το ως προεπιλογή.\n\nΧωρίς αυτό το βήμα, μπορείτε να κάνετε δεξί κλικ σε ένα αρχείο CDR και να επιλέξετε Άνοιγμα με > CDR to Affinity.",
	Installed10:   "Μόνο εσείς μπορείτε να επιλέξετε τι κάνει το διπλό κλικ:\n\n1. Κάντε δεξί κλικ σε ένα αρχείο CDR και επιλέξτε Άνοιγμα με > Επιλογή άλλης εφαρμογής.\n2. Επιλέξτε CDR to Affinity.\n3. Τσεκάρετε να χρησιμοποιείται πάντα αυτή η εφαρμογή και πατήστε OK.\n\nΓίνεται και από τις Ρυθμίσεις των Windows, στις προεπιλεγμένες εφαρμογές.",
	OpenSettings:  "Άνοιγμα Ρυθμίσεων Windows",
	RemoveHead:    "Κατάργηση του CDR to Affinity;",
	RemoveText:    "Θα διαγραφούν και τα αρχεία PDF που δημιούργησε. Τα αρχεία CDR και όσα αποθηκεύσατε εσείς θα μείνουν.",
	BtnRemoveYes:  "Κατάργηση",
	RemovedHead:   "Το CDR to Affinity καταργήθηκε",
	RemovedText:   "Αν δεν το χρειάζεστε πια, μπορείτε να διαγράψετε και αυτό το αρχείο προγράμματος:\n%s",
	RepairedHead:  "Το CDR to Affinity επιδιορθώθηκε",
	RepairedText:  "Το εγκατεστημένο πρόγραμμα είχε μετακινηθεί ή αλλάξει. Τώρα λειτουργεί ξανά.",
	InstallFailed: "Δεν ήταν δυνατή η εγκατάσταση του CDR to Affinity",
	RemoveFailed:  "Το CDR to Affinity δεν καταργήθηκε πλήρως",
	BadArgs:       "Η εντολή δεν αναγνωρίστηκε",
}

// bullets makes a short list; the full list goes to the details.
func bullets(t *Text, items []string, max int) string {
	var b strings.Builder
	for i, s := range items {
		if i == max && len(items) > max {
			fmt.Fprintf(&b, t.More, len(items)-max)
			break
		}
		if r := []rune(s); len(r) > 220 {
			s = string(r[:220]) + "..."
		}
		b.WriteString("• " + s + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
