package shell

import "strings"

const (
	progID     = "CDRtoAffinity.Document"
	extension  = ".cdr"
	regClasses = `Software\Classes`
	regApp     = `Software\` + AppName // settings and Capabilities
	regApps    = `Software\RegisteredApplications`
)

// regValue is one value under HKEY_CURRENT_USER.
type regValue struct {
	Key, Name, Data string
	None            bool // REG_NONE without data
}

// Whole keys that belong only to this program.
var ownKeys = []string{
	regClasses + `\` + progID,
	regClasses + `\Applications\` + ExeName,
	regApp,
}

func inOwnKey(key string) bool {
	for _, k := range ownKeys {
		if strings.EqualFold(k, key) || len(key) > len(k) && strings.EqualFold(key[:len(k)+1], k+`\`) {
			return true
		}
	}
	return false
}

// registration lists everything that installing writes. The default value of .cdr and the
// user's choice are not in it: other programs own them, and Windows asks the user.
func registration(exe string, t *Text) []regValue {
	command := `"` + exe + `" "%1"`
	icon := `"` + exe + `",0`
	prog, app := ownKeys[0], ownKeys[1]
	capab := regApp + `\Capabilities`
	return []regValue{
		{Key: prog, Data: t.FileType},
		{Key: prog, Name: "FriendlyTypeName", Data: t.FileType},
		{Key: prog + `\DefaultIcon`, Data: icon},
		{Key: prog + `\Application`, Name: "ApplicationName", Data: AppName},
		{Key: prog + `\Application`, Name: "ApplicationDescription", Data: t.AppDescription},
		{Key: prog + `\Application`, Name: "ApplicationIcon", Data: icon},
		{Key: prog + `\shell\open`, Name: "FriendlyAppName", Data: AppName},
		{Key: prog + `\shell\open\command`, Data: command},

		{Key: app, Name: "FriendlyAppName", Data: AppName},
		{Key: app + `\DefaultIcon`, Data: icon},
		{Key: app + `\SupportedTypes`, Name: extension},
		{Key: app + `\shell\open`, Name: "FriendlyAppName", Data: AppName},
		{Key: app + `\shell\open\command`, Data: command},

		{Key: capab, Name: "ApplicationName", Data: AppName},
		{Key: capab, Name: "ApplicationDescription", Data: t.AppDescription},
		{Key: capab, Name: "ApplicationIcon", Data: icon},
		{Key: capab + `\FileAssociations`, Name: extension, Data: progID},

		// Single values in shared keys.
		{Key: regClasses + `\` + extension + `\OpenWithProgids`, Name: progID, None: true},
		{Key: regApps, Name: AppName, Data: capab},
	}
}

// parentKeys gives the key and all keys above it, shortest first: a, a\b, a\b\c.
func parentKeys(key string) (out []string) {
	for i, c := range key {
		if c == '\\' {
			out = append(out, key[:i])
		}
	}
	return append(out, key)
}
