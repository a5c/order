package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/a5c/order/internal/coverage"
	"github.com/a5c/order/internal/registry"
	"github.com/a5c/order/internal/storage"
)

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListDevices(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now := time.Now()
	for i := range list {
		list[i] = decorate(list[i], now)
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": list})
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	var d registry.Device
	if err := readJSON(w, r, &d, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	created, err := s.Store.CreateDevice(r.Context(), d)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, decorate(created, time.Now()))
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	d, err := s.Store.GetDevice(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d = decorate(d, time.Now())
	var agent any
	var telem any
	if d.AgentID != "" {
		ag, raw, err := s.Store.GetAgent(r.Context(), d.AgentID)
		if err == nil {
			agent = ag
			if len(raw) > 0 {
				var parsed map[string]any
				if json.Unmarshal(raw, &parsed) == nil {
					telem = parsed
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": d, "agent": agent, "telemetry": telem})
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	var d registry.Device
	if err := readJSON(w, r, &d, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	d.ID = r.PathValue("id")
	updated, err := s.Store.UpdateDevice(r.Context(), d)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, decorate(updated, time.Now()))
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteDevice(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type datasetView struct {
	Dataset   registry.Dataset         `json:"dataset"`
	Copies    []registry.Copy          `json:"copies"`
	Grade     coverage.Grade           `json:"grade"`
	Snapshots []storage.SnapshotRecord `json:"snapshots"`
	Jobs      []storage.Job            `json:"jobs"`
}

func (s *Server) datasetView(r *http.Request, d registry.Dataset) (datasetView, error) {
	copies, err := s.Store.ListCopies(r.Context(), d.ID)
	if err != nil {
		return datasetView{}, err
	}
	kinds := make([]string, len(copies))
	for i, c := range copies {
		kinds[i] = c.Kind
	}
	snaps, err := s.Store.ListSnapshots(r.Context(), d.ID)
	if err != nil {
		return datasetView{}, err
	}
	jobs, err := s.Store.ListJobs(r.Context(), d.ID)
	if err != nil {
		return datasetView{}, err
	}
	return datasetView{Dataset: d, Copies: copies, Grade: coverage.GradeCopies(kinds), Snapshots: snaps, Jobs: jobs}, nil
}

func (s *Server) listDatasets(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListDatasets(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := make([]datasetView, 0, len(list))
	for _, d := range list {
		v, err := s.datasetView(r, d)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		views = append(views, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"datasets": views})
}

func (s *Server) createDataset(w http.ResponseWriter, r *http.Request) {
	var d registry.Dataset
	if err := readJSON(w, r, &d, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	created, err := s.Store.CreateDataset(r.Context(), d)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.datasetView(r, created)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) getDataset(w http.ResponseWriter, r *http.Request) {
	d, err := s.Store.GetDataset(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.datasetView(r, d)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) updateDataset(w http.ResponseWriter, r *http.Request) {
	var d registry.Dataset
	if err := readJSON(w, r, &d, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	d.ID = r.PathValue("id")
	updated, err := s.Store.UpdateDataset(r.Context(), d)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v, err := s.datasetView(r, updated)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) deleteDataset(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteDataset(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createCopy(w http.ResponseWriter, r *http.Request) {
	var c registry.Copy
	if err := readJSON(w, r, &c, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	c.DatasetID = r.PathValue("id")
	created, err := s.Store.CreateCopy(r.Context(), c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) updateCopy(w http.ResponseWriter, r *http.Request) {
	var c registry.Copy
	if err := readJSON(w, r, &c, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "malformed json")
		return
	}
	c.ID = r.PathValue("id")
	updated, err := s.Store.UpdateCopy(r.Context(), c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) deleteCopy(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteCopy(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) snapshotDataset(w http.ResponseWriter, r *http.Request) {
	s.enqueue(w, r, storage.JobBackup)
}
