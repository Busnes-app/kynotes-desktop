//go:build kynotes_loopback

package engine

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/store"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

// fake is the part of KyNotes-server the engine talks to, with the server's own rules for
// versions, idempotency keys, conflicts and generations. internal/realserver runs the same client
// against the real one.
type fake struct {
	t  *testing.T
	mu sync.Mutex
	n  int

	people     map[string]*person
	containers map[string]*fakeBook
	objects    map[string]*fakeObject
	idem       map[string]func(http.ResponseWriter)
	conflicts  map[string]bool // open
	files      map[string][]byte
	metas      map[string]string
	attached   map[string][]string
	upload     []byte
	shares     map[string]string

	unlisted bool   // the list of notebooks is empty
	down     bool   // refuse connections
	dropping bool   // do saves, but lose every answer
	refuse   int    // status for the next save
	refusals int    // or for this many
	hide     string // an object the server does not find
	listing  func() // runs while a list is on its way
	onSave   func() // runs before the next save is looked at
}

type person struct {
	id, device      string
	private, public []byte
	shown           string // identity key the server shows, base64
}

type fakeBook struct {
	id, meta                        string
	metaVersion, generation, shared int64
	seq                             int64
	roles                           map[string]string
	envelopes                       []api.Envelope
	deleted                         bool
	answer                          int // status for questions about it alone; 0 is an honest answer
}

type fakeObject struct {
	container           string
	body                []byte
	version, generation int64
	seq                 int64
	deleted             bool
}

func (f *fake) mint(prefix string) string {
	f.n++
	return prefix + "_" + fmt.Sprintf("%026d", f.n)
}

func newFake(t *testing.T) *fake {
	return &fake{t: t, people: map[string]*person{}, containers: map[string]*fakeBook{}, objects: map[string]*fakeObject{},
		idem: map[string]func(http.ResponseWriter){}, conflicts: map[string]bool{}, files: map[string][]byte{}, metas: map[string]string{}, attached: map[string][]string{}, shares: map[string]string{}}
}

func (f *fake) person() *person {
	private, public, err := teamkeys.GeneratePQIdentity(nil)
	if err != nil {
		f.t.Fatal(err)
	}
	p := &person{id: f.mint("usr"), device: f.mint("dev"), private: private, public: public, shown: b64(public)}
	f.people[p.id] = p
	return p
}

const fakeOrg = "org_00000000000000000000000001"

func (p *person) account(origin string) Account {
	return Account{Origin: origin, UserID: p.id, Username: "u-" + p.id, OrgID: fakeOrg, DeviceID: p.device, Private: p.private}
}

// engine signs a person in on a new device.
func (f *fake) engine(srv *httptest.Server, p *person, st Records, trust *Trust) (*Engine, *[]Event) {
	c, err := api.NewSelfHosted(srv.URL, api.Session{Cookie: p.id, CSRF: "c"})
	if err != nil {
		f.t.Fatal(err)
	}
	if st == nil {
		st = store.Memory()
	}
	var mu sync.Mutex
	events := &[]Event{}
	e, err := New(Options{Client: c, Account: p.account(srv.URL), Store: st, Trust: trust, Notify: func(ev Event) { mu.Lock(); *events = append(*events, ev); mu.Unlock() }})
	if err != nil {
		f.t.Fatal(err)
	}
	return e, events
}

// share adds a person to a notebook and wraps every key the sender can open for them.
func (f *fake) share(from *Engine, sender, to *person, container, role string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b := f.containers[container]
	b.roles[to.id] = role
	for g, key := range from.books[container].ring {
		env, err := teamkeys.SealPQEnvelope(key, to.public, fakeOrg, container, uint32(g), to.device, sender.private, sender.device)
		if err != nil {
			f.t.Fatal(err)
		}
		b.envelopes = append(b.envelopes, api.Envelope{DeviceID: to.device, KeyGeneration: g, Alg: teamkeys.PQEnvelopeAlg, Envelope: b64(env)})
	}
}

func (f *fake) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return srv
}

func fail(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"error":{"code":%q,"message":"refused"}}`, code)
}

func reply(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }

// set changes the server between requests.
func (f *fake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fake) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if hook := f.onSave; hook != nil && r.Method == "PUT" {
		f.onSave = nil
		f.mu.Unlock()
		hook()
		f.mu.Lock()
	}
	defer f.mu.Unlock()
	if f.down {
		panic(http.ErrAbortHandler)
	}
	ck, err := r.Cookie("kynotes_session")
	if err != nil || f.people[ck.Value] == nil {
		fail(w, 401, "unauthenticated")
		return
	}
	who := ck.Value
	part := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	at := func(i int) string {
		if i < len(part) {
			return part[i]
		}
		return ""
	}
	var in map[string]any
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		json.NewDecoder(r.Body).Decode(&in)
	}
	if b := f.containers[at(1)]; at(0) == "containers" && at(1) != "" {
		if b == nil || b.roles[who] == "" {
			fail(w, 404, "not_found")
			return
		}
		if b.answer != 0 {
			fail(w, b.answer, "broken")
			return
		}
	}
	if at(0) == "objects" && at(1) == f.hide && f.hide != "" {
		fail(w, 404, "not_found")
		return
	}
	switch route := r.Method + " " + at(0) + "/" + at(2); route {
	case "GET containers/":
		if f.listing != nil {
			f.listing()
		}
		out := []api.Container{}
		for _, b := range f.containers {
			if b.roles[who] != "" && !b.deleted && !f.unlisted {
				out = append(out, api.Container{ID: b.id, Kind: "workbook", MetaCiphertext: b.meta, MetaVersion: b.metaVersion, KeyGeneration: b.generation, SharedGeneration: b.shared})
			}
		}
		reply(w, out)
	case "POST containers/":
		b := &fakeBook{id: f.mint("cnt"), generation: 1, seq: 1, roles: map[string]string{who: "owner"}}
		f.containers[b.id] = b
		reply(w, api.Container{ID: b.id, KeyGeneration: 1})
	case "PATCH containers/":
		b := f.containers[at(1)]
		b.meta, b.metaVersion = in["metaCiphertext"].(string), b.metaVersion+1
		reply(w, map[string]any{})
	case "DELETE containers/":
		f.erase(at(1))
		w.WriteHeader(204)
	case "GET containers/members":
		out := []api.Member{}
		for id, role := range f.containers[at(1)].roles {
			out = append(out, api.Member{UserID: id, Username: "u-" + id, Role: role})
		}
		reply(w, out)
	case "GET users/identity":
		p := f.people[at(1)]
		reply(w, api.Identity{DeviceID: p.device, PublicKey: p.shown, OrgID: fakeOrg})
	case "GET containers/envelopes":
		reply(w, f.containers[at(1)].envelopes)
	case "POST containers/key-rotations":
		b := f.containers[at(1)]
		raw, _ := json.Marshal(in["envelopes"])
		var envs []api.Envelope
		json.Unmarshal(raw, &envs)
		b.generation++
		if b.shared == 0 {
			b.shared = b.generation
		}
		b.envelopes = append(b.envelopes, envs...)
		reply(w, map[string]any{"keyGeneration": b.generation})
	case "GET containers/changes":
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		out := api.Changes{NextCursor: r.URL.Query().Get("since")}
		for id, o := range f.objects {
			if o.container == at(1) && o.seq > since {
				out.Changes = append(out.Changes, api.Change{ID: id, Kind: "object", ChangeSeq: o.seq, Deleted: o.deleted})
			}
		}
		out.NextCursor = strconv.FormatInt(f.containers[at(1)].seq, 10)
		reply(w, out)
	case "POST containers/objects":
		b := f.containers[at(1)]
		b.seq++
		id := f.mint("obj")
		f.objects[id] = &fakeObject{container: b.id, seq: b.seq}
		reply(w, map[string]any{"id": id})
	case "GET objects/":
		o := f.objects[at(1)]
		if o == nil || o.deleted || o.version == 0 {
			fail(w, 404, "not_found")
			return
		}
		w.Header().Set("X-Kynotes-Version", strconv.FormatInt(o.version, 10))
		w.Header().Set("X-Kynotes-Key-Generation", strconv.FormatInt(o.generation, 10))
		w.Write(o.body)
	case "DELETE objects/":
		if o := f.objects[at(1)]; o != nil {
			b := f.containers[o.container]
			b.seq++
			o.deleted, o.seq = true, b.seq
		}
		w.WriteHeader(204)
	case "PUT objects/":
		f.save(w, r, who, at(1))
	case "POST conflicts/resolve":
		if !f.conflicts[at(1)] {
			fail(w, 404, "not_found")
			return
		}
		delete(f.conflicts, at(1))
		w.WriteHeader(204)
	case "POST containers/uploads":
		f.upload = nil
		reply(w, api.Upload{UploadID: "upl_1", ChunkBytes: 1000})
	case "PATCH uploads/":
		b, _ := io.ReadAll(r.Body)
		f.upload = append(f.upload, b...)
	case "POST uploads/finalize":
		id := f.mint("att")
		f.files[id], f.metas[id] = f.upload, in["metadataCiphertext"].(string)
		reply(w, api.Finalized{AttachmentID: id})
	case "POST objects/attachments":
		if int64(in["objectVersion"].(float64)) != f.objects[at(1)].version {
			fail(w, 409, "version_conflict")
			return
		}
		f.attached[at(1)] = append(f.attached[at(1)], in["attachmentId"].(string))
		w.WriteHeader(204)
	case "GET objects/attachments":
		out := []api.Attachment{}
		for _, id := range f.attached[at(1)] {
			out = append(out, api.Attachment{ID: id, Bytes: int64(len(f.files[id])), MetadataCiphertext: f.metas[id], KeyGeneration: 2})
		}
		reply(w, out)
	case "GET attachments/":
		w.Write(f.files[at(1)])
	case "POST share-links/":
		f.shares["token-token-token-1"] = in["ciphertext"].(string)
		reply(w, api.ShareLink{ID: "shl_1", Token: "token-token-token-1"})
	default:
		f.t.Error("the fake does not know", route)
		fail(w, 500, "internal")
	}
}

// erase deletes a notebook as the server does: its members stay members, its objects are marked.
func (f *fake) erase(id string) {
	b := f.containers[id]
	b.deleted = true
	for _, o := range f.objects {
		if o.container == id {
			b.seq++
			o.deleted, o.seq = true, b.seq
		}
	}
}

func (f *fake) save(w http.ResponseWriter, r *http.Request, who, id string) {
	o := f.objects[id]
	if o == nil || o.deleted {
		fail(w, 404, "not_found")
		return
	}
	if f.refuse != 0 {
		status := f.refuse
		if f.refusals--; f.refusals <= 0 {
			f.refuse = 0
		}
		fail(w, status, "forbidden")
		return
	}
	b := f.containers[o.container]
	if role := b.roles[who]; role != "owner" && role != "admin" && role != "editor" {
		fail(w, 403, "forbidden")
		return
	}
	if g, _ := strconv.ParseInt(r.Header.Get("X-Kynotes-Key-Generation"), 10, 64); g != b.generation {
		fail(w, 409, "already_exists")
		return
	}
	idem := who + r.Header.Get("Idempotency-Key")
	if f.dropping {
		defer panic(http.ErrAbortHandler)
	}
	if again := f.idem[idem]; again != nil {
		again(w)
		return
	}
	body, _ := io.ReadAll(r.Body)
	base, _ := strconv.ParseInt(r.Header.Get("X-Kynotes-Base-Version"), 10, 64)
	b.seq++
	var answer func(http.ResponseWriter)
	if base != o.version {
		cfl, live := f.mint("cfl"), o.version
		f.conflicts[cfl] = true
		answer = func(w http.ResponseWriter) {
			w.WriteHeader(409)
			fmt.Fprintf(w, `{"error":{"code":"version_conflict","message":"stale"},"currentVersion":%d,"conflictId":%q}`, live, cfl)
		}
	} else {
		o.version++
		o.body, o.seq, o.generation = body, b.seq, b.generation
		version := o.version
		answer = func(w http.ResponseWriter) { reply(w, map[string]any{"version": version}) }
	}
	f.idem[idem] = answer
	answer(w)
}

func randomKey() []byte {
	k := make([]byte, 32)
	rand.Read(k)
	return k
}
