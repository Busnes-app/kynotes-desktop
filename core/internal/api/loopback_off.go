//go:build !kynotes_loopback

package api

// allowLoopback is false in every build a user gets; see loopback_on.go.
const allowLoopback = false
