package api

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	ipPart   = regexp.MustCompile(`^([0-9]+|0x[0-9a-f]*)$`)

	ErrOrigin = errors.New("enter your server's address, like https://notes.example.com")
)

// ParseOrigin accepts a bare HTTPS origin, with or without the scheme, and returns its one
// spelling (Android's core/PairUri.kt parseOrigin). Plain HTTP is accepted only for a loopback
// address in a build made for tests (allowLoopback).
func ParseOrigin(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 512 {
		return "", ErrOrigin
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(text, "#") || u.Path != "" && u.Path != "/" {
		return "", ErrOrigin
	}
	host, ok := canonicalHost(u.Hostname(), strings.HasPrefix(u.Host, "["))
	if !ok {
		return "", ErrOrigin
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowLoopback || host != "127.0.0.1" && host != "localhost" && host != "[::1]" {
			return "", errors.New("the server address must use https")
		}
	default:
		return "", ErrOrigin
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return "", ErrOrigin
		}
		host += ":" + p
	} else if strings.HasSuffix(u.Host, ":") {
		return "", ErrOrigin
	}
	return u.Scheme + "://" + host, nil
}

func canonicalHost(raw string, literal bool) (string, bool) {
	host := strings.TrimSuffix(strings.ToLower(raw), ".")
	if literal {
		a, err := netip.ParseAddr(host)
		if err != nil || !a.Is6() || a.Zone() != "" || strings.Contains(host, ".") {
			return "", false
		}
		return "[" + a.String() + "]", true
	}
	numeric := true
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return "", false
		}
		numeric = numeric && ipPart.MatchString(label)
	}
	if numeric { // 127.1 and 0x7f.0.0.1 name an address another way
		a, err := netip.ParseAddr(host)
		return host, err == nil && a.Is4()
	}
	return host, true
}
