//go:build kynotes_loopback

package api

// allowLoopback lets the integration tests reach a disposable server over plain HTTP on this
// machine. CMake refuses this tag for Krotri builds.
const allowLoopback = true
