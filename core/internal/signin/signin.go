// Package signin turns what a person knows into an account. Method is the only way in; the rest
// of the core never sees a password.
package signin

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/Busnes-app/ky-primitives/derive"
	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/engine"
	"github.com/Busnes-app/kynotes-desktop/core/internal/keyprotocol"
	"github.com/Busnes-app/kynotes-desktop/core/internal/teamkeys"
)

const (
	authLabel     = "kynotes/auth/v1"
	identityWrap  = "aes-256-gcm"
	minIterations = 600_000
	maxIterations = 5_000_000
)

var (
	ErrHosted   = errors.New("Signing in to Krotri from Linux is not available yet.")
	ErrPassword = errors.New("The username or password is wrong.")
)

// Result is a finished sign-in.
type Result struct {
	Account engine.Account
	Client  *api.Client
}

// Method signs in one way.
type Method interface {
	SignIn(ctx context.Context) (Result, error)
}

// Hosted is Krotri's own sign-in. How the encryption keys reach a Linux app has no approved
// design yet (docs/PARITY.md), so it says so and does nothing.
type Hosted struct{}

func (Hosted) SignIn(context.Context) (Result, error) { return Result{}, ErrHosted }

// Password signs in to a self-hosted server.
type Password struct{ Origin, Username, Password string }

func (p Password) SignIn(ctx context.Context) (Result, error) {
	if p.Username == "" || p.Password == "" {
		return Result{}, errors.New("Enter your username and password.")
	}
	origin, err := SelfHosted(p.Origin)
	if err != nil {
		return Result{}, err
	}
	c, err := api.New(origin, api.Session{})
	if err != nil {
		return Result{}, err
	}
	params, secret, err := authSecret(ctx, c, p.Username, p.Password)
	if err != nil {
		return Result{}, err
	}
	in, err := c.Login(ctx, p.Username, secret)
	if err != nil {
		return Result{}, refused(ctx, c, err)
	}
	account, err := p.identity(ctx, c, params, secret, in)
	if err != nil {
		_ = c.Logout(ctx)
		return Result{}, err
	}
	return Result{account, c}, nil
}

func authSecret(ctx context.Context, c *api.Client, username, password string) (api.LoginParams, string, error) {
	params, err := c.LoginParams(ctx, username)
	if err != nil {
		return params, "", refused(ctx, c, err)
	}
	if params.Iterations < minIterations || params.Iterations > maxIterations {
		return params, "", errors.New("This server asks for a password check this app does not accept. Nothing was sent.")
	}
	secret, err := derive.AuthSecretContext(ctx, password, params.LoginSalt, params.Iterations, authLabel)
	return params, secret, err
}

// StepUp proves the password again on a signed-in client.
func StepUp(ctx context.Context, c *api.Client, username, password string) error {
	_, secret, err := authSecret(ctx, c, username, password)
	if err != nil {
		return err
	}
	if _, err = c.StepUp(ctx, secret); api.Status(err) == http.StatusUnauthorized {
		return ErrPassword
	}
	return err
}

func refused(ctx context.Context, c *api.Client, err error) error {
	switch s := api.Status(err); {
	case s == http.StatusUnauthorized, s == http.StatusForbidden:
		if sso, e := c.SSOConfig(ctx); e == nil && sso.Hosted {
			return errors.New("This server only takes hosted sign-in, which is not available on Linux yet.")
		} else if e == nil && sso.Enabled {
			return errors.New("The username or password is wrong. Accounts that sign in through the browser cannot be used here yet.")
		}
		return ErrPassword
	case s == http.StatusNotFound:
		return errors.New("There is no KyNotes server at that address.")
	case s == http.StatusTooManyRequests:
		return errors.New("Too many attempts. Wait a few minutes and try again.")
	case s == 0 && api.Offline(err):
		return errors.New("The server could not be reached. Check the address and your connection.\n" + err.Error())
	}
	return err
}

// identity opens the account's encryption key, or makes one on the account's first sign-in.
// It never replaces a key it cannot open.
func (p Password) identity(ctx context.Context, c *api.Client, params api.LoginParams, secret string, in api.Login) (engine.Account, error) {
	// The server does not send the name back; it is asked for the login salt with it later.
	account := engine.Account{Origin: c.Origin, UserID: in.User.ID, Username: p.Username}
	if !keyprotocol.ValidID("usr", in.User.ID) {
		return account, errors.New("the server's answer could not be read")
	}
	if k := in.User.AccountKind; k != "" && k != "user" {
		return account, errors.New("This account manages the server and has no notes. Sign in with a personal account.")
	}
	if in.PasswordChangeRequired {
		return account, errors.New("An administrator set this password. Sign in to the web app once to choose your own, then come back.")
	}
	kek, err := teamkeys.UserKEK(p.Password, params.LoginSalt, params.Iterations)
	if err != nil {
		return account, err
	}
	record := in.Identity
	if record == nil {
		if record, err = c.StepUp(ctx, secret); err != nil {
			return account, err
		}
	}
	if record == nil {
		private, public, err := teamkeys.GeneratePQIdentity(nil)
		if err != nil {
			return account, err
		}
		wrapped, err := teamkeys.SealIdentity(kek, private, in.User.ID)
		if err != nil {
			return account, err
		}
		made, err := c.PutIdentity(ctx, base64.StdEncoding.EncodeToString(public), identityWrap, base64.StdEncoding.EncodeToString(wrapped))
		if err == nil {
			account.DeviceID, account.OrgID, account.Private = made.DeviceID, made.OrgID, private
			return account, checkDevice(account)
		}
		if api.Status(err) != http.StatusConflict {
			return account, err
		}
		// Another device made it at the same moment: use that one.
		if record, err = c.StepUp(ctx, secret); err != nil {
			return account, err
		}
		if record == nil {
			return account, errors.New("This account's encryption key could not be set up. Sign in to the web app once, then come back.")
		}
	}
	if record.WrapAlg != identityWrap {
		return account, errors.New("This account's encryption key is not protected by its password, so this app cannot open it yet. In the web app, add your password to your encryption key.")
	}
	wrapped, _ := base64.StdEncoding.DecodeString(record.WrappedPrivateKey)
	private, err := teamkeys.OpenIdentity(kek, wrapped, in.User.ID)
	if err != nil {
		return account, errors.New("This account's encryption key does not open with this password.")
	}
	public, err := teamkeys.IdentityPublic(private)
	listed, _ := base64.StdEncoding.DecodeString(record.PublicKey)
	if err != nil || !bytes.Equal(public, listed) {
		return account, errors.New("The server lists a different encryption key than the one it stores. Sign-in was stopped.")
	}
	account.DeviceID, account.OrgID, account.Private = record.DeviceID, record.OrgID, private
	return account, checkDevice(account)
}

func checkDevice(a engine.Account) error {
	if !keyprotocol.ValidID("dev", a.DeviceID) {
		return errors.New("the server's answer could not be read")
	}
	return nil
}
