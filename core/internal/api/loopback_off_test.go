//go:build !kynotes_loopback

package api

import "testing"

// A build without the test tag takes no plain HTTP address, not even one of this machine.
func TestNoPlainHTTP(t *testing.T) {
	refused := func(t *testing.T) {
		for _, text := range []string{"http://127.0.0.1:8080", "http://localhost", "http://LocalHost:80/", "http://[::1]:8080"} {
			if got, err := SelfHosted(text); err == nil {
				t.Errorf("%q: %q", text, got)
			}
			if c, err := NewSelfHosted(text, Session{}); c != nil || err == nil {
				t.Errorf("made a client for %q", text)
			}
		}
	}
	t.Run("ky", refused)
	t.Run("krotri", func(t *testing.T) { krotriBuild(t); refused(t) })
}
