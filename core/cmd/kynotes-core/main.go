// kynotes-core is the app without its window: JSON lines on stdin and stdout, one user, no
// listening socket. It ends when stdin closes.
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/account"
	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/brand"
	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
	"github.com/Busnes-app/kynotes-desktop/core/internal/signin"
)

const syncEvery = 30 * time.Second

type request struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type failure struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

type response struct {
	ID     int64         `json:"id,omitempty"`
	Result any           `json:"result,omitempty"`
	Error  *failure      `json:"error,omitempty"`
	Event  *engine.Event `json:"event,omitempty"`
}

// params is every argument any method takes.
type params struct {
	Notebook string   `json:"notebook"`
	Section  string   `json:"section"`
	Group    string   `json:"group"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Color    string   `json:"color"`
	How      string   `json:"how"`
	Delta    int      `json:"delta"`
	Days     int      `json:"days"`
	File     string   `json:"file"`
	Path     string   `json:"path"`
	Query    string   `json:"query"`
	User     string   `json:"user"`
	Key      string   `json:"key"`
	Origin   string   `json:"origin"`
	Username string   `json:"username"`
	Password string   `json:"password"`
	Edit     doc.Edit `json:"edit"`
}

// State is what the window shows before any notebook.
type State struct {
	Brand      string         `json:"brand"`
	Name       string         `json:"name"`
	Hosted     bool           `json:"hosted"` // Krotri Account comes first, a self-hosted server second
	Version    string         `json:"version"`
	SignedIn   bool           `json:"signedIn"`
	Demo       bool           `json:"demo"`
	Username   string         `json:"username"`
	Origin     string         `json:"origin"`
	Persistent bool           `json:"persistent"` // survives a restart
	Problem    string         `json:"problem"`
	Own        string         `json:"ownFingerprint"`
	Status     *engine.Status `json:"status,omitempty"`
}

type app struct {
	out  *json.Encoder
	outM sync.Mutex

	mu      sync.Mutex
	keeper  *account.Keeper
	engine  *engine.Engine
	account engine.Account
	client  *api.Client
	demo    bool
	stop    context.CancelFunc
	running sync.WaitGroup
	problem string
}

func main() {
	dir := flag.String("data", "", "directory for this account's sealed notes")
	flag.Parse()
	if *dir == "" {
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			base = filepath.Join(home, ".local", "share")
		}
		*dir = filepath.Join(base, account.Service)
	}
	a := &app{out: json.NewEncoder(os.Stdout), keeper: &account.Keeper{Vault: account.Keyring{}, Dir: *dir}}
	a.out.SetEscapeHTML(false)
	a.resume()
	a.serve(os.Stdin)
	a.close()
}

func (a *app) send(r response) {
	a.outM.Lock()
	defer a.outM.Unlock()
	_ = a.out.Encode(r)
}

func (a *app) notify(ev engine.Event) {
	if ev.Kind == "status" {
		// Called without the engine's lock: a renewed session is stored as it is noticed.
		go a.renew()
	}
	a.send(response{Event: &ev})
}

func (a *app) renew() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client != nil && !a.demo {
		a.keeper.Renew(a.client.Session())
	}
}

// Methods that can wait for the server run beside the reader; the rest answer in the order asked,
// so typing is never reordered.
var slow = map[string]bool{"signIn": true, "signOut": true, "sync": true, "createNotebook": true, "renameNotebook": true, "deleteNotebook": true,
	"files": true, "addFile": true, "saveFile": true, "fileData": true, "removeFile": true, "share": true, "shares": true, "revokeShare": true, "trustKey": true, "search": true}

func (a *app) serve(in io.Reader) {
	r := bufio.NewReaderSize(in, 1<<16)
	var calls sync.WaitGroup
	defer calls.Wait()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var q request
		if json.Unmarshal(line, &q) != nil {
			continue
		}
		if slow[q.Method] {
			calls.Go(func() { a.answer(ctx, q) })
		} else {
			a.answer(ctx, q)
		}
	}
}

func (a *app) answer(ctx context.Context, q request) {
	var p params
	if len(q.Params) > 0 {
		if err := json.Unmarshal(q.Params, &p); err != nil {
			a.send(response{ID: q.ID, Error: &failure{Message: "invalid request"}})
			return
		}
	}
	result, err := a.call(ctx, q.Method, p)
	if err != nil {
		f := &failure{Message: err.Error()}
		var refusal *api.Error
		switch {
		case errors.Is(err, engine.StepUpNeeded):
			f.Code = "password"
		case errors.Is(err, engine.ErrGone):
			f.Code = "gone"
		case api.Offline(err) && !errors.As(err, &refusal):
			f.Code, f.Message = "offline", "The server could not be reached."
		}
		a.send(response{ID: q.ID, Error: f})
		return
	}
	if result == nil {
		result = map[string]any{}
	}
	a.send(response{ID: q.ID, Result: result})
}

func (a *app) state() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := State{Brand: brand.ID, Name: brand.Name(), Hosted: brand.HostedOrigin() != "", Version: brand.Version,
		SignedIn: a.engine != nil && !a.demo, Demo: a.demo, Persistent: a.keeper.Persistent() && !a.demo, Problem: a.problem}
	if a.engine != nil {
		s.Username, s.Origin, s.Own = a.account.Username, a.account.Origin, a.engine.OwnFingerprint()
		st := a.engine.Status()
		s.Status = &st
	}
	return s
}

// resume opens the account kept from last time.
func (a *app) resume() {
	acc, session, err := a.keeper.Load()
	switch {
	case err != nil:
		a.problem = "Your system's password store did not answer, so a saved sign-in cannot be opened. If you sign in now, you stay signed in only until you close the app."
		fmt.Fprintln(os.Stderr, "kynotes-core: Secret Service:", err)
	case acc != nil:
		c, err := api.New(acc.Origin, session)
		if err == nil {
			err = a.open(*acc, c)
		}
		if err != nil {
			a.problem = err.Error()
		}
	}
}

// open starts the kept account's engine.
func (a *app) open(acc engine.Account, c *api.Client) error {
	st, trust, save, err := a.keeper.Open()
	if err != nil {
		return err
	}
	e, err := engine.New(engine.Options{Client: c, Account: acc, Store: st, Trust: trust, SaveTrust: save, Notify: a.notify})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.engine, a.account, a.client, a.demo, a.stop, a.problem = e, acc, c, false, cancel, ""
	if !a.keeper.Persistent() {
		a.problem = "Your system has no password store running, so nothing is saved on this device. You will have to sign in again after closing the app, and changes that have not synced by then are lost."
	}
	a.mu.Unlock()
	a.running.Go(func() { e.Run(ctx, syncEvery) })
	return nil
}

func (a *app) close() {
	a.mu.Lock()
	e, stop := a.engine, a.stop
	a.engine, a.client, a.stop, a.demo, a.account, a.problem = nil, nil, nil, false, engine.Account{}, ""
	a.mu.Unlock()
	if e != nil {
		e.Close()
	}
	if stop != nil {
		stop()
	}
	a.running.Wait()
}

func (a *app) signIn(ctx context.Context, p params) error {
	var method signin.Method = signin.Password{Origin: p.Origin, Username: p.Username, Password: p.Password}
	if brand.HostedOrigin() != "" && p.Origin == "" {
		method = signin.Hosted{}
	}
	got, err := method.SignIn(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	other := a.engine != nil && !a.demo && (a.account.UserID != got.Account.UserID || a.account.Origin != got.Account.Origin)
	a.mu.Unlock()
	if other {
		_ = got.Client.Logout(ctx)
		return errors.New("Another account is signed in here. Sign it out first.")
	}
	a.close()
	if err := a.keeper.Keep(got.Account, got.Client.Session()); err != nil {
		return err
	}
	return a.open(got.Account, got.Client)
}

func (a *app) signOut(ctx context.Context) error {
	a.mu.Lock()
	c, demo := a.client, a.demo
	a.mu.Unlock()
	a.close()
	if demo {
		return nil
	}
	if c != nil {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_ = c.Logout(ctx) // offline: the session ends by itself on the server
	}
	return a.keeper.Forget()
}

func (a *app) call(ctx context.Context, method string, p params) (any, error) {
	switch method {
	case "state":
		return a.state(), nil
	case "checkServer": // asked while the address is typed, before there is a password; sends nothing
		_, err := signin.SelfHosted(p.Origin)
		return map[string]bool{"krotri": errors.Is(err, signin.ErrKrotriAddress)}, nil
	case "signIn":
		return nil, a.signIn(ctx, p)
	case "signOut":
		return nil, a.signOut(ctx)
	case "demo":
		a.mu.Lock()
		busy := a.engine != nil
		a.mu.Unlock()
		if busy {
			return nil, errors.New("Sign out first.")
		}
		e, err := engine.Demo(brand.Name(), a.notify)
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.engine, a.demo, a.account = e, true, engine.Account{Username: engine.DemoUser}
		return nil, nil
	}
	a.mu.Lock()
	e, c, user := a.engine, a.client, a.account.Username
	a.mu.Unlock()
	if e == nil {
		return nil, errors.New("not signed in")
	}
	made := func(id string, err error) (any, error) { return map[string]string{"id": id}, err }
	switch method {
	case "status":
		return e.Status(), nil
	case "sync":
		return nil, e.Sync(ctx, false)
	case "unsent":
		return map[string]int{"count": e.Unsent()}, nil
	case "notebooks":
		return e.Notebooks(), nil
	case "folders":
		return e.Folders(p.Notebook), nil
	case "pages":
		return e.Pages(p.Notebook, p.Section), nil
	case "search":
		return e.Search(p.Query), nil

	case "createNotebook":
		if p.Password != "" && c != nil {
			if err := signin.StepUp(ctx, c, user, p.Password); err != nil {
				return nil, err
			}
		}
		return made(e.CreateNotebook(ctx, p.Name))
	case "renameNotebook":
		return nil, e.RenameNotebook(ctx, p.Notebook, p.Name)
	case "deleteNotebook":
		return nil, e.DeleteNotebook(ctx, p.Notebook)
	case "createPage":
		return made(e.CreatePage(p.Notebook, p.Section, p.Name))
	case "createSection":
		return made(e.CreateSection(p.Notebook, p.Group, p.Name, p.Color))
	case "createGroup":
		return made(e.CreateGroup(p.Notebook, p.Group, p.Name, p.Color))
	case "rename":
		return nil, e.Rename(p.ID, p.Name)
	case "color":
		return nil, e.SetColor(p.ID, p.Color)
	case "movePage":
		return nil, e.MovePage(p.ID, p.Section)
	case "shiftPage":
		return nil, e.ShiftPage(p.ID, p.How)
	case "moveFolder":
		return nil, e.MoveFolder(p.ID, p.Group)
	case "shiftFolder":
		return nil, e.ShiftFolder(p.ID, p.Delta)
	case "delete":
		return nil, e.Delete(p.ID)
	case "discard":
		e.Discard(p.ID)
		return nil, nil

	case "openPage":
		return e.OpenPage(p.ID)
	case "edit":
		return e.EditPage(p.ID, p.Edit)
	case "undo", "redo":
		return e.Undo(p.ID, method == "redo")
	case "pageText":
		text, err := e.PageText(p.ID)
		return map[string]string{"text": text}, err
	case "exportText":
		_, data, err := e.Export(p.ID)
		if err != nil {
			return nil, err
		}
		return nil, os.WriteFile(p.Path, data, 0o644)
	case "exportName":
		name, _, err := e.Export(p.ID)
		return map[string]string{"name": name}, err

	case "files":
		return e.Files(ctx, p.ID)
	case "addFile":
		data, err := readFile(p.Path)
		if err != nil {
			return nil, err
		}
		kind := mime.TypeByExtension(filepath.Ext(p.Path))
		if kind == "" {
			kind = http.DetectContentType(data)
		}
		return e.AddFile(ctx, p.ID, filepath.Base(p.Path), kind, data)
	case "saveFile":
		_, data, err := e.ReadFile(ctx, p.ID, p.File)
		if err != nil {
			return nil, err
		}
		return nil, os.WriteFile(p.Path, data, 0o644)
	case "fileData":
		f, data, err := e.ReadFile(ctx, p.ID, p.File)
		if err != nil {
			return nil, err
		}
		return map[string]string{"name": f.Name, "data": base64.StdEncoding.EncodeToString(data)}, nil
	case "removeFile":
		return nil, e.RemoveFile(ctx, p.ID, p.File)

	case "share":
		url, err := e.Share(ctx, p.ID, p.Days)
		return map[string]string{"url": url}, err
	case "shares":
		return e.Shares(ctx)
	case "revokeShare":
		return nil, e.RevokeShare(ctx, p.ID)

	case "colleagues":
		return e.Colleagues(), nil
	case "verify":
		return nil, e.Verify(p.User, p.Key)
	case "trustKey":
		return nil, e.TrustNewKey(ctx, p.User, p.Key)
	}
	return nil, fmt.Errorf("unknown method %q", method)
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("That file could not be read.")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("That file could not be read.")
	}
	data, err := io.ReadAll(io.LimitReader(f, engine.MaxAttachment+1))
	if err != nil {
		return nil, errors.New("That file could not be read.")
	}
	return data, nil // AddFile refuses one that is too large
}
