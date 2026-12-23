//go:build kynotes_loopback

package api

import "testing"

// A build for tests takes plain HTTP as well, but only for this machine: TestOrigins and
// TestLookAlikes refuse the rest in both builds.
func TestPlainHTTPOfThisMachine(t *testing.T) {
	for text, want := range map[string]string{
		"http://127.0.0.1:8080": "http://127.0.0.1:8080",
		"http://localhost":      "http://localhost",
		"http://LocalHost:80/":  "http://localhost:80",
		"http://[::1]:8080":     "http://[::1]:8080",
	} {
		if c, err := NewSelfHosted(text, Session{}); err != nil || c.Origin() != want {
			t.Errorf("%q: %v", text, err)
		}
	}
}
