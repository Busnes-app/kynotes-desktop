//go:build kynotes_loopback

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/account"
	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/brand"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

type vault struct {
	sync.Mutex
	items map[string]string
	fail  func(call, item string) bool // calls the Secret Service refuses; nil is none
}

func (v *vault) refuses(call, i string) error {
	if v.fail != nil && v.fail(call, i) {
		return errors.New("no secret service")
	}
	return nil
}
func (v *vault) Get(i string) (string, error) {
	v.Lock()
	defer v.Unlock()
	return v.items[i], v.refuses("get", i)
}
func (v *vault) Set(i, s string) error {
	v.Lock()
	defer v.Unlock()
	if err := v.refuses("set", i); err != nil {
		return err
	}
	v.items[i] = s
	return nil
}
func (v *vault) Delete(i string) error {
	v.Lock()
	defer v.Unlock()
	if err := v.refuses("delete", i); err != nil {
		return err
	}
	delete(v.items, i)
	return nil
}

type output struct {
	sync.Mutex
	bytes.Buffer
}

func (o *output) Write(b []byte) (int, error) { o.Lock(); defer o.Unlock(); return o.Buffer.Write(b) }
func (o *output) lines() []string {
	o.Lock()
	defer o.Unlock()
	return strings.Split(strings.TrimSpace(o.String()), "\n")
}

// An address kept from an earlier start gets the same check as one that is typed.
func TestAStoredKrotriAddressIsRefused(t *testing.T) {
	id, domain := brand.ID, brand.Domain
	brand.ID, brand.Domain = "krotri", "krotri.app"
	defer func() { brand.ID, brand.Domain = id, domain }()
	keep := &vault{items: map[string]string{}}
	k := &account.Keeper{Vault: keep, Dir: t.TempDir()}
	if err := k.Keep(engine.Account{Origin: "https://notes.krotri.app", UserID: "usr_1"}, api.Session{Cookie: "c"}); err != nil {
		t.Fatal(err)
	}
	a := &app{out: json.NewEncoder(&output{}), keeper: &account.Keeper{Vault: keep, Dir: k.Dir}}
	a.resume()
	defer a.close()
	if s := a.state(); s.SignedIn || s.Problem != api.ErrKrotriAddress.Error() {
		t.Fatal(s)
	}
}

// Signing out while the server is slow: every call of the account is answered before the sign-out
// is, nothing of the account is said after it, and nothing is left or comes back on disk.
func TestSignOutEndsWhatIsStillRunning(t *testing.T) {
	asked, release := make(chan bool, 9), make(chan bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/auth/logout") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		asked <- true
		<-release // the answer comes after the sign-out
		io.WriteString(w, `[]`)
	}))
	defer srv.Close()
	letGo := sync.OnceFunc(func() { close(release) })
	defer letGo()

	private, _, err := teamkeys.GeneratePQIdentity(nil)
	if err != nil {
		t.Fatal(err)
	}
	out, dir := &output{}, t.TempDir()
	a := &app{out: json.NewEncoder(out), keeper: &account.Keeper{Vault: &vault{items: map[string]string{}}, Dir: dir}}
	who := engine.Account{Origin: srv.URL, UserID: "usr_1", Username: "ada", DeviceID: "dev_1", OrgID: "org_1", Private: private}
	c, err := api.NewSelfHosted(srv.URL, api.Session{Cookie: "c", CSRF: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.keeper.Keep(who, c.Session()); err != nil {
		t.Fatal(err)
	}
	if err := a.open(who, c); err != nil {
		t.Fatal(err)
	}
	<-asked // the first sync waits for the server

	in, lines := io.Pipe()
	served := make(chan bool)
	go func() { a.serve(in); close(served) }()
	io.WriteString(lines, `{"id":1,"method":"shares"}`+"\n")
	<-asked
	io.WriteString(lines, `{"id":2,"method":"signOut"}`+"\n")
	for end := time.Now().Add(10 * time.Second); !strings.Contains(strings.Join(out.lines(), "\n"), `"id":2`); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no answer to signOut: ", out.lines())
		}
	}
	said := len(out.lines())
	letGo()
	time.Sleep(200 * time.Millisecond)
	all := out.lines()
	if len(all) != said {
		t.Error("said after the sign-out:", all[said:])
	}
	if text := strings.Join(all[:said], "\n"); !strings.Contains(text, `"id":1`) {
		t.Error("a call was still open when the sign-out was answered:", text)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "accounts")); len(left) != 0 {
		t.Error("notes are left on disk:", left)
	}

	io.WriteString(lines, `{"id":3,"method":"notebooks"}`+"\n")
	lines.Close()
	<-served
	if last := out.lines()[len(out.lines())-1]; !strings.Contains(last, "not signed in") {
		t.Error(last)
	}
}

// signedIn is an app whose account is open, on a server that answers every list with nothing.
func signedIn(t *testing.T, keep *vault, dir string) (*app, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `[]`) }))
	t.Cleanup(srv.Close)
	private, _, err := teamkeys.GeneratePQIdentity(nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := api.NewSelfHosted(srv.URL, api.Session{Cookie: "c", CSRF: "c"})
	if err != nil {
		t.Fatal(err)
	}
	a := &app{out: json.NewEncoder(&output{}), keeper: &account.Keeper{Vault: keep, Dir: dir}}
	t.Cleanup(a.close)
	return a, a.start(t.Context(), engine.Account{Origin: srv.URL, UserID: "usr_1", Username: "ada", DeviceID: "dev_1", OrgID: "org_1", Private: private}, c, false)
}

// Nothing tries again by itself in these tests.
func TestMain(m *testing.M) {
	retryAfter = time.Hour
	os.Exit(m.Run())
}

// A sign-out whose stored item stays: the user is told then and at the next start, and is not
// signed in again.
func TestSignOutThatLeavesTheStoredSignIn(t *testing.T) {
	keep, dir := &vault{items: map[string]string{}}, t.TempDir()
	a, err := signedIn(t, keep, dir)
	if err != nil {
		t.Fatal(err)
	}
	keep.fail = func(call, _ string) bool { return call != "get" }
	err = a.signOut(t.Context())
	if s := a.state(); err == nil || !strings.HasPrefix(err.Error(), "You are signed out, but") || s.Problem != err.Error() || s.SignedIn {
		t.Fatal("not told:", err, s)
	}
	next := func() State {
		a := &app{out: json.NewEncoder(&output{}), keeper: &account.Keeper{Vault: keep, Dir: dir}}
		a.resume()
		defer a.close()
		return a.state()
	}
	if s := next(); s.SignedIn || !strings.HasPrefix(s.Problem, "You signed out earlier, but") {
		t.Fatal("at the next start:", s)
	}
	keep.fail = nil
	if s := next(); s.SignedIn || s.Problem != "" || len(keep.items["session"]) != 0 {
		t.Fatal("with the store back:", s)
	}
}

// A sign-in that could not be opened is not there at the next start either.
func TestSignInThatDoesNotOpenIsNotKept(t *testing.T) {
	keep, dir := &vault{items: map[string]string{}}, t.TempDir()
	keep.fail = func(_, item string) bool { return strings.HasPrefix(item, "trust-") }
	if _, err := signedIn(t, keep, dir); err == nil {
		t.Fatal("it opened without its key trust")
	}
	if keep.items["session"] != "" {
		t.Fatal("the sign-in is stored")
	}
}
