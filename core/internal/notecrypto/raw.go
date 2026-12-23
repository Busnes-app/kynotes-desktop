package notecrypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
)

// This file is this repository's own. notecrypto.go stays a verbatim copy of the server's
// (docs/PROTOCOL.md); these entry points use the same formats without narrowing the plaintext,
// so fields this app does not know survive a save.

// SealObjectJSON seals an object's payload JSON exactly as given.
func SealObjectJSON(key []byte, container, id string, plaintext []byte) ([]byte, error) {
	if _, err := parsePayload(plaintext); err != nil {
		return nil, err
	}
	return seal(key, container, id, kindObject, plaintext)
}

// OpenObjectJSON opens object id, checks that it is a payload and returns its JSON unchanged.
func OpenObjectJSON(key []byte, container, id string, sealed []byte, v1 bool) ([]byte, Payload, error) {
	plaintext, _, err := open(key, container, id, kindObject, objectLabel, sealed, v1)
	if err != nil {
		return nil, Payload{}, err
	}
	p, err := parsePayload(plaintext)
	return plaintext, p, err
}

// ParsePayload narrows a payload's JSON.
func ParsePayload(plaintext []byte) (Payload, error) { return parsePayload(plaintext) }

// MarshalPayload writes a payload's JSON as the web client does.
func MarshalPayload(p Payload) ([]byte, error) { return marshal(p.wire()) }

var (
	hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

	// ErrNoDigest: the attachment's metadata does not say which encrypted bytes belong to it.
	ErrNoDigest = errors.New("notecrypto: the attachment's metadata names no digest")
	// ErrOtherAttachment: these are not the encrypted bytes the metadata names.
	ErrOtherAttachment = errors.New("notecrypto: not the attachment its metadata names")

	errMeta = errors.New("notecrypto: invalid attachment metadata")
)

// ValidDigest reports whether s is a SHA-256 as attachment metadata writes it.
func ValidDigest(s string) bool { return hexDigest.MatchString(s) }

// OpenAttachmentDigest opens the attachment whose metadata, opened with OpenAttachmentMetaJSON,
// names digest as its ciphertextDigest. Without one nothing
// opens, as on Android, and neither does the old format, which never had one.
func OpenAttachmentDigest(key []byte, container, page, digest string, sealed []byte) ([]byte, error) {
	if !ValidDigest(digest) {
		return nil, ErrNoDigest
	}
	if sum := sha256.Sum256(sealed); hex.EncodeToString(sum[:]) != digest {
		return nil, ErrOtherAttachment
	}
	return OpenAttachment(key, container, page, sealed, false)
}

// SealAttachmentMetaJSON seals attachment metadata that carries more than AttachmentMeta's fields.
// It must be one JSON object with a name, a type, a size and the ciphertextDigest without which
// OpenAttachmentDigest opens nothing. Other fields are sealed as they are.
func SealAttachmentMetaJSON(key []byte, container, page string, plaintext []byte) ([]byte, error) {
	var fields map[string]json.RawMessage // exact names, where a struct would also take "NAME"
	if err := json.Unmarshal(plaintext, &fields); err != nil {
		return nil, errMeta
	}
	var name, mime, digest *string
	var size *int64
	for field, into := range map[string]any{"name": &name, "type": &mime, "size": &size, "ciphertextDigest": &digest} {
		if err := json.Unmarshal(fields[field], into); err != nil {
			return nil, errMeta
		}
	}
	if name == nil || *name == "" || mime == nil || size == nil || *size < 0 || digest == nil || !ValidDigest(*digest) {
		return nil, errMeta
	}
	return seal(key, container, page, kindAttachmentMeta, plaintext)
}

// PinnedV1 reports whether a v1 child (attachment bytes under its ID, metadata under ID+"/meta")
// may open on a migrated page: only when the page pins exactly this ciphertext.
func PinnedV1(p Payload, childID string, sealed []byte) bool {
	want, ok := p.Legacy[childID]
	sum := sha256.Sum256(sealed)
	return ok && want == hex.EncodeToString(sum[:])
}

// SealShare encrypts a share link's payload: nonce(12) | AES-256-GCM under a fresh key that
// travels only in the URL fragment (web/src/crypto.ts, no AAD).
func SealShare(plaintext []byte) (sealed []byte, key string, err error) {
	raw, nonce := make([]byte, 32), make([]byte, nonceSize)
	rand.Read(raw)
	rand.Read(nonce)
	gcm, err := shareAEAD(raw)
	if err != nil {
		return nil, "", err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), base64.RawURLEncoding.EncodeToString(raw), nil
}

// OpenShare reverses SealShare.
func OpenShare(sealed []byte, key string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 || len(sealed) < minSealed {
		return nil, errors.New("notecrypto: invalid share link")
	}
	gcm, err := shareAEAD(raw)
	if err != nil {
		return nil, err
	}
	plaintext, err := gcm.Open(nil, sealed[:nonceSize], sealed[nonceSize:], nil)
	if err != nil {
		return nil, errOpen
	}
	return plaintext, nil
}

func shareAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// OpenAttachmentMetaJSON opens an attachment's metadata without narrowing it.
func OpenAttachmentMetaJSON(key []byte, container, page string, sealed []byte, v1 bool) ([]byte, error) {
	plaintext, _, err := open(key, container, page, kindAttachmentMeta, attachmentLabel, sealed, v1)
	return plaintext, err
}
