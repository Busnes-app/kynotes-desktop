package api

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/brand"
)

func krotriBuild(t *testing.T) {
	id, domain := brand.ID, brand.Domain
	brand.ID, brand.Domain = "krotri", "krotri.app"
	t.Cleanup(func() { brand.ID, brand.Domain = id, domain })
}

func TestKrotriAddressesAreRefused(t *testing.T) {
	krotriBuild(t)
	for _, text := range []string{
		"krotri.app", "https://krotri.app", "notes.krotri.app", "https://id.krotri.app/", "notes.staging.krotri.app", "a.b.c.krotri.app",
		" KROTRI.APP ", "HTTPS://Notes.Krotri.App", "krotri.app.", "https://notes.krotri.app.:443", "krotri.app..", "krotri.app:8443",
		"http://notes.krotri.app", "https://user@krotri.app", "https://user:pass@notes.krotri.app:443/", "https://notes.example.com@krotri.app",
		"notes.krotri.app/login", "krotri.app?x", "krotri.app#x", `krotri.app\x`,
		"ｋｒｏｔｒｉ.app", "notes。krotri．app", "notes｡krotri.app", "kro\u00adtri.app", "krotri\u200b.app", "ＫＲＯＴＲＩ．ＡＰＰ",
	} {
		if _, err := SelfHosted(text); !errors.Is(err, ErrKrotriAddress) {
			t.Errorf("%q: %v", text, err)
		}
		if c, err := NewSelfHosted(text, Session{}); c != nil || !errors.Is(err, ErrKrotriAddress) {
			t.Errorf("a client for %q: %v", text, err)
		}
	}
}

func TestLookAlikes(t *testing.T) {
	krotriBuild(t)
	// Other people's names: a self-hosted server may have any of them.
	for text, want := range map[string]string{
		"notkrotri.app":                    "https://notkrotri.app",
		"my-krotri.app":                    "https://my-krotri.app",
		"krotri.app.example.com":           "https://krotri.app.example.com",
		"krotri.app-login.example":         "https://krotri.app-login.example",
		"krotri.application":               "https://krotri.application",
		"krotri.com":                       "https://krotri.com",
		"krotri.example.com":               "https://krotri.example.com",
		"krotriapp":                        "https://krotriapp",
		"https://Notes.Example.com.:8443/": "https://notes.example.com:8443",
		"https://xn--krtri-jye.app":        "https://xn--krtri-jye.app",
		"https://example.com:443":          "https://example.com:443",
	} {
		if got, err := SelfHosted(text); err != nil || got != want {
			t.Errorf("%q: %q %v", text, got, err)
		}
	}
	// Letters of other scripts, and Krotri's name in the part before the @, are not an address at all.
	for _, text := range []string{"kr\u043etri.app", "notes.krotr\u0456.app", "https://krotri.app@example.com", "https://krotri.app%2eexample.com", "", "http://notes.example.com", "http://127.0.0.1.example.com", "http://localhost.example.com", "http://192.0.2.1", "http://127.0.0.2"} {
		if got, err := SelfHosted(text); err == nil || errors.Is(err, ErrKrotriAddress) {
			t.Errorf("%q: %q %v", text, got, err)
		}
	}
}

// The address a client was made for is the only one it talks to.
func TestAClientKeepsItsAddress(t *testing.T) {
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Client]()) {
		if f.IsExported() {
			t.Error("other packages can change", f.Name)
		}
	}
	if c, err := NewSelfHosted(" HTTPS://Notes.Example.com/ ", Session{}); err != nil || c.Origin() != "https://notes.example.com" {
		t.Error(err)
	}
	if c, err := NewSelfHosted("http://notes.example.com", Session{}); c != nil || err == nil {
		t.Error("made a client without HTTPS")
	}
}

func TestOnlyKrotriBuildsRefuseKrotriNames(t *testing.T) {
	if got, err := SelfHosted("notes.krotri.app"); err != nil || got != "https://notes.krotri.app" {
		t.Fatal(got, err)
	}
}
