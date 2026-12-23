package notecrypto

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func digestOf(sealed []byte) string {
	sum := sha256.Sum256(sealed)
	return hex.EncodeToString(sum[:])
}

func TestAttachmentNeedsItsDigest(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	first, err := SealAttachment(key, cntA, objA, []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := SealAttachment(key, cntA, objA, []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	digest := digestOf(first)
	if got, err := OpenAttachmentDigest(key, cntA, objA, digest, first); err != nil || string(got) != "first" {
		t.Fatal(string(got), err)
	}
	if got, err := OpenAttachmentDigest(key, cntA, objA, digest, second); got != nil || !errors.Is(err, ErrOtherAttachment) {
		t.Error("another attachment of the page opened:", string(got), err)
	}
	for _, bad := range []string{"", "00", strings.ToUpper(digest), digest + "\n", strings.Repeat("g", 64)} {
		if got, err := OpenAttachmentDigest(key, cntA, objA, bad, first); got != nil || !errors.Is(err, ErrNoDigest) {
			t.Errorf("opened with digest %q: %v", bad, err)
		}
	}
	// The digest comes on top of the key and the page; it replaces neither.
	if _, err := OpenAttachmentDigest(key, cntA, "obj_other", digest, first); err == nil {
		t.Error("opened on another page")
	}
	if _, err := OpenAttachmentDigest(bytes.Repeat([]byte{8}, 32), cntA, objA, digest, first); err == nil {
		t.Error("opened with another key")
	}
}

func TestAttachmentMetadataIsChecked(t *testing.T) {
	key, digest := bytes.Repeat([]byte{7}, 32), strings.Repeat("ab", 32)
	good := `{"name":"a.txt","type":"","size":0,"ciphertextDigest":"` + digest + `","later":{"kept":[1.50]}}`
	sealed, err := SealAttachmentMetaJSON(key, cntA, objA, []byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := OpenAttachmentMetaJSON(key, cntA, objA, sealed, false); err != nil || string(got) != good {
		t.Fatal("unknown fields were not kept as they are:", string(got), err)
	}
	for _, bad := range []string{
		"", "null", "[]", `"a"`, "{}", good + "x", good + good, good[:len(good)-1],
		strings.Replace(good, `"name":"a.txt",`, "", 1), strings.Replace(good, `"a.txt"`, "null", 1), strings.Replace(good, `"a.txt"`, `""`, 1), strings.Replace(good, `"name"`, `"NAME"`, 1),
		strings.Replace(good, `"type":"",`, "", 1), strings.Replace(good, `"type":""`, `"type":1`, 1),
		strings.Replace(good, `"size":0,`, "", 1), strings.Replace(good, `"size":0`, `"size":-1`, 1), strings.Replace(good, `"size":0`, `"size":0.5`, 1), strings.Replace(good, `"size":0`, `"size":"0"`, 1),
		strings.Replace(good, "ciphertextDigest", "digest", 1), strings.Replace(good, digest, "abab", 1),
	} {
		if _, err := SealAttachmentMetaJSON(key, cntA, objA, []byte(bad)); err == nil {
			t.Error("sealed", bad)
		}
	}
}
