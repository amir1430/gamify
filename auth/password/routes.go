package password

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

// Routes adds sign-up and, with Send, email verification and password reset to mux (the app's
// a.HTTP), next to the login route POST /auth/password.
func (p *Provider) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/password/signup", handle(func(r *http.Request, b body) error {
		_, err := p.Signup(r.Context(), b.Email, b.Password, time.Now())
		return err
	}, http.StatusCreated))
	if p.cfg.Send == nil {
		return
	}
	mux.HandleFunc("POST /auth/password/verify", handle(func(r *http.Request, b body) error {
		return p.ConfirmEmail(r.Context(), b.Token, time.Now())
	}, http.StatusNoContent))
	mux.HandleFunc("POST /auth/password/forgot", handle(func(r *http.Request, b body) error {
		return p.Forgot(r.Context(), b.Email, time.Now())
	}, http.StatusNoContent))
	mux.HandleFunc("POST /auth/password/reset", handle(func(r *http.Request, b body) error {
		return p.Reset(r.Context(), b.Token, b.Password, time.Now())
	}, http.StatusNoContent))
}

type body struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Token    string `json:"token"`
}

func handle(f func(*http.Request, body) error, ok int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b body
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b); err != nil {
			reply(w, http.StatusBadRequest, "bad_request", "want a JSON body")
			return
		}
		switch err := f(r, b); {
		case err == nil:
			w.WriteHeader(ok)
		case errors.Is(err, ErrEmailTaken):
			reply(w, http.StatusConflict, "email_taken", "an account with this email exists")
		case errors.Is(err, ErrBadEmail):
			reply(w, http.StatusBadRequest, "bad_email", "not an email address")
		case errors.Is(err, ErrWeakPassword):
			reply(w, http.StatusBadRequest, "weak_password", "password too short")
		case errors.Is(err, ErrBadToken):
			reply(w, http.StatusBadRequest, "bad_token", "invalid or expired link")
		default:
			slog.ErrorContext(r.Context(), "password", "path", r.URL.Path, "err", err)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}
}

func reply(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code, "message": msg})
}
