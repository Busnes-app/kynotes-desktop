package signin

import (
	"context"
	"errors"
	"testing"

	"github.com/Busnes-app/kynotes-desktop/core/internal/api"
	"github.com/Busnes-app/kynotes-desktop/core/internal/brand"
)

// The password goes nowhere: SignIn stops before it makes a client.
func TestPasswordIsNotSentToKrotri(t *testing.T) {
	id, domain := brand.ID, brand.Domain
	brand.ID, brand.Domain = "krotri", "krotri.app"
	t.Cleanup(func() { brand.ID, brand.Domain = id, domain })
	if _, err := (Password{"https://Notes.Krotri.App.", "ada", "secret"}).SignIn(context.Background()); !errors.Is(err, api.ErrKrotriAddress) {
		t.Error(err)
	}
}
