package signin

import (
	"errors"
	"strings"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/brand"
)

// ErrKrotriAddress keeps a Krotri password out of the self-hosted form.
var ErrKrotriAddress = errors.New("That address belongs to Krotri. Go back and use your Krotri Account. Never type its password here.")

// SelfHosted returns the one spelling of a self-hosted server's address. A Krotri build refuses
// krotri.app and every name under it. It asks nothing of any server.
func SelfHosted(text string) (string, error) {
	if brand.HostedOrigin() != "" && isKrotri(text) {
		return "", ErrKrotriAddress
	}
	origin, err := api.ParseOrigin(text)
	if err == nil && brand.HostedOrigin() != "" && isKrotri(origin) {
		return "", ErrKrotriAddress
	}
	return origin, err
}

// isKrotri reports whether text names krotri.app or a name under it, however it is written. It
// reads more spellings than api.ParseOrigin accepts, so that these get the message about Krotri
// Account as well.
func isKrotri(text string) bool {
	host := strings.ToLower(strings.Map(foldIDN, strings.TrimSpace(text)))
	if _, rest, ok := strings.Cut(host, "://"); ok {
		host = rest
	}
	if i := strings.IndexAny(host, `/\?#`); i >= 0 {
		host = host[:i]
	}
	host = host[strings.LastIndex(host, "@")+1:]
	host, _, _ = strings.Cut(host, ":")
	host = strings.TrimRight(host, ".")
	return host == "krotri.app" || strings.HasSuffix(host, ".krotri.app")
}

// foldIDN does the part of IDNA's mapping that can turn other characters into plain letters and
// dots: full-width forms, the other full stops, and characters that count as nothing.
func foldIDN(r rune) rune {
	switch {
	case r >= 0xFF01 && r <= 0xFF5E:
		return r - 0xFEE0
	case r == 0x3002 || r == 0xFF61:
		return '.'
	case r == 0x00AD || r == 0x200B || r == 0x2060 || r == 0xFEFF:
		return -1
	}
	return r
}
