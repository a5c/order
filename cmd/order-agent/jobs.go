package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/a5c/order/internal/engine/kopia"
)

type claimedJob struct {
	Job struct {
		ID           string `json:"id"`
		Kind         string `json:"kind"`
		RepositoryID string `json:"repository_id"`
		SnapshotID   string `json:"snapshot_id"`
		RestorePath  string `json:"restore_path"`
		DatasetID    string `json:"dataset_id"`
	} `json:"job"`
	RepositoryPath string `json:"repository_path"`
	Password       string `json:"password"`
	SourcePath     string `json:"source_path"`
}

func tryJob(ctx context.Context, cfg agentConfig, dir string) error {
	status, raw, err := agentJSON(ctx, cfg, http.MethodPost, "/api/v1/agent/jobs/claim", nil)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if status != http.StatusOK {
		return fmt.Errorf("claim: %s", strings.TrimSpace(string(raw)))
	}
	var claim claimedJob
	if err := json.Unmarshal(raw, &claim); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "running %s job %s\n", claim.Job.Kind, claim.Job.ID)
	bin, err := kopia.ResolveBinary(cfg.KopiaPath)
	if err != nil {
		return finishJob(ctx, cfg, claim, kopia.Outcome{}, err)
	}
	root := filepath.Join(dir, "kopia")
	task := kopia.Task{
		Kind:        claim.Job.Kind,
		RepoPath:    claim.RepositoryPath,
		Password:    claim.Password,
		ConfigFile:  filepath.Join(root, claim.Job.RepositoryID+".config"),
		CacheDir:    filepath.Join(root, claim.Job.RepositoryID+".cache"),
		SourcePath:  claim.SourcePath,
		SnapshotID:  claim.Job.SnapshotID,
		RestorePath: claim.Job.RestorePath,
		DatasetID:   claim.Job.DatasetID,
	}
	var files, nbytes int64
	var pending strings.Builder
	last := time.Now()
	flush := func(force bool) {
		if !force && time.Since(last) < 2*time.Second {
			return
		}
		chunk := pending.String()
		pending.Reset()
		last = time.Now()
		body, _ := json.Marshal(map[string]any{"files": files, "bytes": nbytes, "log": chunk})
		_, _, _ = agentJSON(ctx, cfg, http.MethodPost, "/api/v1/agent/jobs/"+claim.Job.ID+"/progress", body)
	}
	runner := kopia.Runner{Bin: bin, VerifyPercent: 5}
	out, runErr := runner.Execute(ctx, task, func(p kopia.Progress) {
		if p.Files > 0 {
			files = p.Files
		}
		if p.Bytes > 0 {
			nbytes = p.Bytes
		}
		if p.Line != "" {
			pending.WriteString(p.Line)
			pending.WriteByte('\n')
		}
		flush(false)
	})
	flush(true)
	if out.Files == 0 {
		out.Files = files
	}
	if out.Bytes == 0 {
		out.Bytes = nbytes
	}
	return finishJob(ctx, cfg, claim, out, runErr)
}

func finishJob(ctx context.Context, cfg agentConfig, claim claimedJob, out kopia.Outcome, runErr error) error {
	status := "succeeded"
	msg := ""
	if runErr != nil {
		status = "failed"
		msg = kopia.Redact(runErr.Error(), claim.Password)
	}
	body, _ := json.Marshal(map[string]any{
		"status": status, "error": msg, "snapshot_id": out.SnapshotID,
		"file_count": out.Files, "size_bytes": out.Bytes,
	})
	code, raw, err := agentJSON(ctx, cfg, http.MethodPost, "/api/v1/agent/jobs/"+claim.Job.ID+"/complete", body)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("complete job: %s", strings.TrimSpace(string(raw)))
	}
	if runErr != nil {
		return runErr
	}
	fmt.Fprintf(os.Stderr, "job %s %s\n", claim.Job.ID, status)
	return nil
}

func agentJSON(ctx context.Context, cfg agentConfig, method, path string, body []byte) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfg.Server+path, rdr)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := httpClient(cfg.Insecure).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, raw, nil
}
