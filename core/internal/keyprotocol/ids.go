package keyprotocol

import "regexp"

// This file is this repository's own; protocol.go is a copy (docs/PROTOCOL.md).

var objectID = regexp.MustCompile(`^obj_[0-9a-hjkmnp-tv-z]{26}$`)

// ValidObjectID reports whether id is a page, section or group ID the server could have issued.
func ValidObjectID(id string) bool { return objectID.MatchString(id) }
