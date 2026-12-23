//go:build kynotes_loopback

package main

import (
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

	"github.com/Busnes-app/kynotes-desktop/core/internal/account"
	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

// place is a server that knows no notebooks, and counts what it is asked.
type place struct {
	*httptest.Server
	mu        sync.Mutex
	asked     []string
	logoutSay int
}

func newPlace(t *testing.T) *place {
	p := &place{logoutSay: http.StatusNoContent}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/auth/logout") {
			w.WriteHeader(p.logoutSay)
			return
		}
		io.WriteString(w, `[]`)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *place) say(logout int) { p.mu.Lock(); defer p.mu.Unlock(); p.logoutSay = logout }

func (p *place) count(path string) (n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.asked {
		if strings.HasSuffix(a, path) {
			n++
		}
	}
	return
}

// person is somebody whom the server calls usr_1 and ada, like everybody else in these tests.
func (p *place) person(t *testing.T) engine.Account {
	private, _, err := teamkeys.GeneratePQIdentity(nil)
	if err != nil {
		t.Fatal(err)
	}
	return engine.Account{Origin: p.URL, UserID: "usr_1", Username: "ada", DeviceID: "dev_1", OrgID: "org_1", Private: private}
}

func (p *place) client(t *testing.T) *api.Client {
	c, err := api.NewSelfHosted(p.URL, api.Session{Cookie: "c", CSRF: "c"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// arrive is a sign-in from the moment its password was accepted.
func arrive(t *testing.T, a *app, p *place, who engine.Account, how string) error {
	t.Helper()
	c := p.client(t)
	adopt, err := a.admit(t.Context(), who, how)
	if err != nil {
		return err
	}
	return a.start(t.Context(), who, c, adopt)
}

func code(err error) string {
	var who *stranger
	if errors.As(err, &who) {
		return who.code
	}
	return ""
}

func TestWhoMayUseWhatThisDeviceHolds(t *testing.T) {
	// device is ada with an unsent edit on disk.
	device := func(t *testing.T) (*app, *place, engine.Account) {
		p, dir := newPlace(t), t.TempDir()
		a := &app{out: json.NewEncoder(&output{}), keeper: &account.Keeper{Vault: &vault{items: map[string]string{}}, Dir: dir}}
		t.Cleanup(a.close)
		ada := p.person(t)
		if err := arrive(t, a, p, ada, ""); err != nil {
			t.Fatal(err)
		}
		st, _, _, err := a.keeper.Open()
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Put("edit-obj_1", map[string]string{"id": "obj_1", "container": "cnt_1", "op": "save"}); err != nil {
			t.Fatal(err)
		}
		if err := arrive(t, a, p, ada, ""); err != nil { // reads the edit
			t.Fatal(err)
		}
		return a, p, ada
	}
	unsent := func(a *app) int { a.mu.Lock(); defer a.mu.Unlock(); return a.engine.Status().Unsent }

	t.Run("the same key again", func(t *testing.T) {
		a, p, ada := device(t)
		before := a.state().Session
		if err := arrive(t, a, p, ada, ""); err != nil || unsent(a) != 1 || a.state().Session != before || before == 0 {
			t.Fatal(err, unsent(a), before, a.state())
		}
	})
	t.Run("the key was replaced", func(t *testing.T) {
		a, p, _ := device(t)
		before, next, third := a.state().Session, p.person(t), p.person(t)
		if err := arrive(t, a, p, next, "mine"); code(err) != "identity" {
			t.Fatal("an answer counted before the question", err)
		}
		if err := arrive(t, a, p, third, "mine"); code(err) != "identity" {
			t.Fatal("the answer counted for another key", err)
		}
		if err := arrive(t, a, p, third, "mine"); err != nil || unsent(a) != 1 {
			t.Fatal(err)
		}
		if s := a.state(); s.Session == before || s.Username != "ada" {
			t.Fatal("the window cannot tell that the account changed", s)
		}
	})
	t.Run("another person", func(t *testing.T) {
		a, p, _ := device(t)
		before, bob := a.state().Session, p.person(t)
		if err := arrive(t, a, p, bob, ""); code(err) != "identity" || a.state().Session != before || unsent(a) != 1 {
			t.Fatal(err)
		}
		if err := arrive(t, a, p, bob, "erase"); err != nil || unsent(a) != 0 || p.count("/auth/logout") != 1 || a.state().Session == before {
			t.Fatal(err, unsent(a), p.count("/auth/logout"))
		}
	})
	t.Run("another user ID", func(t *testing.T) {
		a, p, _ := device(t)
		eve := p.person(t)
		eve.UserID = "usr_2"
		for _, how := range []string{"", "mine"} {
			if err := arrive(t, a, p, eve, how); code(err) != "other" || unsent(a) != 1 {
				t.Fatal(how, err)
			}
		}
		if err := arrive(t, a, p, eve, "erase"); err != nil || unsent(a) != 0 {
			t.Fatal(err)
		}
	})
	t.Run("an old account that cannot be erased", func(t *testing.T) {
		a, p, _ := device(t)
		bob := p.person(t)
		_ = arrive(t, a, p, bob, "")
		a.keeper.Vault.(*vault).fail = func(call, _ string) bool { return call != "get" }
		if err := arrive(t, a, p, bob, "erase"); err == nil || a.state().SignedIn {
			t.Fatal("signed in beside what is left", err)
		}
	})
}

// Neither the password store nor the data folder takes the end of a sign-in.
func TestASignOutThatIsNotFinished(t *testing.T) {
	p, dir := newPlace(t), t.TempDir()
	p.say(http.StatusServiceUnavailable)
	keep := &vault{items: map[string]string{}}
	out := &output{}
	a := &app{out: json.NewEncoder(out), keeper: &account.Keeper{Vault: keep, Dir: dir}}
	t.Cleanup(a.close)
	if err := arrive(t, a, p, p.person(t), ""); err != nil {
		t.Fatal(err)
	}
	keep.Lock()
	keep.fail = func(call, _ string) bool { return call == "delete" }
	keep.Unlock()
	inTheWay := filepath.Join(dir, "signed-out")
	if err := os.MkdirAll(filepath.Join(inTheWay, "x"), 0o700); err != nil {
		t.Fatal(err)
	}

	err := a.signOut(t.Context())
	s := a.state()
	if err == nil || s.SignedIn || !s.Unfinished || s.Problem != err.Error() || !strings.HasPrefix(s.Problem, "You are not completely signed out.") ||
		!strings.Contains(s.Problem, "may open this account again") || !strings.Contains(s.Problem, "The server has not confirmed") {
		t.Fatal(err, s)
	}
	for _, promise := range []string{"You are signed out", "will not", "does not use"} {
		if strings.Contains(s.Problem, promise) {
			t.Errorf("promises %q: %s", promise, s.Problem)
		}
	}

	// Nobody signs in as if it were done, and no password is sent.
	logins := p.count("/auth/login") + p.count("/login-params")
	all := p.count("")
	if err := a.signIn(t.Context(), params{Origin: p.URL, Username: "ada", Password: "secret"}); err == nil || !strings.HasPrefix(err.Error(), "You are not completely") {
		t.Fatal(err)
	}
	if p.count("/auth/login")+p.count("/login-params") != logins || p.count("") != all+1 { // the session's end, once more
		t.Fatal("a sign-in was started:", p.asked)
	}

	// It goes on while the app runs: with the server, then with the note, then with the store.
	p.say(http.StatusNoContent)
	if !a.retry() || !a.state().Unfinished || strings.Contains(a.state().Problem, "The server") {
		t.Fatal(a.state())
	}
	ended := p.count("/auth/logout")
	os.RemoveAll(inTheWay)
	if !a.retry() {
		t.Fatal("gave up")
	}
	if s := a.state(); s.Unfinished || !strings.HasPrefix(s.Problem, "You are signed out, but") || p.count("/auth/logout") != ended {
		t.Fatal(s)
	}
	keep.Lock()
	keep.fail = nil
	keep.Unlock()
	said := len(out.lines())
	if a.retry() || a.state().Problem != "" || keep.items["session"] != "" || len(out.lines()) != said+1 {
		t.Fatal("not finished", a.state(), out.lines())
	}
	if a.retry() {
		t.Fatal("goes on for nothing")
	}
}

// Every start says that an earlier sign-out may be open while that cannot be checked, and opens
// nothing.
func TestEveryStartSaysThatASignOutMayBeOpen(t *testing.T) {
	p, dir := newPlace(t), t.TempDir()
	keep := &vault{items: map[string]string{}}
	k := &account.Keeper{Vault: keep, Dir: dir}
	if err := k.Keep(p.person(t), api.Session{Cookie: "c"}); err != nil {
		t.Fatal(err)
	}
	next := func() State {
		a := &app{out: json.NewEncoder(&output{}), keeper: &account.Keeper{Vault: keep, Dir: dir}}
		a.resume()
		defer a.close()
		return a.state()
	}
	keep.fail = func(string, string) bool { return true }
	for range 2 {
		if s := next(); s.SignedIn || !strings.Contains(s.Problem, "not known whether an earlier sign-out was finished") {
			t.Fatal(s)
		}
	}
	keep.fail = nil
	if err := os.RemoveAll(filepath.Join(dir, "accounts")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if s := next(); s.SignedIn || !strings.Contains(s.Problem, "a sign-out that could not finish") {
			t.Fatal(s)
		}
	}
}
