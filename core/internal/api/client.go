// Package api is the HTTP client for KyNotes-server. Every request goes through do: TLS floor, no
// redirects, bounded reads. Answers are untrusted input.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/keyprotocol"
)

const (
	maxJSON       = 16 << 20
	maxObject     = 16 << 20
	maxAttachment = 64 << 20
	maxShare      = 12 << 20
)

// Error is a refusal from the server.
type Error struct {
	Status         int
	Code           string
	Message        string
	ConflictID     string
	CurrentVersion int64
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("the server answered %d %s", e.Status, e.Code)
}

// Status returns the HTTP status of a server refusal, or 0 for anything else.
func Status(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// Offline reports whether err means the server could not be reached or asked to be left alone, so
// the same request may work later.
func Offline(err error) bool {
	if err == nil {
		return false
	}
	var u *url.Error
	s := Status(err)
	return errors.As(err, &u) || s >= 500 || s == http.StatusTooManyRequests || errors.Is(err, io.ErrUnexpectedEOF)
}

// Session is what the server gave this app at sign-in.
type Session struct {
	Cookie string `json:"cookie"`
	CSRF   string `json:"csrf"`
}

// ErrSignedOut: this client was used after Logout.
var ErrSignedOut = errors.New("This sign-in has ended.")

// Client talks to one origin, signed in or not, until Logout. NewSelfHosted makes one.
type Client struct {
	origin string
	hc     *http.Client

	mu      sync.Mutex
	session Session
	ended   bool
}

func newClient(origin string, s Session) *Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = tlsConfig()
	t.ForceAttemptHTTP2 = true
	return &Client{origin: origin, session: s, hc: &http.Client{
		Transport:     t,
		Timeout:       2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Origin is the server's address in its one spelling.
func (c *Client) Origin() string { return c.origin }

func (c *Client) Session() Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session
}

type request struct {
	method, path string
	body         []byte
	binary       bool
	header       map[string]string
	limit        int64
}

func (c *Client) do(ctx context.Context, r request) ([]byte, http.Header, error) {
	c.mu.Lock()
	s, ended := c.session, c.ended
	c.mu.Unlock()
	if ended {
		return nil, nil, ErrSignedOut
	}
	req, err := http.NewRequestWithContext(ctx, r.method, c.origin+r.path, bytes.NewReader(r.body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if r.limit == 0 {
		r.limit = maxJSON
	} else {
		req.Header.Set("Accept", "application/octet-stream")
	}
	if s.Cookie != "" {
		req.AddCookie(&http.Cookie{Name: "kynotes_session", Value: s.Cookie})
	}
	if r.method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		if r.binary {
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		req.Header.Set("X-Kynotes-Key-Scheme", "shared-v2")
		if s.CSRF != "" {
			req.AddCookie(&http.Cookie{Name: "csrf_token", Value: s.CSRF})
			req.Header.Set("X-CSRF-Token", s.CSRF)
		}
	}
	for k, v := range r.header {
		req.Header.Set(k, v)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, r.limit+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read the server's answer: %w", io.ErrUnexpectedEOF)
	}
	if int64(len(body)) > r.limit {
		return nil, nil, errors.New("the server's answer is too large")
	}
	c.keep(res.Cookies(), s)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, nil, refusal(res.StatusCode, body)
	}
	return body, res.Header, nil
}

// keep follows the session cookies in an answer: set, renewed or deleted. An answer to an older
// session than the one now held is dropped, and so is one that arrives after Logout.
func (c *Client) keep(cookies []*http.Cookie, sent Session) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended || c.session != sent {
		return
	}
	for _, ck := range cookies {
		value := ck.Value
		if ck.MaxAge < 0 || ck.MaxAge == 0 && !ck.Expires.IsZero() && !ck.Expires.After(time.Now()) {
			value = "" // the server deletes it
		}
		switch ck.Name {
		case "kynotes_session":
			c.session.Cookie = value
		case "csrf_token":
			c.session.CSRF = value
		}
	}
}

func refusal(status int, body []byte) error {
	var v struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		ConflictID     string `json:"conflictId"`
		CurrentVersion int64  `json:"currentVersion"`
	}
	_ = json.Unmarshal(body, &v)
	return &Error{Status: status, Code: v.Error.Code, Message: v.Error.Message, ConflictID: v.ConflictID, CurrentVersion: v.CurrentVersion}
}

func (c *Client) json(ctx context.Context, method, path string, in, out any) error {
	r := request{method: method, path: path}
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		r.body = b
	}
	body, _, err := c.do(ctx, r)
	if err != nil || out == nil || len(body) == 0 { // 204
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("the server's answer could not be read")
	}
	return nil
}

func esc(s string) string { return url.PathEscape(s) }

// User is the signed-in account.
type User struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	AccountKind string `json:"accountKind"`
}

// Identity is an account's encryption identity as the server stores it.
type Identity struct {
	DeviceID          string `json:"deviceId"`
	OrgID             string `json:"orgId"`
	PublicKey         string `json:"publicKey"`
	WrapAlg           string `json:"wrapAlg"`
	WrappedPrivateKey string `json:"wrappedPrivateKey"`
}

type SSOConfig struct {
	Enabled bool `json:"enabled"`
	Hosted  bool `json:"hosted"`
}

func (c *Client) SSOConfig(ctx context.Context) (v SSOConfig, err error) {
	err = c.json(ctx, "GET", "/api/v1/auth/sso-config", nil, &v)
	return v, err
}

type LoginParams struct {
	LoginSalt  string `json:"loginSalt"`
	Iterations int    `json:"iterations"`
}

func (c *Client) LoginParams(ctx context.Context, username string) (v LoginParams, err error) {
	err = c.json(ctx, "POST", "/api/v1/auth/login-params", map[string]string{"username": username}, &v)
	return v, err
}

type Login struct {
	User                   User      `json:"user"`
	PasswordChangeRequired bool      `json:"passwordChangeRequired"`
	Identity               *Identity `json:"identity"`
}

func (c *Client) Login(ctx context.Context, username, authSecret string) (v Login, err error) {
	err = c.json(ctx, "POST", "/api/v1/auth/login", map[string]string{"username": username, "authSecret": authSecret}, &v)
	if err == nil && c.Session().Cookie == "" {
		err = errors.New("the server did not start a session")
	}
	return v, err
}

// Logout ends the session on the server, and in this client whatever the server answers or when it
// cannot be reached. The client is of no use afterwards: every later request is ErrSignedOut.
func (c *Client) Logout(ctx context.Context) error {
	err := c.json(ctx, "POST", "/api/v1/auth/logout", nil, nil)
	c.mu.Lock()
	c.session, c.ended = Session{}, true
	c.mu.Unlock()
	c.hc.CloseIdleConnections()
	return err
}

// StepUp proves the password again. The answer carries the account's identity when it has one.
func (c *Client) StepUp(ctx context.Context, authSecret string) (*Identity, error) {
	var v struct {
		Identity *Identity `json:"identity"`
	}
	err := c.json(ctx, "POST", "/api/v1/auth/step-up", map[string]string{"authSecret": authSecret}, &v)
	return v.Identity, err
}

func (c *Client) PutIdentity(ctx context.Context, publicKey, wrapAlg, wrapped string) (v Identity, err error) {
	err = c.json(ctx, "PUT", "/api/v1/me/identity", map[string]string{"publicKey": publicKey, "wrapAlg": wrapAlg, "wrappedPrivateKey": wrapped}, &v)
	return v, err
}

func (c *Client) UserIdentity(ctx context.Context, userID string) (*Identity, error) {
	var v Identity
	err := c.json(ctx, "GET", "/api/v1/users/"+esc(userID)+"/identity", nil, &v)
	if Status(err) == http.StatusNotFound {
		return nil, nil
	}
	return &v, err
}

type Container struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	MetaCiphertext   string `json:"metaCiphertext"`
	MetaVersion      int64  `json:"metaVersion"`
	KeyGeneration    int64  `json:"keyGeneration"`
	SharedGeneration int64  `json:"sharedGeneration"`
}

func (c *Client) Containers(ctx context.Context) (v []Container, err error) {
	err = c.json(ctx, "GET", "/api/v1/containers", nil, &v)
	return v, err
}

func (c *Client) CreateContainer(ctx context.Context) (v Container, err error) {
	err = c.json(ctx, "POST", "/api/v1/containers", map[string]string{"kind": "workbook"}, &v)
	return v, err
}

func (c *Client) PatchContainer(ctx context.Context, id, meta string, base, generation int64) error {
	return c.json(ctx, "PATCH", "/api/v1/containers/"+esc(id), map[string]any{"metaCiphertext": meta, "baseVersion": base, "keyGeneration": generation}, nil)
}

func (c *Client) DeleteContainer(ctx context.Context, id string) error {
	return c.json(ctx, "DELETE", "/api/v1/containers/"+esc(id), nil, nil)
}

type Member struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

func (c *Client) Members(ctx context.Context, id string) (v []Member, err error) {
	err = c.json(ctx, "GET", "/api/v1/containers/"+esc(id)+"/members", nil, &v)
	return v, err
}

type Envelope struct {
	DeviceID      string `json:"deviceId"`
	KeyGeneration int64  `json:"keyGeneration"`
	Alg           string `json:"alg"`
	Envelope      string `json:"envelope"`
}

func (c *Client) Envelopes(ctx context.Context, id string) (v []Envelope, err error) {
	err = c.json(ctx, "GET", "/api/v1/containers/"+esc(id)+"/envelopes", nil, &v)
	return v, err
}

func (c *Client) RotateKeys(ctx context.Context, id string, expected int64, envs []Envelope) (int64, error) {
	var v struct {
		KeyGeneration int64 `json:"keyGeneration"`
	}
	err := c.json(ctx, "POST", "/api/v1/containers/"+esc(id)+"/key-rotations", map[string]any{"expectedGeneration": expected, "envelopes": envs}, &v)
	return v.KeyGeneration, err
}

type Change struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	ChangeSeq int64  `json:"changeSeq"`
	Deleted   bool   `json:"deleted"`
}

type Changes struct {
	Changes    []Change `json:"changes"`
	NextCursor string   `json:"nextCursor"`
	HasMore    bool     `json:"hasMore"`
}

func (c *Client) Changes(ctx context.Context, id, since string) (v Changes, err error) {
	err = c.json(ctx, "GET", "/api/v1/containers/"+esc(id)+"/changes?limit=1000&since="+url.QueryEscape(since), nil, &v)
	return v, err
}

func (c *Client) CreateObject(ctx context.Context, container string) (string, error) {
	var v struct {
		ID string `json:"id"`
	}
	err := c.json(ctx, "POST", "/api/v1/containers/"+esc(container)+"/objects", map[string]string{"kind": "note"}, &v)
	if err == nil && !keyprotocol.ValidObjectID(v.ID) {
		err = errors.New("the server's answer could not be read")
	}
	return v.ID, err
}

// Object is one sealed page, section or group.
type Object struct {
	Sealed              []byte
	Version, Generation int64
	SavedAt             string
}

func (c *Client) Object(ctx context.Context, id string) (Object, error) {
	body, h, err := c.do(ctx, request{method: "GET", path: "/api/v1/objects/" + esc(id), limit: maxObject})
	if err != nil {
		return Object{}, err
	}
	o := Object{Sealed: body, SavedAt: h.Get("X-Kynotes-Saved-At")}
	if o.Version, err = strconv.ParseInt(h.Get("X-Kynotes-Version"), 10, 64); err != nil {
		return Object{}, errors.New("the server sent no object version")
	}
	// A missing generation stays 0, which no key opens.
	o.Generation, _ = strconv.ParseInt(h.Get("X-Kynotes-Key-Generation"), 10, 64)
	return o, nil
}

// SaveObject writes the version after base. A version conflict is an *Error with ConflictID.
func (c *Client) SaveObject(ctx context.Context, id string, sealed []byte, base, generation int64, idempotency string) (int64, error) {
	body, _, err := c.do(ctx, request{method: "PUT", path: "/api/v1/objects/" + esc(id), body: sealed, binary: true, header: map[string]string{
		"X-Kynotes-Base-Version":   strconv.FormatInt(base, 10),
		"X-Kynotes-Key-Generation": strconv.FormatInt(generation, 10),
		"Idempotency-Key":          idempotency,
	}})
	if err != nil {
		return 0, err
	}
	var v struct {
		Version int64 `json:"version"`
	}
	if json.Unmarshal(body, &v) != nil || v.Version <= base {
		return 0, errors.New("the server's answer could not be read")
	}
	return v.Version, nil
}

func (c *Client) DeleteObject(ctx context.Context, id string) error {
	err := c.json(ctx, "DELETE", "/api/v1/objects/"+esc(id), nil, nil)
	if Status(err) == http.StatusNotFound {
		return nil
	}
	return err
}

func (c *Client) ResolveConflict(ctx context.Context, id string) error {
	return c.json(ctx, "POST", "/api/v1/conflicts/"+esc(id)+"/resolve", nil, nil)
}

type Upload struct {
	UploadID   string `json:"uploadId"`
	ChunkBytes int    `json:"chunkBytes"`
}

func (c *Client) CreateUpload(ctx context.Context, container string, size int, digest string) (v Upload, err error) {
	err = c.json(ctx, "POST", "/api/v1/containers/"+esc(container)+"/uploads", map[string]any{"declaredBytes": size, "expectedDigest": digest, "kind": "attachment"}, &v)
	return v, err
}

func (c *Client) UploadChunk(ctx context.Context, id string, index int, chunk []byte) error {
	_, _, err := c.do(ctx, request{method: "PATCH", path: "/api/v1/uploads/" + esc(id), body: chunk, binary: true, header: map[string]string{"X-Kynotes-Chunk-Index": strconv.Itoa(index)}})
	return err
}

type Finalized struct {
	AttachmentID string `json:"attachmentId"`
	Digest       string `json:"digest"`
}

func (c *Client) FinalizeUpload(ctx context.Context, id, meta string, generation int64) (v Finalized, err error) {
	err = c.json(ctx, "POST", "/api/v1/uploads/"+esc(id)+"/finalize", map[string]any{"metadataCiphertext": meta, "keyGeneration": generation}, &v)
	return v, err
}

func (c *Client) Attach(ctx context.Context, object, attachment string, version int64) error {
	return c.json(ctx, "POST", "/api/v1/objects/"+esc(object)+"/attachments", map[string]any{"attachmentId": attachment, "objectVersion": version}, nil)
}

type Attachment struct {
	ID                 string `json:"id"`
	Bytes              int64  `json:"bytes"`
	MetadataCiphertext string `json:"metadataCiphertext"`
	KeyGeneration      int64  `json:"keyGeneration"`
}

func (c *Client) Attachments(ctx context.Context, object string) (v []Attachment, err error) {
	err = c.json(ctx, "GET", "/api/v1/objects/"+esc(object)+"/attachments", nil, &v)
	return v, err
}

func (c *Client) Attachment(ctx context.Context, id string) ([]byte, error) {
	body, _, err := c.do(ctx, request{method: "GET", path: "/api/v1/attachments/" + esc(id), limit: maxAttachment})
	return body, err
}

func (c *Client) DeleteAttachment(ctx context.Context, object, id string) error {
	return c.json(ctx, "DELETE", "/api/v1/objects/"+esc(object)+"/attachments/"+esc(id), nil, nil)
}

type ShareLink struct {
	ID        string `json:"id"`
	Token     string `json:"token,omitempty"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
	Bytes     int64  `json:"bytes"`
}

func (c *Client) CreateShare(ctx context.Context, ciphertext string, expires time.Time) (v ShareLink, err error) {
	err = c.json(ctx, "POST", "/api/v1/share-links", map[string]string{"ciphertext": ciphertext, "expiresAt": expires.UTC().Truncate(time.Second).Format(time.RFC3339)}, &v)
	return v, err
}

func (c *Client) Shares(ctx context.Context) (v []ShareLink, err error) {
	err = c.json(ctx, "GET", "/api/v1/share-links", nil, &v)
	return v, err
}

func (c *Client) RevokeShare(ctx context.Context, id string) error {
	return c.json(ctx, "DELETE", "/api/v1/share-links/"+esc(id), nil, nil)
}

func (c *Client) OpenShare(ctx context.Context, token string) ([]byte, error) {
	body, _, err := c.do(ctx, request{method: "GET", path: "/api/v1/share-links/" + esc(token), limit: maxShare})
	return body, err
}
