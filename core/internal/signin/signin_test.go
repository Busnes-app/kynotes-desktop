package signin

import (
	"context"
	"errors"
	"testing"
)

// The password goes nowhere: SignIn stops before it makes a client.
func TestPasswordIsNotSentToKrotri(t *testing.T) {
	krotriBuild(t)
	if _, err := (Password{"https://Notes.Krotri.App.", "ada", "secret"}).SignIn(context.Background()); !errors.Is(err, ErrKrotriAddress) {
		t.Error(err)
	}
}
