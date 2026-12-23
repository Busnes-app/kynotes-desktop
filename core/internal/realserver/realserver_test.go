//go:build kynotes_loopback

// Package realserver drives the built core, over the lines the window uses, against a real
// KyNotes server on this machine. Set KYNOTES_SERVER_BIN to a kynotes-server built from its
// own repository; without it the test is skipped. docs/TESTING.md has the commands.
package realserver

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Busnes-app/ky-primitives/derive"
	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/keyprotocol"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

const (
	user          = "ada"
	firstPassword = "disposable first password 1" // as an administrator sets it
	password      = "disposable test password 1"
	authLabel     = "kynotes/auth/v1"
)

type server struct {
	t         *testing.T
	bin, addr string
	dir       string
	cmd       *exec.Cmd
}

// private makes a folder for a server's or a device's data in this user's cache, not in the shared
// /tmp, and refuses one that somebody else could reach or replace.
func private(t *testing.T) string {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(cache, "kynotes-realserver-test")
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(base, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
		_ = os.Remove(base) // when it was the last one
	})
	onlyOurs(t, dir)
	return dir
}

func onlyOurs(t *testing.T, dir string) {
	t.Helper()
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatal("others can read the data folder", err)
	}
	for at := dir; ; at = filepath.Dir(at) {
		if info, err := os.Stat(at); err != nil || info.Mode().Perm()&0o002 != 0 {
			t.Fatalf("others can write to %s, above the data folder (%v)", at, err)
		}
		if at == filepath.Dir(at) {
			return
		}
	}
}

func (s *server) start() {
	s.t.Helper()
	onlyOurs(s.t, s.dir)
	cmd := exec.Command(s.bin)
	cmd.Dir = s.dir
	cmd.Env = append(cleanEnv(),
		"KYNOTES_SERVER_BIND="+s.addr, "KYNOTES_DATA_DIR="+filepath.Join(s.dir, "data"),
		"KYNOTES_SERVER_DEV_INSECURE_COOKIES=true", "KYNOTES_RATELIMIT_LOGIN_PER_MINUTE=1000", "PUSH_RELAY_URL=", "APNS_RELAY_URL=",
		"BOOTSTRAP_ADMIN_USER=root", "BOOTSTRAP_ADMIN_PASS=disposable admin password 1",
		"BOOTSTRAP_EVERYDAY_USER="+user, "BOOTSTRAP_EVERYDAY_PASS="+firstPassword)
	out, err := os.OpenFile(filepath.Join(s.dir, "server.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		s.t.Fatal(err)
	}
	defer out.Close()
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		s.t.Fatal(err)
	}
	s.cmd = cmd
	for range 200 {
		if r, err := http.Get("http://" + s.addr + "/healthz"); err == nil {
			r.Body.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	text, _ := os.ReadFile(filepath.Join(s.dir, "server.log"))
	s.t.Fatalf("the server did not start:\n%s", text)
}

func (s *server) stop() {
	if s.cmd == nil {
		return
	}
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	_ = s.cmd.Wait()
	s.cmd = nil
}

// cleanEnv drops this machine's KyNotes settings and its session bus: the core must not find
// the owner's Secret Service.
func cleanEnv() []string {
	var out []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "KYNOTES_") && !strings.HasPrefix(v, "BOOTSTRAP_") && !strings.HasPrefix(v, "DBUS_") && !strings.HasPrefix(v, "XDG_RUNTIME_DIR=") {
			out = append(out, v)
		}
	}
	return append(out, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent")
}

type failure struct {
	Message string `json:"message"`
	Code    string `json:"code"`
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *failure        `json:"error"`
}

// device is one running copy of the core.
type device struct {
	t      *testing.T
	name   string
	dir    string
	in     io.WriteCloser
	mu     sync.Mutex
	next   int
	wait   map[int]chan reply
	events []map[string]string
}

func launch(t *testing.T, bin, name string, env ...string) *device {
	t.Helper()
	d := &device{t: t, name: name, dir: private(t), wait: map[int]chan reply{}}
	cmd := exec.Command(bin, "-data", d.dir)
	cmd.Env, cmd.Stderr = append(cleanEnv(), env...), os.Stderr
	d.in, _ = cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		r := bufio.NewReader(out)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var m struct {
				ID    int               `json:"id"`
				Event map[string]string `json:"event"`
				reply
			}
			if json.Unmarshal(line, &m) != nil {
				continue
			}
			d.mu.Lock()
			if m.Event != nil {
				d.events = append(d.events, m.Event)
			} else if c := d.wait[m.ID]; c != nil {
				c <- m.reply
				delete(d.wait, m.ID)
			}
			d.mu.Unlock()
		}
	}()
	t.Cleanup(func() { d.in.Close(); _ = cmd.Wait() })
	return d
}

type args map[string]any

func (d *device) try(method string, params args, into any) *failure {
	d.t.Helper()
	c := make(chan reply, 1)
	d.mu.Lock()
	d.next++
	id := d.next
	d.wait[id] = c
	d.mu.Unlock()
	line, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if _, err := d.in.Write(append(line, '\n')); err != nil {
		d.t.Fatal(err)
	}
	select {
	case r := <-c:
		if r.Error == nil && into != nil {
			if err := json.Unmarshal(r.Result, into); err != nil {
				d.t.Fatalf("%s %s: %v in %s", d.name, method, err, r.Result)
			}
		}
		return r.Error
	case <-time.After(60 * time.Second):
		d.t.Fatalf("%s: no answer to %s", d.name, method)
		return nil
	}
}

func (d *device) call(method string, params args, into any) {
	d.t.Helper()
	if f := d.try(method, params, into); f != nil {
		d.t.Fatalf("%s: %s: %s (%s)", d.name, method, f.Message, f.Code)
	}
}

func (d *device) until(what string, ok func() bool) {
	d.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	d.t.Fatalf("%s: never saw: %s", d.name, what)
}

func (d *device) unsent() int {
	var r struct{ Count int }
	d.call("unsent", nil, &r)
	return r.Count
}

func (d *device) flush() {
	d.t.Helper()
	d.until("nothing unsent", func() bool { d.try("sync", nil, nil); return d.unsent() == 0 })
}

func (d *device) text(page string) string {
	d.t.Helper()
	var r struct{ Text string }
	d.call("pageText", args{"id": page}, &r)
	return r.Text
}

func (d *device) edit(page string, op args) {
	d.t.Helper()
	d.call("edit", args{"id": page, "edit": op}, nil)
}

type row struct{ ID, Title, Name string }

func (d *device) list(method string, params args) (rows []row) {
	d.t.Helper()
	d.call(method, params, &rows)
	return
}

func (d *device) signIn(origin string) {
	d.t.Helper()
	d.call("signIn", args{"origin": origin, "username": user, "password": password}, nil)
	var s struct {
		SignedIn, Persistent bool
		Problem, Username    string
	}
	d.call("state", nil, &s)
	if !s.SignedIn || s.Username != user || s.Persistent || s.Problem == "" {
		d.t.Fatalf("%s: without a Secret Service the session is only in memory, and the app says so: %+v", d.name, s)
	}
}

// choosePassword does what the web app does at a first sign-in.
func choosePassword(t *testing.T, origin string) {
	t.Helper()
	c, err := api.NewSelfHosted(origin, api.Session{})
	if err != nil {
		t.Fatal(err)
	}
	params, err := c.LoginParams(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	old, err := derive.AuthSecretContext(t.Context(), firstPassword, params.LoginSalt, params.Iterations, authLabel)
	if err != nil {
		t.Fatal(err)
	}
	in, err := c.Login(t.Context(), user, old)
	if err != nil || !in.PasswordChangeRequired {
		t.Fatal("the server no longer asks for a new password", err)
	}
	salt := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 16))
	secret, err := derive.AuthSecretContext(t.Context(), password, salt, params.Iterations, authLabel)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"currentAuthSecret": old, "newAuthSecret": secret, "newLoginSalt": salt, "iterations": params.Iterations})
	send(t, c, "POST", origin+"/api/v1/auth/password", body)
	if err := c.Logout(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// replaceKey does what the web app does when somebody resets their encryption key.
func replaceKey(t *testing.T, origin string) {
	t.Helper()
	c, err := api.NewSelfHosted(origin, api.Session{})
	if err != nil {
		t.Fatal(err)
	}
	params, err := c.LoginParams(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := derive.AuthSecretContext(t.Context(), password, params.LoginSalt, params.Iterations, authLabel)
	if err != nil {
		t.Fatal(err)
	}
	in, err := c.Login(t.Context(), user, secret)
	if err != nil {
		t.Fatal(err)
	}
	old, err := c.StepUp(t.Context(), secret)
	if err != nil {
		t.Fatal(err)
	}
	private, public, err := teamkeys.GeneratePQIdentity(nil)
	if err != nil {
		t.Fatal(err)
	}
	kek, err := teamkeys.UserKEK(password, params.LoginSalt, params.Iterations)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := teamkeys.SealIdentity(kek, private, in.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"publicKey": public, "wrapAlg": "aes-256-gcm", "wrappedPrivateKey": wrapped, "replace": true, "expectedDeviceId": old.DeviceID,
		"recovery": map[string]any{"wrapAlg": "pbkdf2-sha256-600000/aes-256-gcm", "wrappedKey": make([]byte, keyprotocol.PQRecoveryBytes)}})
	send(t, c, "PUT", origin+"/api/v1/me/identity", body)
	if err := c.Logout(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// send makes a request that only the web app makes.
func send(t *testing.T, c *api.Client, method, url string, body []byte) {
	t.Helper()
	r, _ := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(body))
	s := c.Session()
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", s.CSRF)
	r.AddCookie(&http.Cookie{Name: "csrf_token", Value: s.CSRF})
	r.AddCookie(&http.Cookie{Name: "kynotes_session", Value: s.Cookie})
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		text, _ := io.ReadAll(res.Body)
		t.Fatal(method, " ", url, ": ", res.Status, " ", string(text))
	}
}

func TestAgainstTheRealServer(t *testing.T) {
	bin := os.Getenv("KYNOTES_SERVER_BIN")
	if bin == "" {
		t.Skip("KYNOTES_SERVER_BIN is not set")
	}
	t.Run("ky", func(t *testing.T) { t.Parallel(); against(t, bin, false) })
	t.Run("krotri", func(t *testing.T) { t.Parallel(); against(t, bin, true) })
}

// against runs everything with one brand. The ky core is built for tests and talks plain HTTP to
// this machine. The krotri core is built as it is released, so it gets HTTPS: a small proxy in
// front of the server, with a certificate from an authority that only these processes trust.
func against(t *testing.T, bin string, krotri bool) {
	core := filepath.Join(private(t), "kynotes-core")
	build := []string{"build", "-o", core, "-tags", "kynotes_loopback"}
	windowVar := "KYNOTES_WINDOW_TEST"
	if krotri {
		const brand = "github.com/Busnes-app/kynotes-desktop/core/internal/brand"
		build = []string{"build", "-o", core, "-ldflags", "-X " + brand + ".ID=krotri -X " + brand + ".Domain=krotri.app"}
		windowVar = "KYNOTES_WINDOW_TEST_KROTRI"
	}
	if out, err := exec.Command("go", append(build, "../../cmd/kynotes-core")...).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, bin: bin, addr: free.Addr().String(), dir: private(t)}
	free.Close()
	s.start()
	t.Cleanup(s.stop)
	plain := "http://" + s.addr
	origin := plain
	var trust []string
	if krotri {
		var authority string
		origin, authority = secureProxy(t, plain)
		trust = []string{"SSL_CERT_FILE=" + authority}
		refusals(t, launch(t, core, "without the authority"), plain, origin)
	}

	a, b := launch(t, core, "A", trust...), launch(t, core, "B", trust...)
	if f := a.try("signIn", args{"origin": origin, "username": user, "password": "wrong password"}, nil); f == nil {
		t.Fatal("a wrong password signed in")
	}
	if f := a.try("signIn", args{"origin": origin, "username": user, "password": firstPassword}, nil); f == nil || !strings.Contains(f.Message, "web app") {
		t.Fatal("a password an administrator set must be changed first:", f)
	}
	choosePassword(t, plain)
	a.signIn(origin) // makes the account's keys
	b.signIn(origin) // opens them

	// The window signs in, makes a notebook and writes a page; A reads it.
	if window := os.Getenv(windowVar); window != "" {
		cmd := exec.Command(window, "realServer")
		cmd.Env = append(cleanEnv(), "HOME="+private(t), "KYNOTES_WINDOW_LOGIN="+strings.Join([]string{origin, user, password}, "|"),
			"QT_QPA_PLATFORM=offscreen", "QT_QUICK_BACKEND=software", "QT_FORCE_STDERR_LOGGING=1")
		cmd.Env = append(cmd.Env, trust...)
		if screens := os.Getenv("KYNOTES_SCREENS"); screens != "" {
			cmd.Env = append(cmd.Env, "KYNOTES_SCREENS="+filepath.Join(screens, filepath.Base(t.Name())))
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		a.until("the page from the window", func() bool {
			a.try("sync", nil, nil)
			return len(a.list("search", args{"query": "written in the window"})) == 1
		})
		a.call("deleteNotebook", args{"notebook": a.list("notebooks", nil)[0].ID}, nil)
	}

	// A notebook; the server may ask for the password again.
	var book row
	if f := a.try("createNotebook", args{"name": "Garden"}, &book); f != nil {
		if f.Code != "password" {
			t.Fatal(f)
		}
		a.call("createNotebook", args{"name": "Garden", "password": password}, &book)
	}
	// The password again, as the window sends it once the server's time for it has run out.
	if f := a.try("createNotebook", args{"name": "Second", "password": "wrong password"}, nil); f == nil {
		t.Fatal("a wrong password made a notebook")
	}
	var second row
	a.call("createNotebook", args{"name": "Second", "password": password}, &second)
	a.call("deleteNotebook", args{"notebook": second.ID}, nil)

	var section, page row
	a.call("createSection", args{"notebook": book.ID, "name": "Plans", "color": "green"}, &section)
	a.call("createPage", args{"notebook": book.ID, "section": section.ID, "name": "Beds"}, &page)
	a.edit(page.ID, args{"op": "text", "path": "0.0", "text": "Tomatoes by the south wall"})
	a.edit(page.ID, args{"op": "style", "path": "0.0", "start": 0, "end": 8, "style": "bold", "on": true})
	a.edit(page.ID, args{"op": "append", "type": "checkListItem"})
	a.edit(page.ID, args{"op": "text", "path": "0.1", "text": "Buy string"})
	a.edit(page.ID, args{"op": "stroke", "stroke": args{"tool": "pen", "color": "green", "size": 4, "points": []float64{10, 10, 0.5, 60, 40, 0.7}}})
	a.flush()

	// The other device reads it.
	b.until("the page", func() bool {
		b.try("sync", nil, nil)
		books := b.list("notebooks", nil)
		return len(books) == 1 && books[0].Name == "Garden" && len(b.list("search", args{"query": "tomatoes"})) == 1
	})
	folders := b.list("folders", args{"notebook": book.ID})
	pages := b.list("pages", args{"notebook": book.ID, "section": folders[0].ID})
	if folders[0].Title != "Plans" || len(pages) != 1 || pages[0].Title != "Beds" {
		t.Fatal(folders, pages)
	}
	shared := pages[0].ID
	var view struct {
		View struct {
			Blocks  []struct{ Type, Text string }
			Strokes []struct{ Tool, Color string }
		}
	}
	b.call("openPage", args{"id": shared}, &view)
	if v := view.View; len(v.Blocks) != 2 || v.Blocks[0].Text != "Tomatoes by the south wall" || v.Blocks[1].Type != "checkListItem" || len(v.Strokes) != 1 || v.Strokes[0].Color != "green" {
		t.Fatalf("%+v", v)
	}

	t.Run("attachment", func(t *testing.T) {
		a.t, b.t = t, t
		data := bytes.Repeat([]byte("0123456789abcdef"), 400_000) // more than one chunk
		from, to := filepath.Join(private(t), "seeds.txt"), filepath.Join(private(t), "back.txt")
		if err := os.WriteFile(from, data, 0o600); err != nil {
			t.Fatal(err)
		}
		a.call("addFile", args{"id": shared, "path": from}, nil)
		var files []struct {
			ID, Name, Type string
			Size           int64
		}
		b.call("files", args{"id": shared}, &files)
		if len(files) != 1 || files[0].Name != "seeds.txt" || files[0].Size != int64(len(data)) || !strings.HasPrefix(files[0].Type, "text/plain") {
			t.Fatal(files)
		}
		b.call("saveFile", args{"id": shared, "file": files[0].ID, "path": to}, nil)
		if got, err := os.ReadFile(to); err != nil || !bytes.Equal(got, data) {
			t.Fatal("the file came back different", err)
		}
		b.call("removeFile", args{"id": shared, "file": files[0].ID}, nil)
		a.call("files", args{"id": shared}, &files)
		if len(files) != 0 {
			t.Fatal(files)
		}
	})

	t.Run("share link", func(t *testing.T) {
		a.t, b.t = t, t
		var link struct{ URL string }
		a.call("share", args{"id": shared, "days": 1}, &link)
		if !strings.HasPrefix(link.URL, origin+"/") || !strings.Contains(link.URL, "#") {
			t.Fatal(link)
		}
		var links []struct{ ID string }
		a.call("shares", nil, &links)
		if len(links) != 1 {
			t.Fatal(links)
		}
		a.call("revokeShare", args{"id": links[0].ID}, nil)
		a.call("shares", nil, &links)
		if len(links) != 0 {
			t.Fatal(links)
		}
	})

	t.Run("offline edits and a conflict", func(t *testing.T) {
		a.t, b.t, s.t = t, t, t
		s.stop()
		a.edit(shared, args{"op": "text", "path": "0.0", "text": "Beans, says A"})
		b.edit(shared, args{"op": "text", "path": "0.0", "text": "Peas, says B"})
		b.call("rename", args{"id": shared, "name": "Beds 2027"}, nil)
		if a.unsent() == 0 {
			t.Fatal("an offline edit is not kept")
		}
		s.start()
		a.flush()
		b.flush()
		var copies []row
		b.until("the conflicting copy", func() bool {
			copies = b.list("search", args{"query": "peas"})
			return len(copies) == 1
		})
		if got := b.text(shared); !strings.Contains(got, "Beans") {
			t.Fatal("the server's text did not win:", got)
		}
		defer func() {
			if t.Failed() {
				for _, d := range []*device{a, b} {
					t.Log(d.name, d.list("pages", args{"notebook": book.ID, "section": folders[0].ID}), d.text(shared), d.list("search", args{"query": "peas"}), d.events)
				}
			}
		}()
		a.until("both texts, and the title B chose on its copy", func() bool {
			a.try("sync", nil, nil)
			p := a.list("pages", args{"notebook": book.ID, "section": folders[0].ID})
			return len(p) == 2 && len(a.list("search", args{"query": "peas"})) == 1 && strings.Contains(a.text(shared), "Beans") &&
				(p[0].Title == "Beds 2027 (conflicting copy)" || p[1].Title == "Beds 2027 (conflicting copy)")
		})
	})

	t.Run("nothing readable reaches the server or the disk", func(t *testing.T) {
		secrets := []string{"Tomatoes", "Buy string", "Beans", "Peas", "Garden", "Plans", "Beds", password, base64.StdEncoding.EncodeToString([]byte(password))}
		for _, dir := range []string{s.dir, a.dir, b.dir} {
			err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
				if err != nil || !e.Type().IsRegular() {
					return err
				}
				data, err := os.ReadFile(path)
				for _, secret := range secrets {
					if bytes.Contains(data, []byte(secret)) {
						return fmt.Errorf("%q is readable in %s", secret, filepath.Base(path))
					}
				}
				return err
			})
			if err != nil {
				t.Error(err)
			}
		}
		// These devices have no Secret Service, so the account, its keys and its notes are in memory only.
		for _, d := range []*device{a, b} {
			_ = filepath.WalkDir(d.dir, func(path string, e os.DirEntry, err error) error {
				if err != nil || !e.IsDir() {
					t.Error(d.name, "wrote to disk:", path, err)
				}
				return nil
			})
		}
	})

	t.Run("a replaced encryption key", func(t *testing.T) {
		a.t = t
		s.stop()
		a.edit(shared, args{"op": "text", "path": "0.0", "text": "Leeks, not sent yet"})
		unsent := a.unsent()
		s.start()
		replaceKey(t, plain)
		a.until("the end of the session", func() bool {
			f := a.try("sync", nil, nil)
			return f != nil && strings.Contains(f.Message, "session ended")
		})
		again := args{"origin": origin, "username": user, "password": password}
		// The server says that it is the same user. The app opens nothing for the other key and asks.
		for _, how := range []string{"", "nonsense"} {
			again["how"] = how
			if f := a.try("signIn", again, nil); f == nil || f.Code != "identity" {
				t.Fatalf("%q: %+v", how, f)
			}
		}
		if !strings.Contains(a.text(shared), "Leeks") || a.unsent() != unsent {
			t.Fatal("the question changed what is kept")
		}
		again["how"] = "mine"
		a.call("signIn", again, nil)
		a.try("sync", nil, nil)
		if !strings.Contains(a.text(shared), "Leeks") || a.unsent() != unsent || unsent == 0 {
			t.Fatal("the unsent edit is lost", a.unsent(), a.text(shared))
		}
	})

	a.t, b.t, s.t = t, t, t
	for _, d := range []*device{a, b} {
		// No Secret Service answers here, so nobody can say that it holds no earlier sign-in.
		if f := d.try("signOut", nil, nil); f == nil || !strings.HasPrefix(f.Message, "You are signed out, but") {
			t.Fatalf("%s: signOut: %+v", d.name, f)
		}
		var state struct {
			SignedIn         bool
			Username, Origin string
		}
		if d.call("state", nil, &state); state.SignedIn || state.Username != "" || state.Origin != "" {
			t.Fatalf("still signed in: %+v", state)
		}
		if f := d.try("notebooks", nil, nil); f == nil {
			t.Fatal("notebooks can be read after signing out")
		}
	}
}

// refusals is what a released Krotri build must not do, tried without the test's authority.
func refusals(t *testing.T, d *device, plain, secure string) {
	t.Helper()
	var state struct {
		Brand            string
		Hosted, SignedIn bool
	}
	if d.call("state", nil, &state); state.Brand != "krotri" || !state.Hosted {
		t.Fatalf("not a krotri core: %+v", state)
	}
	for origin, why := range map[string]string{
		"":                             "not available yet", // Krotri Account, not the form
		plain:                          "https",
		secure:                         "could not be reached", // an unknown certificate
		"https://notes.krotri.app":     "belongs to Krotri",
		"https://Notes.KROTRI.app.:80": "belongs to Krotri",
	} {
		if f := d.try("signIn", args{"origin": origin, "username": user, "password": password}, nil); f == nil || !strings.Contains(f.Message, why) {
			t.Errorf("%q: %v, not %q", origin, f, why)
		}
	}
	if d.call("state", nil, &state); state.SignedIn {
		t.Fatal("signed in")
	}
}

// secureProxy puts HTTPS in front of the server and returns its address and the file with the
// authority that signed its certificate. Both are gone when the test ends.
func secureProxy(t *testing.T, plain string) (origin, authority string) {
	t.Helper()
	sign := func(tpl, parent *x509.Certificate, public any, by *ecdsa.PrivateKey) []byte {
		tpl.NotBefore, tpl.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
		der, err := x509.CreateCertificate(rand.Reader, tpl, parent, public, by)
		if err != nil {
			t.Fatal(err)
		}
		return der
	}
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "disposable test authority"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER := sign(ca, ca, caKey.Public(), caKey)
	leaf := sign(&x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, ca, key.Public(), caKey)
	authority = filepath.Join(private(t), "authority.pem")
	if err := os.WriteFile(authority, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(plain)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorLog = log.New(io.Discard, "", 0) // the server is stopped on purpose
	srv := httptest.NewUnstartedServer(proxy)
	srv.Config.ErrorLog = proxy.ErrorLog
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	return "https://localhost:" + port, authority
}
