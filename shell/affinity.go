package shell

import (
	"sort"
	"strconv"
	"strings"
)

// Families that are tried even when the package list in the registry cannot be read.
var knownFamilies = []string{
	"Canva.Affinity_8a0j1tnjnt4a4",
	"SerifEurope.AffinityDesigner2_844sdzfcmm7k0",
	"SerifEurope.AffinityDesigner_844sdzfcmm7k0",
}

// familyRank: lower is better, -1 is not Affinity. It takes a family name or a full package name.
func familyRank(pkg string) int {
	name, _, _ := strings.Cut(strings.ToLower(pkg), "_")
	switch {
	case name == "canva.affinity":
		return 0
	case strings.HasPrefix(name, "canva.affinity"):
		return 1
	case name == "serifeurope.affinitydesigner2":
		return 2
	case name == "serifeurope.affinitydesigner":
		return 3
	case strings.HasPrefix(name, "serifeurope.affinitypublisher"):
		return 4
	case strings.HasPrefix(name, "serifeurope.affinity"):
		return 5
	}
	return -1
}

// A full package name is Name_Version_Arch_ResourceId_PublisherId.
func familyOf(full string) string {
	p := strings.Split(full, "_")
	if len(p) != 5 {
		return ""
	}
	return p[0] + "_" + p[4]
}

func versionOf(full string) (v [4]int) {
	if p := strings.Split(full, "_"); len(p) == 5 {
		for i, s := range strings.SplitN(p[1], ".", 4) {
			v[i], _ = strconv.Atoi(s)
		}
	}
	return v
}

// rankPackages keeps the Affinity packages, best first, the newest version first.
func rankPackages(full []string) (out []string) {
	seen := map[string]bool{}
	for _, f := range full {
		if familyRank(f) >= 0 && familyOf(f) != "" && !seen[strings.ToLower(f)] {
			seen[strings.ToLower(f)] = true
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := familyRank(out[i]), familyRank(out[j]); a != b {
			return a < b
		}
		a, b := versionOf(out[i]), versionOf(out[j])
		for k := range a {
			if a[k] != b[k] {
				return a[k] > b[k]
			}
		}
		return false
	})
	return out
}

// exeRank orders the names of Affinity programs and app execution aliases; -1 is something else.
func exeRank(name string) int {
	n := strings.ToLower(name)
	if !strings.HasSuffix(n, ".exe") {
		return -1
	}
	n = strings.ReplaceAll(strings.TrimSuffix(n, ".exe"), " ", "")
	for i, s := range []string{"affinity", "affinitydesigner2", "designer", "affinitydesigner", "affinitypublisher2", "publisher", "affinitypublisher", "affinityphoto2", "photo", "affinityphoto"} {
		if n == s {
			return i
		}
	}
	return -1
}
