//go:build kynotes_loopback

package main

import (
	"bytes"
	"encoding/json"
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
}

func (v *vault) Get(i string) (string, error) { v.Lock(); defer v.Unlock(); return v.items[i], nil }
func (v *vault) Set(i, s string) error        { v.Lock(); defer v.Unlock(); v.items[i] = s; return nil }
func (v *vault) Delete(i string) error {
	v.Lock()
	defer v.Unlock()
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
