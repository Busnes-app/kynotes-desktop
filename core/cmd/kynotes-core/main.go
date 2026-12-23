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

	turn sync.Mutex // signing in, signing out and the demo come one after the other

	mu      sync.Mutex
	keeper  *account.Keeper
	engine  *engine.Engine
	account engine.Account
	client  *api.Client
	demo    bool
	life    context.Context // ends with the engine
	stop    context.CancelFunc
	running sync.WaitGroup // everything that uses the engine: its sync and the calls in progress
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
var slow = map[string]bool{"signIn": true, "signOut": true, "demo": true, "sync": true, "createNotebook": true, "renameNotebook": true, "deleteNotebook": true,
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
	var result any
	var err error
	if changesAccount[q.Method] {
		result, err = a.change(ctx, q.Method, p)
	} else if s := a.enter(ctx); s != nil {
		defer s.leave() // after the answer is out
		result, err = a.call(s, q.Method, p)
	} else {
		err = errors.New("not signed in")
	}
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
	case errors.Is(err, account.ErrLeftBehind):
		a.problem = "You signed out earlier, but your system's password store may still hold that sign-in. It is not used, and this app tries to delete it at every start. If the store does not answer and you sign in now, you stay signed in only until you close the app."
		fmt.Fprintln(os.Stderr, "kynotes-core: Secret Service: the item of an ended sign-in could not be deleted")
	case err != nil:
		a.problem = "Your system's password store did not answer, so a saved sign-in cannot be opened. If you sign in now, you stay signed in only until you close the app."
		fmt.Fprintln(os.Stderr, "kynotes-core: Secret Service:", err)
	case acc != nil:
		c, err := api.NewSelfHosted(acc.Origin, session)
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
	a.engine, a.account, a.client, a.demo, a.life, a.stop, a.problem = e, acc, c, false, ctx, cancel, ""
	if !a.keeper.Persistent() {
		a.problem = "Your system has no password store running, so nothing is saved on this device. You will have to sign in again after closing the app, and changes that have not synced by then are lost."
	}
	a.mu.Unlock()
	a.running.Go(func() { e.Run(ctx, syncEvery) })
	return nil
}

// close ends the account's engine. When it returns, every call that used the engine has been
// answered and its last event is out: nothing of this account can follow, on screen or on disk.
func (a *app) close() {
	a.mu.Lock()
	e, stop := a.engine, a.stop
	a.engine, a.client, a.life, a.stop, a.demo, a.account, a.problem = nil, nil, nil, nil, false, engine.Account{}, ""
	a.mu.Unlock()
	if e == nil {
		return
	}
	stop()
	a.running.Wait()
	e.Close()
}

// session is one call's hold on the engine that was current when it came in.
type session struct {
	context.Context // ends with the call or the engine
	engine          *engine.Engine
	client          *api.Client
	username        string
	leave           func()
}

func (a *app) enter(ctx context.Context) *session {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.engine == nil {
		return nil
	}
	a.running.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(a.life, cancel)
	return &session{ctx, a.engine, a.client, a.account.Username, func() { unhook(); cancel(); a.running.Done() }}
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
	return a.start(ctx, got.Account, got.Client)
}

// start keeps a new sign-in and opens it.
func (a *app) start(ctx context.Context, acc engine.Account, c *api.Client) error {
	a.close()
	known := a.keeper.Holds(acc)
	if err := a.keeper.Keep(acc, c.Session()); err != nil {
		_ = c.Logout(ctx) // nobody holds this session any more
		return err
	}
	err := a.open(acc, c)
	if err != nil && !known { // a sign-in that failed must not come back at the next start
		_ = c.Logout(ctx)
		err = errors.Join(err, a.keeper.Forget())
	}
	return err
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
	if err := a.keeper.Forget(); err != nil {
		a.mu.Lock()
		err = fmt.Errorf("You are signed out, but not everything could be deleted. %w", err)
		a.problem = err.Error()
		a.mu.Unlock()
		return err
	}
	return nil
}

func (a *app) startDemo() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.engine != nil {
		return errors.New("Sign out first.")
	}
	e, err := engine.Demo(brand.Name(), a.notify)
	if err != nil {
		return err
	}
	a.engine, a.demo, a.account = e, true, engine.Account{Username: engine.DemoUser}
	a.life, a.stop = context.WithCancel(context.Background())
	return nil
}

// The methods that work without an account, or end one.
var changesAccount = map[string]bool{"state": true, "checkServer": true, "signIn": true, "signOut": true, "demo": true}

func (a *app) change(ctx context.Context, method string, p params) (any, error) {
	switch method {
	case "state":
		return a.state(), nil
	case "checkServer": // asked while the address is typed, before there is a password; sends nothing
		_, err := api.SelfHosted(p.Origin)
		return map[string]bool{"krotri": errors.Is(err, api.ErrKrotriAddress)}, nil
	}
	a.turn.Lock()
	defer a.turn.Unlock()
	// The window may have asked for the state while the account was changing; it asks once more.
	defer a.send(response{Event: &engine.Event{Kind: "session"}})
	switch method {
	case "signIn":
		return nil, a.signIn(ctx, p)
	case "signOut":
		return nil, a.signOut(ctx)
	default:
		return nil, a.startDemo()
	}
}

func (a *app) call(ctx *session, method string, p params) (any, error) {
	e, c, user := ctx.engine, ctx.client, ctx.username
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
