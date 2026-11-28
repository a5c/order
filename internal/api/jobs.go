package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/a5c/order/internal/storage"
)

func (s *Server) listRepositories(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListRepositories(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repositories": list})
}

func (s *Server) createRepository(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		Path     string `json:"path"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &body, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	if s.Vault == nil {
		writeErr(w, http.StatusInternalServerError, "vault is not configured")
		return
	}
	if len(body.Password) < 10 {
		writeErr(w, http.StatusBadRequest, "repository password must be at least 10 characters")
		return
	}
	repo, err := s.Store.CreateRepository(r.Context(), body.Name, body.Path, "secret://placeholder")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	secretName := "kopia-" + repo.ID
	if err := s.Vault.Set(secretName, body.Password); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Store.SetRepositoryPasswordRef(r.Context(), repo.ID, "secret://"+secretName); err != nil {
		s.fail(w, r, err)
		return
	}
	repo.PasswordRef = "secret://" + secretName
	writeJSON(w, http.StatusCreated, repo)
}

func (s *Server) enqueueBackup(w http.ResponseWriter, r *http.Request) {
	s.enqueue(w, r, storage.JobBackup)
}

func (s *Server) enqueueVerify(w http.ResponseWriter, r *http.Request) {
	s.enqueue(w, r, storage.JobVerify)
}

func (s *Server) enqueueRestore(w http.ResponseWriter, r *http.Request) {
	s.enqueue(w, r, storage.JobRestore)
}

func (s *Server) enqueue(w http.ResponseWriter, r *http.Request, kind string) {
	var body struct {
		SnapshotID  string `json:"snapshot_id"`
		RestorePath string `json:"restore_path"`
		TargetPath  string `json:"target_path"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(w, r, &body, 1<<16); err != nil {
			writeErr(w, http.StatusBadRequest, "malformed json")
			return
		}
	}
	target := body.RestorePath
	if target == "" {
		target = body.TargetPath
	}
	job, err := s.Store.EnqueueJob(r.Context(), kind, r.PathValue("id"), body.SnapshotID, target)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.Store.GetJob(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) claimJob(w http.ResponseWriter, r *http.Request) {
	agentID, err := s.Store.AgentIDForToken(r.Context(), bearer(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	job, ok, err := s.Store.ClaimNextJob(r.Context(), agentID, time.Now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	repo, err := s.Store.GetRepository(r.Context(), job.RepositoryID)
	if err != nil {
		_, _ = s.Store.CompleteJob(r.Context(), agentID, storage.CompleteInput{JobID: job.ID, Status: storage.JobFailed, Error: "repository missing"}, time.Now())
		s.fail(w, r, err)
		return
	}
	password := ""
	if s.Vault == nil {
		err = errors.New("vault is not configured")
	} else {
		password, err = s.Vault.Resolve(repo.PasswordRef)
	}
	if err != nil {
		_, _ = s.Store.CompleteJob(r.Context(), agentID, storage.CompleteInput{JobID: job.ID, Status: storage.JobFailed, Error: "repository password unavailable"}, time.Now())
		writeErr(w, http.StatusInternalServerError, "repository password unavailable")
		return
	}
	ds, err := s.Store.GetDataset(r.Context(), job.DatasetID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"job":             job,
		"repository_path": repo.Path,
		"repository_name": repo.Name,
		"password":        password,
		"source_path":     ds.Path,
	})
}

var errVault = errString("vault is not configured")

type errString string

func (e errString) Error() string { return string(e) }

func (s *Server) jobProgress(w http.ResponseWriter, r *http.Request) {
	agentID, err := s.Store.AgentIDForToken(r.Context(), bearer(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		Files int64  `json:"files"`
		Bytes int64  `json:"bytes"`
		Log   string `json:"log"`
	}
	if err := readJSON(w, r, &body, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	body.Log = stripSecrets(body.Log)
	if err := s.Store.Heartbeat(r.Context(), agentID, r.PathValue("id"), body.Files, body.Bytes, body.Log, time.Now()); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) jobComplete(w http.ResponseWriter, r *http.Request) {
	agentID, err := s.Store.AgentIDForToken(r.Context(), bearer(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		Status     string `json:"status"`
		Error      string `json:"error"`
		SnapshotID string `json:"snapshot_id"`
		FileCount  int64  `json:"file_count"`
		SizeBytes  int64  `json:"size_bytes"`
	}
	if err := readJSON(w, r, &body, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	job, err := s.Store.CompleteJob(r.Context(), agentID, storage.CompleteInput{
		JobID: r.PathValue("id"), Status: body.Status, Error: stripSecrets(body.Error),
		SnapshotID: body.SnapshotID, FileCount: body.FileCount, SizeBytes: body.SizeBytes,
	}, time.Now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func stripSecrets(s string) string {
	if strings.Contains(strings.ToLower(s), "password=") {
		return "redacted"
	}
	return s
}
