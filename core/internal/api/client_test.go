//go:build !kynotes_loopback

package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOrigins(t *testing.T) {
	for in, want := range map[string]string{
		"notes.example.com":              "https://notes.example.com",
		" https://Notes.Example.com/":    "https://notes.example.com",
		"https://notes.example.com:8443": "https://notes.example.com:8443",
		"https://[2001:DB8::1]":          "https://[2001:db8::1]",
		"https://192.0.2.1":              "https://192.0.2.1",
	} {
		if got, err := ParseOrigin(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "http://notes.example.com", "http://127.0.0.1:8080", "http://localhost", "https://a@b.example", "https://b.example/x", "https://b.example?x",
		"https://b.example#x", "ftp://b.example", "https://127.1", "https://0x7f.0.0.1", "https://b.example:0", "https://b.example:", "https://b ad.example", "https://b\u0430d.example", "https://[fe80::1%25eth0]", "https://" + strings.Repeat("a", 600)} {
		if got, err := ParseOrigin(bad); err == nil {
			t.Errorf("accepted %q as %q", bad, got)
		}
	}
}

func certificate(t *testing.T, key any, public any, alg x509.SignatureAlgorithm) *x509.Certificate {
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "x"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), SignatureAlgorithm: alg}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, public, key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCertificateFloor(t *testing.T) {
	good, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	small, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	ok := certificate(t, good, good.Public(), x509.ECDSAWithSHA256)
	if err := checkChain([]*x509.Certificate{ok}); err != nil {
		t.Fatal(err)
	}
	if checkChain([]*x509.Certificate{ok, certificate(t, small, small.Public(), x509.ECDSAWithSHA256)}) == nil {
		t.Fatal("accepted P-224 in the chain")
	}
	weak := *ok
	weak.PublicKeyAlgorithm, weak.PublicKey = x509.RSA, &rsa.PublicKey{N: new(big.Int).Lsh(big.NewInt(1), 1023), E: 65537}
	if checkChain([]*x509.Certificate{&weak}) == nil {
		t.Fatal("accepted RSA-1024")
	}
	sha1 := *ok
	sha1.SignatureAlgorithm = x509.ECDSAWithSHA1
	if checkChain([]*x509.Certificate{&sha1, ok}) == nil {
		t.Fatal("accepted a SHA-1 signature")
	}
	if c := tlsConfig(); c.MinVersion < tls.VersionTLS12 || c.InsecureSkipVerify || c.VerifyConnection(tls.ConnectionState{}) == nil {
		t.Fatal("weak TLS settings")
	}
}

// client talks to a test server through the real request path, trusting only its certificate.
func client(t *testing.T, h http.HandlerFunc) *Client {
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	c, err := NewSelfHosted(srv.URL, Session{Cookie: "secret", CSRF: "token"})
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	c.hc.Transport.(*http.Transport).TLSClientConfig.RootCAs = pool
	return c
}

func TestUnknownCertificateIsRefused(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	c, _ := NewSelfHosted(srv.URL, Session{})
	if _, err := c.Containers(context.Background()); err == nil || Status(err) != 0 {
		t.Fatal(err)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed a redirect") }))
	defer elsewhere.Close()
	c := client(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, elsewhere.URL, http.StatusFound) })
	if _, err := c.Containers(context.Background()); Status(err) != http.StatusFound {
		t.Fatal(err)
	}
}

func TestAnswersAreBounded(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		chunk := make([]byte, 1<<20)
		for range 20 {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	if _, err := c.Object(context.Background(), "obj_00000000000000000000000001"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatal(err)
	}
}

func TestSessionIsSentAndRenewed(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		ck, _ := r.Cookie("kynotes_session")
		if ck == nil || ck.Value != "secret" || r.Header.Get("X-CSRF-Token") != "token" {
			t.Error("session or CSRF token missing")
		}
		http.SetCookie(w, &http.Cookie{Name: "kynotes_session", Value: "renewed"})
		w.WriteHeader(204)
	})
	if err := c.DeleteObject(context.Background(), "obj_00000000000000000000000001"); err != nil {
		t.Fatal(err)
	}
	if s := c.Session(); s.Cookie != "renewed" || s.CSRF != "token" {
		t.Fatal(s)
	}
}

func TestDeletedCookiesAreForgotten(t *testing.T) {
	for name, gone := range map[string]http.Cookie{
		"max-age":  {Value: "x", MaxAge: -1},
		"expires":  {Value: "x", Expires: time.Unix(1, 0)},
		"no value": {},
	} {
		c := client(t, func(w http.ResponseWriter, r *http.Request) {
			for _, n := range strings.Split(r.URL.Query().Get("since"), ",") {
				ck := gone
				ck.Name = n
				http.SetCookie(w, &ck)
			}
			w.Write([]byte("{}"))
		})
		if _, err := c.Changes(context.Background(), "cnt", "csrf_token"); err != nil {
			t.Fatal(err)
		}
		if s := c.Session(); s != (Session{Cookie: "secret"}) {
			t.Error(name, s)
		}
		if _, err := c.Changes(context.Background(), "cnt", "kynotes_session,csrf_token"); err != nil {
			t.Fatal(err)
		}
		if s := c.Session(); s != (Session{}) {
			t.Error(name, s)
		}
	}
	// Max-Age wins over Expires.
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "kynotes_session", Value: "next", MaxAge: 60, Expires: time.Unix(1, 0)})
		w.Write([]byte("{}"))
	})
	if _, err := c.Changes(context.Background(), "cnt", "0"); err != nil || c.Session().Cookie != "next" {
		t.Error(err, c.Session())
	}
}

func TestLogoutForgetsTheSession(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"accepted": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) },
		"refused":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) },
		"renewed": func(w http.ResponseWriter, _ *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "kynotes_session", Value: "again"})
			w.WriteHeader(204)
		},
		"no answer": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		asked := 0
		c := client(t, func(w http.ResponseWriter, r *http.Request) {
			asked++
			if ck, _ := r.Cookie("kynotes_session"); r.URL.Path != "/api/v1/auth/logout" || ck == nil || ck.Value != "secret" || r.Header.Get("X-CSRF-Token") != "token" {
				t.Error(name, "sent something else than the sign-out")
			}
			answer(w, r)
		})
		if err := c.Logout(context.Background()); (err == nil) != (name == "accepted" || name == "renewed") {
			t.Error(name, err)
		}
		if s := c.Session(); s != (Session{}) {
			t.Error(name, "still holds a session")
		}
		if _, err := c.Containers(context.Background()); !errors.Is(err, ErrSignedOut) || asked != 1 {
			t.Error(name, "a client was used after its sign-out", err, asked)
		}
	}
}
