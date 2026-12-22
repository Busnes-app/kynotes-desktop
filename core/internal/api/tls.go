package api

import (
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
)

// Certificate floor, the same as KyNotes for Android's core/Tls.kt: RSA of 2048 bits or more, EC
// of 256 or more, and a SHA-2 or stronger signature on every verified certificate. A key type the
// floor does not measure is refused. System CAs only.
const (
	minRSABits = 2048
	minECBits  = 256
)

func tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.VerifiedChains) == 0 {
				return errors.New("the server sent no trusted certificate")
			}
			var err error
			for _, chain := range s.VerifiedChains {
				if err = checkChain(chain); err == nil {
					return nil
				}
			}
			return err
		},
	}
}

func checkChain(chain []*x509.Certificate) error {
	for i, c := range chain {
		switch key := c.PublicKey.(type) {
		case *rsa.PublicKey:
			if key.N.BitLen() < minRSABits {
				return fmt.Errorf("refusing %s: an RSA key of %d bits", c.Subject, key.N.BitLen())
			}
		case *ecdsa.PublicKey:
			if key.Curve.Params().BitSize < minECBits {
				return fmt.Errorf("refusing %s: an elliptic-curve key of %d bits", c.Subject, key.Curve.Params().BitSize)
			}
		default:
			return fmt.Errorf("refusing %s: a key type the certificate floor does not measure", c.Subject)
		}
		// A root's own signature proves nothing, so its digest does not matter.
		if i == len(chain)-1 && c.Subject.String() == c.Issuer.String() {
			continue
		}
		switch c.SignatureAlgorithm {
		case x509.SHA256WithRSA, x509.SHA384WithRSA, x509.SHA512WithRSA,
			x509.SHA256WithRSAPSS, x509.SHA384WithRSAPSS, x509.SHA512WithRSAPSS,
			x509.ECDSAWithSHA256, x509.ECDSAWithSHA384, x509.ECDSAWithSHA512:
		default:
			return fmt.Errorf("refusing %s: a %s signature", c.Subject, c.SignatureAlgorithm)
		}
	}
	return nil
}
