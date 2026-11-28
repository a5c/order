package api

import (
	"net/http"
	"time"

	"github.com/a5c/order/internal/telemetry"
)

func (s *Server) createEnrollment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label    string `json:"label"`
		TTLHours int    `json:"ttl_hours"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(w, r, &body, 1<<16); err != nil {
			writeErr(w, http.StatusBadRequest, "malformed json")
			return
		}
	}
	ttl := time.Duration(body.TTLHours) * time.Hour
	tok, err := s.Store.CreateEnrollmentToken(r.Context(), body.Label, ttl)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, tok)
}

func (s *Server) listAgents(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListAgents(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": list})
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token    string `json:"token"`
		Hostname string `json:"hostname"`
	}
	if err := readJSON(w, r, &body, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	id, token, err := s.Store.EnrollAgent(r.Context(), body.Token, body.Hostname)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"agent_id": id, "token": token})
}

func (s *Server) report(w http.ResponseWriter, r *http.Request) {
	agentID, err := s.Store.AgentIDForToken(r.Context(), bearer(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var report telemetry.Report
	if err := readJSON(w, r, &report, 2<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	if report.CollectedAt.IsZero() {
		report.CollectedAt = time.Now().UTC()
	}
	if err := s.Store.IngestTelemetry(r.Context(), agentID, report); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	dest, err := s.Store.Setting(r.Context(), "destructive_operations_enabled")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"destructive_operations_enabled": dest == "true",
		"controller_id":                  s.Store.ControllerID(),
		"role":                           s.Store.Role(),
		"version":                        s.Version,
		"sync":                           "not_enabled",
	})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Destructive *bool `json:"destructive_operations_enabled"`
	}
	if err := readJSON(w, r, &body, 1<<16); err != nil || body.Destructive == nil {
		writeErr(w, http.StatusBadRequest, "destructive_operations_enabled is required")
		return
	}
	val := "false"
	if *body.Destructive {
		val = "true"
	}
	if err := s.Store.SetSetting(r.Context(), "destructive_operations_enabled", val); err != nil {
		s.fail(w, r, err)
		return
	}
	s.getSettings(w, r)
}

func (s *Server) listSecrets(w http.ResponseWriter, r *http.Request) {
	if s.Vault == nil {
		writeJSON(w, http.StatusOK, map[string]any{"secrets": []string{}})
		return
	}
	names, err := s.Vault.Names()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"secrets": names})
}

func (s *Server) putSecret(w http.ResponseWriter, r *http.Request) {
	if s.Vault == nil {
		writeErr(w, http.StatusInternalServerError, "vault is not configured")
		return
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := readJSON(w, r, &body, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	if err := s.Vault.Set(r.PathValue("name"), body.Value); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) resolveSecret(w http.ResponseWriter, r *http.Request) {
	if s.Vault == nil {
		writeErr(w, http.StatusInternalServerError, "vault is not configured")
		return
	}
	var body struct {
		Ref string `json:"ref"`
	}
	if err := readJSON(w, r, &body, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	val, err := s.Vault.Resolve(body.Ref)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"value": val})
}
