package guest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amir1430/gamify/auth"
)

func TestVerify(t *testing.T) {
	p := New()
	a, err := p.Verify(context.Background(), []byte(`{"secret":"abcdefghijklmnopqrstuvwxyz0123-_"}`), time.Now())
	if err != nil || a.Provider != "guest" || len(a.Subject) != 64 {
		t.Fatalf("got %+v, %v", a, err)
	}
	b, _ := p.Verify(context.Background(), []byte(`{"secret":"abcdefghijklmnopqrstuvwxyz0123-_"}`), time.Now())
	c, _ := p.Verify(context.Background(), []byte(`{"secret":"Abcdefghijklmnopqrstuvwxyz0123-_"}`), time.Now())
	if a.Subject != b.Subject || a.Subject == c.Subject {
		t.Fatal("same secret must give the same subject, another secret another one")
	}
	if strings.Contains(a.Subject, "abcdef") {
		t.Fatal("subject leaks the secret")
	}
	for _, bad := range []string{``, `{}`, `{"secret":"short"}`, `{"secret":"has space has space has space"}`,
		`{"secret":"` + strings.Repeat("a", maxSecret+1) + `"}`, `{"secret":"abcdefghijklmnopqrstuvwxyz+/=="}`} {
		if _, err := p.Verify(context.Background(), []byte(bad), time.Now()); !errors.Is(err, auth.ErrInvalidCredential) {
			t.Errorf("%s: err = %v", bad, err)
		}
	}
}
