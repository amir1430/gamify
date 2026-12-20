// Package guest is the auth provider for playing without an account: on first launch the client
// makes a random secret, keeps it (localStorage, the keychain) and posts it to /auth/guest as
// {"secret": …} on every login. The server stores no secret: the identity's subject is its
// SHA-256, so whoever holds the secret is the player.
//
// A guest who loses the secret (clears storage, changes device) loses the account. Offer an
// upgrade: auth.link another login (oidc, password, telegram) to the guest's user, then either one
// logs in.
package guest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/amir1430/gamify/auth"
)

// MinSecret is the shortest secret accepted, in characters: 22 base64url characters are 128 bits
// (crypto.randomUUID() without dashes, 32 hex characters, passes too).
const MinSecret = 22

const maxSecret = 512

type Provider struct{}

var _ auth.Provider = Provider{}

func New() Provider { return Provider{} }

func (Provider) Name() string { return "guest" }

func (Provider) Verify(_ context.Context, credential json.RawMessage, _ time.Time) (auth.Identity, error) {
	var c struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(credential, &c); err != nil || len(c.Secret) < MinSecret || len(c.Secret) > maxSecret || !b64url(c.Secret) {
		return auth.Identity{}, fmt.Errorf(`%w: want {"secret": …}, %d to %d characters of A-Z a-z 0-9 - _`, auth.ErrInvalidCredential, MinSecret, maxSecret)
	}
	sum := sha256.Sum256([]byte(c.Secret))
	return auth.Identity{Provider: "guest", Subject: hex.EncodeToString(sum[:])}, nil
}

func b64url(s string) bool {
	for _, r := range s {
		if !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
