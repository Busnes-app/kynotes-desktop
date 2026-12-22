// Package brand holds what the build chose. Set with -ldflags "-X"; never read at run time.
package brand

import "strings"

var (
	// ID is "ky" or "krotri".
	ID = "ky"
	// Domain is the hosted domain, krotri.app or staging.krotri.app. The ky brand has none.
	Domain = ""
	// Version is the app's version.
	Version = "0.0.0-dev"
)

// Name is the app's name as people see it.
func Name() string {
	if ID == "krotri" {
		return "Krotri Notes"
	}
	return "KyNotes"
}

// HostedOrigin is Krotri's own server, or "" in a build that has none. Either build also signs in
// to a server the user names.
func HostedOrigin() string {
	if ID != "krotri" {
		return ""
	}
	if Domain != "staging.krotri.app" {
		return "https://notes.krotri.app"
	}
	return "https://notes." + strings.ToLower(Domain)
}
