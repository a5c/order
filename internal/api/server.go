// Package api is the versioned HTTP API served by orderd.
package api

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/a5c/order/internal/auth"
	"github.com/a5c/order/internal/registry"
	"github.com/a5c/order/internal/secrets"
	"github.com/a5c/order/internal/storage"
)

//go:embed openapi.yaml
var openAPI embed.FS

type ctxKey int

const userKey ctxKey = 1

// Server serves /api/v1.
type Server struct {
	Store        *storage.Store
	Vault        *secrets.Vault
	Version      string
	TLS          bool
	SecureCookie bool
}

// Handler is the API mux with security headers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/meta", s.meta)
	mux.HandleFunc("GET /api/v1/openapi.yaml", s.openapi)
	mux.HandleFunc("POST /api/v1/setup", s.setup)
	mux.HandleFunc("POST /api/v1/login", s.login)
	mux.HandleFunc("POST /api/v1/logout", s.withUser(s.logout, true))
	mux.HandleFunc("GET /api/v1/me", s.withUser(s.me, false))

	mux.HandleFunc("GET /api/v1/devices", s.withUser(s.listDevices, false))
	mux.HandleFunc("POST /api/v1/devices", s.withUser(s.createDevice, true))
	mux.HandleFunc("GET /api/v1/devices/{id}", s.withUser(s.getDevice, false))
	mux.HandleFunc("PUT /api/v1/devices/{id}", s.withUser(s.updateDevice, true))
	mux.HandleFunc("DELETE /api/v1/devices/{id}", s.withUser(s.deleteDevice, true))

	mux.HandleFunc("GET /api/v1/datasets", s.withUser(s.listDatasets, false))
	mux.HandleFunc("POST /api/v1/datasets", s.withUser(s.createDataset, true))
	mux.HandleFunc("GET /api/v1/datasets/{id}", s.withUser(s.getDataset, false))
	mux.HandleFunc("PUT /api/v1/datasets/{id}", s.withUser(s.updateDataset, true))
	mux.HandleFunc("DELETE /api/v1/datasets/{id}", s.withUser(s.deleteDataset, true))
	mux.HandleFunc("POST /api/v1/datasets/{id}/copies", s.withUser(s.createCopy, true))
	mux.HandleFunc("POST /api/v1/datasets/{id}/snapshot", s.withUser(s.snapshotDataset, true))
	mux.HandleFunc("POST /api/v1/datasets/{id}/backup", s.withUser(s.enqueueBackup, true))
	mux.HandleFunc("POST /api/v1/datasets/{id}/verify", s.withUser(s.enqueueVerify, true))
	mux.HandleFunc("POST /api/v1/datasets/{id}/restore", s.withUser(s.enqueueRestore, true))
	mux.HandleFunc("GET /api/v1/repositories", s.withUser(s.listRepositories, false))
	mux.HandleFunc("POST /api/v1/repositories", s.withUser(s.createRepository, true))
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.withUser(s.getJob, false))
	mux.HandleFunc("PUT /api/v1/copies/{id}", s.withUser(s.updateCopy, true))
	mux.HandleFunc("DELETE /api/v1/copies/{id}", s.withUser(s.deleteCopy, true))

	mux.HandleFunc("POST /api/v1/enrollment-tokens", s.withUser(s.createEnrollment, true))
	mux.HandleFunc("GET /api/v1/agents", s.withUser(s.listAgents, false))
	mux.HandleFunc("POST /api/v1/agent/enroll", s.enroll)
	mux.HandleFunc("POST /api/v1/agent/report", s.report)
	mux.HandleFunc("POST /api/v1/agent/jobs/claim", s.claimJob)
	mux.HandleFunc("POST /api/v1/agent/jobs/{id}/progress", s.jobProgress)
	mux.HandleFunc("POST /api/v1/agent/jobs/{id}/complete", s.jobComplete)

	mux.HandleFunc("GET /api/v1/settings", s.withUser(s.getSettings, false))
	mux.HandleFunc("PUT /api/v1/settings", s.withUser(s.putSettings, true))
	mux.HandleFunc("GET /api/v1/secrets", s.withUser(s.listSecrets, false))
	mux.HandleFunc("PUT /api/v1/secrets/{name}", s.withUser(s.putSecret, true))
	mux.HandleFunc("POST /api/v1/secrets/resolve", s.withUser(s.resolveSecret, true))

	return securityHeaders(mux)
}

func (s *Server) withUser(next http.HandlerFunc, csrf bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if csrf && !csrfOK(r) {
			writeErr(w, http.StatusForbidden, "missing X-Order-Client header")
			return
		}
		c, err := r.Cookie(auth.SessionCookie)
		if err != nil || c.Value == "" {
			writeErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		user, err := s.Store.UserForSession(r.Context(), c.Value)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, user)))
	}
}

func csrfOK(r *http.Request) bool {
	return r.Header.Get(auth.CSRFHeader) == auth.CSRFValue
}

func currentUser(ctx context.Context) string {
	v, _ := ctx.Value(userKey).(string)
	return v
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	h, err := s.Store.Health(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "version": s.Version, "schema_version": h.SchemaVersion,
		"journal_mode": h.JournalMode, "role": h.Role, "controller_id": h.ControllerID,
	})
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.UserCount(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	dest, _ := s.Store.Setting(r.Context(), "destructive_operations_enabled")
	writeJSON(w, http.StatusOK, map[string]any{
		"version":                        s.Version,
		"setup_required":                 n == 0,
		"tls":                            s.TLS,
		"destructive_operations_enabled": dest == "true",
		"controller_id":                  s.Store.ControllerID(),
		"role":                           s.Store.Role(),
	})
}

func (s *Server) openapi(w http.ResponseWriter, r *http.Request) {
	b, err := openAPI.ReadFile("openapi.yaml")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	if err := s.Store.CreateUser(r.Context(), body.Username, body.Password); err != nil {
		s.fail(w, r, err)
		return
	}
	s.startSession(w, r, body.Username, body.Password, http.StatusCreated)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	s.startSession(w, r, body.Username, body.Password, http.StatusOK)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, username, password string, code int) {
	token, exp, err := s.Store.Login(r.Context(), username, password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.SecureCookie,
	})
	user, err := s.Store.UserForSession(r.Context(), token)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, code, map[string]string{"username": user})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.SessionCookie); err == nil {
		_ = s.Store.Logout(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name: auth.SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.SecureCookie,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"username": currentUser(r.Context())})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case errors.Is(err, registry.ErrInvalid), errors.Is(err, auth.ErrPasswordShort):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, storage.ErrBadCredentials), errors.Is(err, storage.ErrEnrollment):
		writeErr(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, storage.ErrDestructiveDisabled), errors.Is(err, storage.ErrNotLeader):
		writeErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, storage.ErrConflict), errors.Is(err, storage.ErrSetupExists):
		writeErr(w, http.StatusConflict, err.Error())
	default:
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any, max int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
		next.ServeHTTP(w, r)
	})
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	const p = "Bearer "
	if len(h) < len(p) || !strings.EqualFold(h[:len(p)], p) {
		return ""
	}
	return strings.TrimSpace(h[len(p):])
}

func decorate(d registry.Device, now time.Time) registry.Device {
	d.Warnings = registry.Warnings(d.WarrantyEnd, d.InsuranceEnd, now)
	return d
}
