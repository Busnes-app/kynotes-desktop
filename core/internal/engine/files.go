package engine

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/doc"
	"github.com/Busnes-app/kynotes-desktop/core/internal/notecrypto"
)

// MaxAttachment is the largest file this app sends.
const MaxAttachment = 32 << 20

const maxShareDays = 30

var (
	errKeyMoved  = errors.New("That key changed again. Look at it once more.")
	errOtherFile = errors.New("The server sent a different file than the one attached. It was not opened.")
	attachmentID = regexp.MustCompile(`^att_[0-9a-hjkmnp-tv-z]{26}$`)
	shareToken   = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// File is an attachment of a page.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	// Problem says why ReadFile will not open it, in a sentence for the user.
	Problem string `json:"problem,omitempty"`

	digest     string
	generation int64
}

type fileMeta struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	Digest string `json:"ciphertextDigest,omitempty"`
}

// fileName keeps a name from another person usable as a file name: no path, no control or
// direction characters, no leading dot.
func fileName(raw string) string {
	raw = raw[strings.LastIndexAny(raw, `/\`)+1:]
	raw = strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0x61c || r >= 0x200b && r <= 0x200f || r >= 0x2028 && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0xfeff || r == 0xfffd {
			return -1
		}
		return r
	}, raw)
	raw = strings.TrimLeft(strings.TrimSpace(raw), ".")
	for len(raw) > 200 {
		r := []rune(raw)
		raw = string(r[:len(r)-1])
	}
	if raw == "" {
		return "attachment"
	}
	return raw
}

// settle sends a page's own unsent changes, so that the server knows the page and version an
// attachment or link belongs to.
func (e *Engine) settle(ctx context.Context, id string) (*book, *Item, error) {
	if e.api == nil {
		return nil, nil, errDemo
	}
	if err := e.Sync(ctx, true); err != nil {
		if api.Offline(err) {
			return nil, nil, errOffline
		}
		return nil, nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	i := e.item(id)
	if i == nil {
		return nil, nil, ErrGone
	}
	if isLocal(i.ID) {
		return nil, nil, errors.New("This page is not on the server yet. Try again once it has synced.")
	}
	return copies(e.books[i.Container], i)
}

// copies are what a request may read without the lock and change as it likes. The keys and the
// raw JSON behind them are never written to, only replaced.
func copies(b *book, i *Item) (*book, *Item, error) {
	bb, ii := *b, *i
	return &bb, &ii, nil
}

var errDemo = errors.New("The demo works without a server, so this is not available in it.")

func (e *Engine) Files(ctx context.Context, page string) ([]File, error) {
	out := []File{}
	if e.api == nil {
		return out, nil
	}
	b, i, err := e.lookup(page)
	if err != nil || isLocal(i.ID) {
		return out, err
	}
	list, err := e.api.Attachments(ctx, i.ID)
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		f := File{ID: a.ID, Name: "Locked file", Size: a.Bytes, Problem: "This device has no key that opens this file.", generation: a.KeyGeneration}
		sealed, _ := base64.StdEncoding.DecodeString(a.MetadataCiphertext)
		if key := b.readKey(a.KeyGeneration); key != nil && attachmentID.MatchString(a.ID) {
			if m, err := openMeta(key, b, i, a.ID, sealed); err == nil {
				f.Name, f.Type, f.Size, f.digest, f.Problem = fileName(m.Name), m.Type, m.Size, m.Digest, ""
				if m.Digest == "" {
					f.Problem = "This file does not open here yet. Open it in the web app, or attach it here again."
				}
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// openMeta opens a file's name. After a notebook's encryption upgrade, an old-format child opens
// only when the page pins exactly it.
func openMeta(key []byte, b *book, i *Item, id string, sealed []byte) (m fileMeta, err error) {
	plain, err := notecrypto.OpenAttachmentMetaJSON(key, b.ID, i.ID, sealed, !b.Migrated || notecrypto.PinnedV1(i.payload, id+"/meta", sealed))
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(plain, &m)
	if !notecrypto.ValidDigest(m.Digest) {
		m.Digest = ""
	}
	return m, err
}

// lookup copies what a file request needs, reading the notebook's keys when this run has not yet.
func (e *Engine) lookup(page string) (*book, *Item, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := e.item(page)
	if i == nil {
		return nil, nil, ErrGone
	}
	b := e.books[i.Container]
	if b.ring == nil && !isLocal(i.ID) {
		return nil, nil, errOffline
	}
	return copies(b, i)
}

// ReadFile downloads and opens an attachment.
func (e *Engine) ReadFile(ctx context.Context, page, id string) (File, []byte, error) {
	files, err := e.Files(ctx, page)
	if err != nil {
		return File{}, nil, err
	}
	for _, f := range files {
		if f.ID != id {
			continue
		}
		if f.Problem != "" {
			return File{}, nil, errors.New(f.Problem) // before anything is downloaded
		}
		b, i, err := e.lookup(page)
		if err != nil {
			return File{}, nil, err
		}
		key := b.readKey(f.generation)
		if key == nil {
			return File{}, nil, errNoKey
		}
		sealed, err := e.api.Attachment(ctx, id)
		if err != nil {
			return File{}, nil, err
		}
		plain, err := notecrypto.OpenAttachmentDigest(key, b.ID, i.ID, f.digest, sealed)
		if errors.Is(err, notecrypto.ErrOtherAttachment) {
			return File{}, nil, errOtherFile
		}
		if err != nil {
			return File{}, nil, errors.New("This file could not be opened with the keys this device has.")
		}
		return f, plain, nil
	}
	return File{}, nil, ErrGone
}

// AddFile encrypts data and attaches it to a page.
func (e *Engine) AddFile(ctx context.Context, page, name, mime string, data []byte) (File, error) {
	if len(data) > MaxAttachment {
		return File{}, fmt.Errorf("Files can be up to %d MB.", MaxAttachment>>20)
	}
	b, i, err := e.settle(ctx, page)
	if err != nil {
		return File{}, err
	}
	if !b.canWrite() {
		return File{}, ErrReadOnly
	}
	key := b.writeKey()
	if key == nil {
		return File{}, errNoKey
	}
	sealed, err := notecrypto.SealAttachment(key, b.ID, i.ID, data)
	if err != nil {
		return File{}, err
	}
	sum := sha256.Sum256(sealed)
	digest := hex.EncodeToString(sum[:])
	up, err := e.api.CreateUpload(ctx, b.ID, len(sealed), digest)
	if err != nil {
		return File{}, err
	}
	if up.ChunkBytes < 1 {
		return File{}, errors.New("the server's answer could not be read")
	}
	for n, at := 0, 0; at < len(sealed); n, at = n+1, at+up.ChunkBytes {
		if err := e.api.UploadChunk(ctx, up.UploadID, n, sealed[at:min(at+up.ChunkBytes, len(sealed))]); err != nil {
			return File{}, err
		}
	}
	m := fileMeta{Name: fileName(name), Type: mime, Size: int64(len(data)), Digest: digest}
	plain, err := encode(m)
	if err != nil {
		return File{}, err
	}
	meta, err := notecrypto.SealAttachmentMetaJSON(key, b.ID, i.ID, plain)
	if err != nil {
		return File{}, err
	}
	done, err := e.api.FinalizeUpload(ctx, up.UploadID, b64(meta), b.Generation)
	if err != nil {
		return File{}, err
	}
	if !attachmentID.MatchString(done.AttachmentID) || done.Digest != "" && !strings.EqualFold(done.Digest, digest) {
		return File{}, errors.New("the server's answer could not be read")
	}
	version := i.Version
	for try := 0; ; try++ {
		err = e.api.Attach(ctx, i.ID, done.AttachmentID, version)
		if api.Status(err) != http.StatusConflict || try == 2 {
			break
		}
		latest, err := e.api.Object(ctx, i.ID)
		if err != nil {
			return File{}, err
		}
		version = latest.Version
	}
	return File{ID: done.AttachmentID, Name: m.Name, Type: mime, Size: m.Size}, err
}

func (e *Engine) RemoveFile(ctx context.Context, page, id string) error {
	b, i, err := e.settle(ctx, page)
	if err != nil {
		return err
	}
	if !b.canWrite() {
		return ErrReadOnly
	}
	return e.api.DeleteAttachment(ctx, i.ID, id)
}

// Share puts a copy of a page's text behind a link. The key is in the part of the link that never
// reaches the server.
func (e *Engine) Share(ctx context.Context, page string, days int) (url string, err error) {
	if e.api == nil {
		return "", errDemo
	}
	e.mu.Lock()
	e.commit(e.real(page))
	i := e.item(page)
	if i == nil {
		e.mu.Unlock()
		return "", ErrGone
	}
	title, body := i.Title, i.Body
	e.mu.Unlock()
	body, text := doc.ForShare(body)
	if !text {
		return "", errors.New("There is no text on this page to share. Links carry text, not ink.")
	}
	plain, err := encode(map[string]string{"title": title, "body": body})
	if err != nil {
		return "", err
	}
	sealed, key, err := notecrypto.SealShare(plain)
	if err != nil {
		return "", err
	}
	// Five minutes under the server's limit, for a clock that runs ahead.
	expires := time.Now().Add(time.Duration(min(max(days, 1), maxShareDays))*24*time.Hour - 5*time.Minute)
	link, err := e.api.CreateShare(ctx, base64.RawURLEncoding.EncodeToString(sealed), expires)
	if err != nil {
		return "", err
	}
	if !shareToken.MatchString(link.Token) {
		return "", errors.New("the server's answer could not be read")
	}
	return e.api.Origin() + "/share/" + link.Token + "#" + key, nil
}

func (e *Engine) Shares(ctx context.Context) ([]api.ShareLink, error) {
	if e.api == nil {
		return []api.ShareLink{}, nil
	}
	list, err := e.api.Shares(ctx)
	if list == nil {
		list = []api.ShareLink{}
	}
	return list, err
}

func (e *Engine) RevokeShare(ctx context.Context, id string) error {
	if e.api == nil {
		return errDemo
	}
	return e.api.RevokeShare(ctx, id)
}

// Export is a page as a text file.
func (e *Engine) Export(page string) (name string, data []byte, err error) {
	text, err := e.PageText(page)
	if err != nil {
		return "", nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	title := ""
	if i := e.item(page); i != nil {
		title = i.Title
	}
	return fileName(title) + ".txt", []byte(text + "\n"), nil
}
