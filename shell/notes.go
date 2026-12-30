package shell

import (
	"regexp"
	"strings"
	"sync"
)

// The reader and the writer give their notes and errors in English. This table translates them for
// the windows and the report. %s stands for a name, a number or an error; the first line that fits
// is used, so a special line stands before a general one. TestNotes finds what is missing here.

type noteText struct{ en, tr string }

var noteTables = map[*Text][]noteText{&greek: greekNotes}

// noteTimes is what the reader adds to a note that came up more than once.
var noteTimes = regexp.MustCompile(`^(?s:(.*)) \((\d+) times\)$`)

var noteTimesText = map[*Text]string{&greek: " (%s φορές)"}

var greekNotes = []noteText{
	// text outlines
	{"The outline of a text does not overprint here.", "Το περίγραμμα ενός κειμένου δεν επιτυπώνεται εδώ."},
	{"A text object has an outline, but its letters have none; please check it.", "Ένα κείμενο έχει περίγραμμα, αλλά τα γράμματά του δεν έχουν. Ελέγξτε το."},
	{"A text with its outline behind the letters is split into two texts: the outline and the letters.", "Ένα κείμενο με το περίγραμμα πίσω από τα γράμματα χωρίστηκε σε δύο κείμενα: το περίγραμμα και τα γράμματα."},
	{"The fill colour of a text could not be read; black is used.", "Το χρώμα γεμίσματος ενός κειμένου δεν διαβάστηκε. Χρησιμοποιείται μαύρο."},
	{"The outline of a text could not be read and may be missing.", "Το περίγραμμα ενός κειμένου δεν διαβάστηκε και ίσως λείπει."},
	{"A dashed outline of a text is drawn as a solid line.", "Ένα διακεκομμένο περίγραμμα κειμένου σχεδιάστηκε ως συνεχής γραμμή."},
	{"The outline of a text has a slanted pen in CorelDRAW; here its width is even.", "Το περίγραμμα ενός κειμένου έχει πλάγια πένα στο CorelDRAW. Εδώ το πάχος του είναι ομοιόμορφο."},
	{"The outline colour of a text could not be read; black is used.", "Το χρώμα περιγράμματος ενός κειμένου δεν διαβάστηκε. Χρησιμοποιείται μαύρο."},
	{"A text has an outline of an unknown kind; please check it.", "Ένα κείμενο έχει περίγραμμα άγνωστου τύπου. Ελέγξτε το."},
	{"Some outlines of a text lie behind the letters in CorelDRAW; here they are in front.", "Κάποια περιγράμματα ενός κειμένου βρίσκονται πίσω από τα γράμματα στο CorelDRAW. Εδώ βρίσκονται μπροστά."},
	{"The outline of a text lies inside or outside the letters in CorelDRAW; here it is centred.", "Το περίγραμμα ενός κειμένου βρίσκεται μέσα ή έξω από τα γράμματα στο CorelDRAW. Εδώ είναι στο κέντρο της άκρης τους."},
	// the file
	{"The file is damaged: a part of the drawing is missing.", "Το αρχείο είναι κατεστραμμένο: λείπει ένα μέρος του σχεδίου."},
	{"The file is damaged: a part of the drawing may be missing or wrong.", "Το αρχείο είναι κατεστραμμένο: ένα μέρος του σχεδίου μπορεί να λείπει ή να είναι λάθος."},
	{"The file is damaged: a colour, outline or setting could not be read.", "Το αρχείο είναι κατεστραμμένο: δεν διαβάστηκε κάποιο χρώμα, περίγραμμα ή ρύθμιση."},
	{"The file is damaged: a picture could not be read.", "Το αρχείο είναι κατεστραμμένο: δεν διαβάστηκε μια εικόνα."},
	{"There are %s more kinds of problems; the file is probably damaged.", "Υπάρχουν και άλλα είδη προβλημάτων (%s). Το αρχείο μάλλον είναι κατεστραμμένο."},
	{"The version of the file could not be read.", "Δεν διαβάστηκε η έκδοση του αρχείου."},
	{"This file was saved by CorelDRAW %s. It is older than version 2024; please check the result carefully, or save it as version 2024.", "Το αρχείο αποθηκεύτηκε από το CorelDRAW %s, που είναι παλαιότερο από την έκδοση 2024. Ελέγξτε προσεκτικά το αποτέλεσμα ή αποθηκεύστε το ως έκδοση 2024."},
	{"This file was saved by a newer CorelDRAW than this program knows (%s); please check the result carefully.", "Το αρχείο αποθηκεύτηκε από νεότερο CorelDRAW, που αυτό το πρόγραμμα δεν γνωρίζει (%s). Ελέγξτε προσεκτικά το αποτέλεσμα."},
	{"This file was saved by CorelDRAW %s. Files of this version have not been tested with real drawings yet; please compare the result with the original.", "Το αρχείο αποθηκεύτηκε από το CorelDRAW %s. Αυτή η έκδοση δεν έχει δοκιμαστεί ακόμη με πραγματικά σχέδια. Συγκρίνετε το αποτέλεσμα με το πρωτότυπο."},
	{"The file has data of a newer CorelDRAW that this program does not know (%s); it was left out.", "Το αρχείο έχει δεδομένα νεότερου CorelDRAW που αυτό το πρόγραμμα δεν γνωρίζει (%s). Παραλείφθηκαν."},
	{"Please check these with care, they may be wrong: %s.", "Ελέγξτε προσεκτικά τα εξής, γιατί μπορεί να είναι λάθος: %s."},
	{"The file contains symbols; check that they are all there.", "Το αρχείο περιέχει σύμβολα (Symbols). Ελέγξτε ότι υπάρχουν όλα."},
	{"The page size could not be read; A4 is used.", "Δεν διαβάστηκε το μέγεθος της σελίδας. Χρησιμοποιείται A4."},

	// objects
	{"Objects on a master layer could not be placed on the pages and are missing.", "Τα αντικείμενα ενός κύριου επιπέδου (Master Layer) δεν τοποθετήθηκαν στις σελίδες και λείπουν."},
	{"Some objects lie in a part of the file that this program does not know; they are missing.", "Ορισμένα αντικείμενα βρίσκονται σε μέρος του αρχείου που αυτό το πρόγραμμα δεν γνωρίζει. Λείπουν από το αποτέλεσμα."},
	{"Groups are nested too deep; some objects are missing.", "Υπάρχουν πάρα πολλές ομάδες η μία μέσα στην άλλη. Ορισμένα αντικείμενα λείπουν."},
	{"An object is damaged and is missing.", "Ένα αντικείμενο είναι κατεστραμμένο και λείπει."},
	{"The position or size of an object is impossible; the object is missing.", "Η θέση ή το μέγεθος ενός αντικειμένου είναι αδύνατο να ισχύει. Το αντικείμενο λείπει."},
	{"The data of an object could not be read; the object is missing or incomplete.", "Δεν διαβάστηκαν τα δεδομένα ενός αντικειμένου. Το αντικείμενο λείπει ή δεν είναι πλήρες."},
	{"An object has settings this program does not know (%s); please check it.", "Ένα αντικείμενο έχει ρυθμίσεις που αυτό το πρόγραμμα δεν γνωρίζει (%s). Ελέγξτε το."},
	{"An embedded (OLE) object is not converted.", "Ένα ενσωματωμένο αντικείμενο (OLE) δεν μετατρέπεται."},
	{"A mesh fill object is not converted.", "Ένα αντικείμενο με γέμισμα πλέγματος (Mesh Fill) δεν μετατρέπεται."},
	{"An object of an unknown kind (%s) is not converted.", "Ένα αντικείμενο άγνωστου είδους (%s) δεν μετατρέπεται."},
	{"Linked effects (blend, contour, shadow or extrude) may be missing or incomplete.", "Τα συνδεδεμένα εφέ (Blend, Contour, Drop Shadow ή Extrude) μπορεί να λείπουν ή να μην είναι πλήρη."},
	{"A distortion, envelope or perspective of an object is not converted.", "Η παραμόρφωση ενός αντικειμένου (Distort, Envelope ή Perspective) δεν μετατρέπεται."},

	// outlines and fills
	{"The fill of an object is not in the file; the object has no fill.", "Το γέμισμα ενός αντικειμένου δεν υπάρχει στο αρχείο. Το αντικείμενο έμεινε χωρίς γέμισμα."},
	{"The outline of an object is not in the file; the object has no outline.", "Το περίγραμμα ενός αντικειμένου δεν υπάρχει στο αρχείο. Το αντικείμενο έμεινε χωρίς περίγραμμα."},
	{"An outline could not be read exactly; please check its width and colour.", "Ένα περίγραμμα δεν διαβάστηκε με ακρίβεια. Ελέγξτε το πάχος και το χρώμα του."},
	{"An arrow head could not be read.", "Δεν διαβάστηκε η αιχμή ενός βέλους."},
	{"An outline that lies only inside or outside of its shape is centred on the edge instead.", "Ένα περίγραμμα που βρίσκεται μόνο μέσα ή μόνο έξω από το σχήμα του τοποθετείται στο κέντρο της ακμής."},
	{"A fill could not be read exactly; please check its colour.", "Ένα γέμισμα δεν διαβάστηκε με ακρίβεια. Ελέγξτε το χρώμα του."},
	{"A pattern fill is converted; please check its position.", "Ένα γέμισμα με μοτίβο μετατράπηκε. Ελέγξτε τη θέση του."},
	{"A two-colour pattern fill is converted to a plain colour.", "Ένα γέμισμα με δίχρωμο μοτίβο μετατράπηκε σε απλό χρώμα."},
	{"A pattern fill is converted to a plain colour.", "Ένα γέμισμα με μοτίβο μετατράπηκε σε απλό χρώμα."},
	{"An elliptical gradient is converted to a circular one.", "Μια ελλειπτική διαβάθμιση μετατράπηκε σε κυκλική."},
	{"A gradient that repeats is converted to one that runs once.", "Μια διαβάθμιση που επαναλαμβάνεται μετατράπηκε ώστε να εμφανίζεται μία φορά."},
	{"A mesh fill is not converted.", "Ένα γέμισμα πλέγματος (Mesh Fill) δεν μετατρέπεται."},

	// PowerClips
	{"A PowerClip is converted to a clipped group; please check it.", "Ένα PowerClip μετατράπηκε σε ομάδα με μάσκα αποκοπής. Ελέγξτε το."},
	{"The contents of a PowerClip were not found; the frame is empty.", "Δεν βρέθηκε το περιεχόμενο ενός PowerClip. Το πλαίσιο είναι κενό."},
	{"A PowerClip contains itself; the inner frame is empty.", "Ένα PowerClip περιέχει τον εαυτό του. Το εσωτερικό πλαίσιο είναι κενό."},
	{"Several PowerClips use the same contents; they are shown in one of them only.", "Πολλά PowerClip χρησιμοποιούν το ίδιο περιεχόμενο. Εμφανίζεται μόνο σε ένα από αυτά."},
	{"The contents of a PowerClip could not be cropped and are shown whole; please check them.", "Το περιεχόμενο ενός PowerClip δεν μπόρεσε να περικοπεί και εμφανίζεται ολόκληρο. Ελέγξτε το."},
	{"The contents of a PowerClip lie outside of its frame and are shown whole; please check them.", "Το περιεχόμενο ενός PowerClip βρίσκεται έξω από το πλαίσιό του και εμφανίζεται ολόκληρο. Ελέγξτε το."},
	{"PowerClips are nested too deep; some contents may be missing or not cropped.", "Υπάρχουν πάρα πολλά PowerClip το ένα μέσα στο άλλο. Μέρος του περιεχομένου μπορεί να λείπει ή να μην έχει περικοπεί."},
	{"Several groups have the same number as the contents of a PowerClip; please check it.", "Πολλές ομάδες έχουν τον ίδιο αριθμό με το περιεχόμενο ενός PowerClip. Ελέγξτε το."},
	{"A PowerClip could not be read; its contents are not cropped.", "Ένα PowerClip δεν διαβάστηκε. Το περιεχόμενό του δεν έχει περικοπεί."},
	{"The frame of a PowerClip is empty. What is inside cannot be seen and was left out.", "Το πλαίσιο ενός PowerClip είναι κενό. Το περιεχόμενό του δεν φαίνεται και παραλείφθηκε."},

	// transparency
	{"The transparency of an object could not be read; it is drawn opaque.", "Δεν διαβάστηκε η διαφάνεια ενός αντικειμένου. Σχεδιάζεται αδιαφανές."},
	{"An object has a gradient transparency; please check it.", "Ένα αντικείμενο έχει διαβαθμισμένη διαφάνεια. Ελέγξτε το."},
	{"A gradient or pattern transparency is converted to an even one; please check it.", "Μια διαφάνεια με διαβάθμιση ή μοτίβο μετατράπηκε σε ομοιόμορφη. Ελέγξτε την."},
	{"A gradient or pattern transparency is not converted; the object is drawn opaque.", "Μια διαφάνεια με διαβάθμιση ή μοτίβο δεν μετατρέπεται. Το αντικείμενο σχεδιάζεται αδιαφανές."},
	{"A transparency is set for only the fill or only the outline; please check it.", "Μια διαφάνεια ισχύει μόνο για το γέμισμα ή μόνο για το περίγραμμα. Ελέγξτε την."},
	{"The merge mode %s does not exist in PDF; Normal is used.", "Η λειτουργία συγχώνευσης (Merge Mode) %s δεν υπάρχει στο PDF. Χρησιμοποιείται η Normal."},
	{"A lens effect is not converted; the object is drawn without it.", "Ένα εφέ φακού (Lens) δεν μετατρέπεται. Το αντικείμενο σχεδιάζεται χωρίς αυτό."},
	{"A gradient transparency is used for the fill only, not for the outline.", "Μια διαβαθμισμένη διαφάνεια εφαρμόζεται μόνο στο γέμισμα και όχι στο περίγραμμα."},
	{"An object is transparent, but its outline in a spot colour, such as a cutting line, is kept solid.", "Ένα αντικείμενο είναι διαφανές, αλλά το περίγραμμά του σε χρώμα spot, όπως μια γραμμή κοπής, έμεινε αδιαφανές."},
	{"A transparent group or PowerClip contains an outline in a spot colour, such as a cutting line; please check it.", "Μια διαφανής ομάδα ή ένα διαφανές PowerClip περιέχει περίγραμμα σε χρώμα spot, όπως μια γραμμή κοπής. Ελέγξτε το."},
	{"A transparent text with an outline is split into two texts: the letters and their outline.", "Ένα διαφανές κείμενο με περίγραμμα χωρίστηκε σε δύο κείμενα: τα γράμματα και το περίγραμμά τους."},

	// text
	{"A text could not be read and is missing.", "Ένα κείμενο δεν διαβάστηκε και λείπει."},
	{"Text that flows through several frames is placed in the first frame.", "Κείμενο που συνεχίζεται σε πολλά πλαίσια τοποθετήθηκε στο πρώτο πλαίσιο."},
	{"The style of a text could not be read; Arial 12 pt is used.", "Δεν διαβάστηκε το στιλ ενός κειμένου. Χρησιμοποιείται Arial 12 pt."},
	{"Text on a path: each letter keeps its place, but the text no longer follows the path when edited.", "Κείμενο σε διαδρομή: κάθε γράμμα μένει στη θέση του, αλλά το κείμενο δεν ακολουθεί πια τη διαδρομή όταν το επεξεργάζεστε."},
	{"Text on a path is shown on a straight line.", "Κείμενο σε διαδρομή εμφανίζεται σε ευθεία γραμμή."},
	{"Tabs in a text are replaced by spaces.", "Οι στηλοθέτες (tab) ενός κειμένου αντικαταστάθηκαν με κενά."},
	{"Text in columns is converted to one column.", "Κείμενο σε στήλες μετατράπηκε σε μία στήλη."},
	{"The vertical alignment of a text frame is not kept.", "Η κατακόρυφη στοίχιση ενός πλαισίου κειμένου δεν διατηρείται."},
	{"Bullets or numbers in front of paragraphs are not converted.", "Οι κουκκίδες ή οι αριθμοί μπροστά από τις παραγράφους δεν μετατρέπονται."},
	{"Drop caps are converted as normal text.", "Τα αρχιγράμματα (Drop Caps) μετατράπηκαν σε κανονικό κείμενο."},
	{"A gradient or pattern fill of a text is converted to a plain colour.", "Το γέμισμα ενός κειμένου με διαβάθμιση ή μοτίβο μετατράπηκε σε απλό χρώμα."},
	{"Line spacing given in points may differ.", "Το διάστιχο που έχει οριστεί σε στιγμές (pt) μπορεί να διαφέρει."},
	{"Text does not wrap around an object any more.", "Το κείμενο δεν αναδιπλώνεται πια γύρω από ένα αντικείμενο."},
	{"A paragraph text does not fit in its frame. The lines that CorelDRAW hides were left out.", "Ένα κείμενο παραγράφου δεν χωρά στο πλαίσιό του. Οι γραμμές που κρύβει το CorelDRAW παραλείφθηκαν."},
	{"Underlines of text on a path were left out.", "Οι υπογραμμίσεις σε κείμενο που ακολουθεί διαδρομή παραλείφθηκαν."},
	{"The font %s does not have the character %s. It was taken from %s.", "Η γραμματοσειρά %s δεν έχει τον χαρακτήρα %s. Χρησιμοποιήθηκε από τη γραμματοσειρά %s."},
	{"No installed font has the character %s (U+%s).", "Καμία εγκατεστημένη γραμματοσειρά δεν έχει τον χαρακτήρα %s (U+%s)."},
	{"The font %s is damaged and could not be read.", "Η γραμματοσειρά %s είναι κατεστραμμένη και δεν διαβάστηκε."},
	{"The font %s is not installed and there is no other font to use: its text is missing.", "Η γραμματοσειρά %s δεν είναι εγκατεστημένη και δεν υπάρχει άλλη για να χρησιμοποιηθεί: το κείμενό της λείπει."},

	// pictures
	{"The transparency of a picture could not be read.", "Δεν διαβάστηκε η διαφάνεια μιας εικόνας."},
	{"A picture with 16 bits for each colour is converted to 8 bits.", "Μια εικόνα με 16 bit ανά χρώμα μετατράπηκε σε 8 bit."},
	{"A picture in Lab colours is converted to RGB.", "Μια εικόνα με χρώματα Lab μετατράπηκε σε RGB."},
	{"A picture uses a rare colour model; please check its colours.", "Μια εικόνα χρησιμοποιεί σπάνιο χρωματικό μοντέλο. Ελέγξτε τα χρώματά της."},
	{"A picture could not be read and is missing: %s.", "Μια εικόνα δεν διαβάστηκε και λείπει: %s."},
	{"A picture is not in the file and is missing.", "Μια εικόνα δεν υπάρχει στο αρχείο και λείπει."},
	{"An image could not be written: its data are damaged.", "Μια εικόνα δεν γράφτηκε στο PDF: τα δεδομένα της είναι κατεστραμμένα."},
	{"the picture header is damaged", "η κεφαλίδα της εικόνας είναι κατεστραμμένη"},
	{"the picture is cut off", "η εικόνα είναι κομμένη"},
	{"the picture is damaged", "η εικόνα είναι κατεστραμμένη"},
	{"the picture is too big", "η εικόνα είναι πολύ μεγάλη"},
	{"a picture of an unknown kind (model %s, %s bits)", "εικόνα άγνωστου είδους (μοντέλο %s, %s bit)"},

	// errors
	{"this file was saved by %s; open it in CorelDRAW and save it as version 2024 first", "το αρχείο αποθηκεύτηκε από το %s. Ανοίξτε το πρώτα στο CorelDRAW και αποθηκεύστε το ως έκδοση 2024"},
	{"this is not a CorelDRAW file, or it is damaged", "αυτό δεν είναι αρχείο CorelDRAW ή είναι κατεστραμμένο"},
	{"this is not a CDR file", "αυτό δεν είναι αρχείο CDR"},
	{"the file is cut off or damaged (%s)", "το αρχείο είναι κομμένο ή κατεστραμμένο (%s)"},
	{"the drawing in this file cannot be read (it may be protected with a password)", "το σχέδιο σε αυτό το αρχείο δεν διαβάζεται (ίσως προστατεύεται με κωδικό)"},
	{"the drawing in this file cannot be read (%s)", "το σχέδιο σε αυτό το αρχείο δεν διαβάζεται (%s)"},
	{"the file is damaged and cannot be read (%s)", "το αρχείο είναι κατεστραμμένο και δεν διαβάζεται (%s)"},
	{"the file is damaged: its contents would be impossibly large", "το αρχείο είναι κατεστραμμένο: το περιεχόμενό του θα ήταν απίθανα μεγάλο"},
	{"the file has no pages that can be read", "το αρχείο δεν έχει σελίδες που να διαβάζονται"},
	{"the PDF file is larger than 10 GB, which the format does not allow", "το αρχείο PDF ξεπερνά τα 10 GB, κάτι που δεν επιτρέπει η μορφή PDF"},
	{"data stream %s is missing", "λείπει το τμήμα δεδομένων %s"},
	{"%s has an impossible size", "το %s έχει αδύνατο μέγεθος"},
	{"%s: record outside of the stream", "%s: εγγραφή έξω από τα δεδομένα"},
	{"cdr: damaged text record", "κατεστραμμένη εγγραφή κειμένου"},
	{"not enough memory for this drawing", "δεν υπάρχει αρκετή μνήμη για αυτό το σχέδιο"},
	{"the file could not be understood (the program stopped)", "δεν ήταν δυνατή η ανάγνωση του αρχείου (το πρόγραμμα σταμάτησε)"},
	{"the file could not be understood (internal error: %s)", "δεν ήταν δυνατή η ανάγνωση του αρχείου (εσωτερικό σφάλμα: %s)"},
	{"the conversion gave an empty file", "η μετατροπή έδωσε κενό αρχείο"},
	{"the output must be a PDF file, not %s", "το αποτέλεσμα πρέπει να είναι αρχείο PDF, όχι %s"},
	{"the output is the same file as the input", "το αρχείο εξόδου είναι το ίδιο με το αρχείο εισόδου"},
	{"%s is a folder, not a CDR file", "το %s είναι φάκελος, όχι αρχείο CDR"},
	{"no free name for the PDF in %s", "δεν υπάρχει ελεύθερο όνομα για το PDF στον φάκελο %s"},
	{"no free name for %s", "δεν υπάρχει ελεύθερο όνομα για το %s"},
	{"another copy of the program is busy", "ένα άλλο αντίγραφο του προγράμματος εκτελεί εργασία"},
	{"LOCALAPPDATA is not set", "δεν έχει οριστεί η μεταβλητή LOCALAPPDATA"},
	{"Windows could not open %s (code %s)", "τα Windows δεν μπόρεσαν να ανοίξουν το %s (κωδικός %s)"},
	{"not a key of this program: %s", "το κλειδί μητρώου δεν ανήκει σε αυτό το πρόγραμμα: %s"},
	{"registry, %s: %s", "μητρώο των Windows, %s: %s"},
	{"unexpected EOF", "τα δεδομένα τελειώνουν απότομα"},
	{"%s: unexpected EOF", "%s: τα δεδομένα τελειώνουν απότομα"},

	// the command line
	{"use only one command at a time", "χρησιμοποιήστε μόνο μία εντολή κάθε φορά"},
	{"--lang needs en or el", "το --lang χρειάζεται en ή el"},
	{"unknown option %s", "άγνωστη επιλογή %s"},
	{"--subfolders works only with --batch", "το --subfolders λειτουργεί μόνο με το --batch"},
	{"--batch needs a folder and, if you like, an output folder", "το --batch χρειάζεται έναν φάκελο και, αν θέλετε, έναν φάκελο εξόδου"},
	{"--convert needs an input file and an output file", "το --convert χρειάζεται ένα αρχείο εισόδου και ένα αρχείο εξόδου"},
	{"unexpected file name %s", "μη αναμενόμενο όνομα αρχείου %s"},
}

// greekWords are the few plain words that the reader puts in place of a %s.
var greekWords = []noteText{
	{"CorelDRAW X3 or older", "CorelDRAW X3 ή παλαιότερο"},
	{"CorelDRAW X4 or X5", "CorelDRAW X4 ή X5"},
	{"version %s", "έκδοση %s"},
	{"%s more", "%s ακόμη"},
	{"number %s", "αριθμός %s"},
	{"fills", "γεμίσματα"},
	{"outlines", "περιγράμματα"},
	{"shapes", "σχήματα"},
	{"texts", "κείμενα"},
	{"transparency of another length", "διαφάνεια άλλου μήκους"},
	{"curve of another length", "καμπύλη άλλου μήκους"},
	{"record %s", "εγγραφή %s"},
	{"setting 0x%s with %s", "ρύθμιση 0x%s με %s"},
	{"setting 0x%s", "ρύθμιση 0x%s"},
	{"page setup %s", "διάταξη σελίδας %s"},
	{"fill %s", "γέμισμα %s"},
	{"outline %s", "περίγραμμα %s"},
	{"object %s", "αντικείμενο %s"},
	{"spline %s", "καμπύλη spline %s"},
	{"text version %s", "έκδοση κειμένου %s"},
	{"text %s", "κείμενο %s"},
}

var wordTables = map[*Text][]noteText{&greek: greekWords}

type notePattern struct {
	re *regexp.Regexp
	tr []string // the translation, cut at every %s
}

type notePatterns struct{ notes, words []notePattern }

var (
	noteMu    sync.Mutex
	noteCache = map[*Text]*notePatterns{}
)

func patternsOf(t *Text) *notePatterns {
	noteMu.Lock()
	defer noteMu.Unlock()
	p := noteCache[t]
	if p == nil {
		p = &notePatterns{compileNotes(noteTables[t]), compileNotes(wordTables[t])}
		noteCache[t] = p
	}
	return p
}

func compileNotes(table []noteText) (out []notePattern) {
	for _, n := range table {
		re := strings.ReplaceAll(regexp.QuoteMeta(n.en), "%s", "(.+?)")
		out = append(out, notePattern{regexp.MustCompile("^(?s:" + re + ")$"), strings.Split(n.tr, "%s")})
	}
	return out
}

// noteIn gives a note or an error of the reader or the writer in the language of t. What is not in
// the table stays in English.
func noteIn(t *Text, s string) string {
	if noteTables[t] == nil {
		return s
	}
	p, times := patternsOf(t), ""
	body := s
	if m := noteTimes.FindStringSubmatch(s); m != nil {
		body, times = m[1], strings.Replace(noteTimesText[t], "%s", m[2], 1)
	}
	if tr, ok := p.note(body); ok {
		return tr + times
	}
	return s
}

// note translates one note, or several that the reader joined with a space.
func (p *notePatterns) note(s string) (string, bool) {
	if tr, ok := p.fit(p.notes, s); ok {
		return tr, true
	}
	for i := 0; ; {
		k := strings.Index(s[i:], ". ")
		if k < 0 {
			return "", false
		}
		i += k + 2
		if first, ok := p.fit(p.notes, s[:i-1]); ok {
			if rest, ok := p.note(s[i:]); ok {
				return first + " " + rest, true
			}
		}
	}
}

func (p *notePatterns) fit(table []notePattern, s string) (string, bool) {
	for _, n := range table {
		m := n.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		out := n.tr[0]
		for i, v := range m[1:] {
			out += p.value(v) + n.tr[i+1]
		}
		return out, true
	}
	return "", false
}

// value translates what stands in place of a %s: an error, or a list of words. Names stay.
func (p *notePatterns) value(s string) string {
	if tr, ok := p.fit(p.notes, s); ok {
		return tr
	}
	if strings.HasPrefix(s, `"`) {
		return s
	}
	list := strings.Split(s, ", ")
	for i, w := range list {
		if tr, ok := p.fit(p.words, w); ok {
			list[i] = tr
		}
	}
	return strings.Join(list, ", ")
}
