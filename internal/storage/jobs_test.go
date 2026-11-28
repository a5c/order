package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/a5c/order/internal/coverage"
	"github.com/a5c/order/internal/registry"
	"github.com/a5c/order/internal/telemetry"
)

func reportWithSerial(serial string) telemetry.Report {
	return telemetry.Report{
		Hostname:        "pc",
		OS:              "windows",
		SerialNumber:    serial,
		SerialAvailable: true,
		CollectedAt:     time.Now().UTC(),
		Battery:         telemetry.Battery{Available: false, State: "unavailable"},
	}
}

func TestJobLeaseStateMachine(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	repo, err := s.CreateRepository(ctx, "disk", `D:\Backups\order`, "secret://kopia-test")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := s.CreateDevice(ctx, registry.Device{Name: "pc", Type: "pc", SerialNumber: "JOB-1"})
	if err != nil {
		t.Fatal(err)
	}
	ds, err := s.CreateDataset(ctx, registry.Dataset{Name: "docs", DeviceID: dev.ID, Path: `D:\Docs`, Importance: "high", RepositoryID: repo.ID})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.CreateEnrollmentToken(ctx, "pc", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentID, _, err := s.EnrollAgent(ctx, tok.Token, "pc")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.IngestTelemetry(ctx, agentID, reportWithSerial(dev.SerialNumber)); err != nil {
		t.Fatal(err)
	}
	job, err := s.EnqueueJob(ctx, JobBackup, ds.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.EnqueueJob(ctx, JobBackup, ds.ID, "", "")
	if err != nil || again.ID != job.ID {
		t.Fatalf("duplicate enqueue %+v %v", again, err)
	}
	now := time.Now().UTC()
	claimed, ok, err := s.ClaimNextJob(ctx, agentID, now)
	if err != nil || !ok || claimed.ID != job.ID || claimed.Status != JobRunning || claimed.Attempt != 1 {
		t.Fatalf("claim %+v ok=%v err=%v", claimed, ok, err)
	}
	if _, ok, err := s.ClaimNextJob(ctx, agentID, now); err != nil || ok {
		t.Fatalf("second claim ok=%v err=%v", ok, err)
	}
	if err := s.Heartbeat(ctx, agentID, job.ID, 3, 100, "hashed 3", now); err != nil {
		t.Fatal(err)
	}
	if err := s.Heartbeat(ctx, "other-agent", job.ID, 1, 1, "nope", now); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign heartbeat %v", err)
	}
	done, err := s.CompleteJob(ctx, agentID, CompleteInput{JobID: job.ID, Status: JobSucceeded, SnapshotID: "snap1", FileCount: 3, SizeBytes: 100}, now)
	if err != nil || done.Status != JobSucceeded || done.ResultSnapshotID != "snap1" {
		t.Fatalf("complete %+v %v", done, err)
	}
	if _, err := s.CompleteJob(ctx, agentID, CompleteInput{JobID: job.ID, Status: JobSucceeded, SnapshotID: "snap1"}, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("second complete %v", err)
	}
	snaps, err := s.ListSnapshots(ctx, ds.ID)
	if err != nil || len(snaps) != 1 || snaps[0].EngineSnapshotID != "snap1" {
		t.Fatalf("snaps %+v %v", snaps, err)
	}
	copies, err := s.ListCopies(ctx, ds.ID)
	if err != nil || len(copies) != 1 || copies[0].Kind != coverage.KindBackup {
		t.Fatalf("copies %+v %v", copies, err)
	}
	vjob, err := s.EnqueueJob(ctx, JobVerify, ds.ID, "snap1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ClaimNextJob(ctx, agentID, now); err != nil || !ok {
		t.Fatal(err)
	}
	if _, err := s.CompleteJob(ctx, agentID, CompleteInput{JobID: vjob.ID, Status: JobSucceeded}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	copies, err = s.ListCopies(ctx, ds.ID)
	if err != nil || copies[0].LastVerified == "" {
		t.Fatalf("verified copy %+v %v", copies, err)
	}
}

func TestLeaseExpiryRetriesThenFails(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	repo, err := s.CreateRepository(ctx, "disk", "/tmp/repo", "secret://kopia-test")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := s.CreateDevice(ctx, registry.Device{Name: "pc", SerialNumber: "JOB-2"})
	if err != nil {
		t.Fatal(err)
	}
	ds, err := s.CreateDataset(ctx, registry.Dataset{Name: "docs", DeviceID: dev.ID, Path: "/tmp/docs", RepositoryID: repo.ID})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.CreateEnrollmentToken(ctx, "pc", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentID, _, err := s.EnrollAgent(ctx, tok.Token, "pc")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.IngestTelemetry(ctx, agentID, reportWithSerial("JOB-2")); err != nil {
		t.Fatal(err)
	}
	job, err := s.EnqueueJob(ctx, JobBackup, ds.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for attempt := 1; attempt <= MaxJobAttempts; attempt++ {
		claimed, ok, err := s.ClaimNextJob(ctx, agentID, start)
		if err != nil || !ok {
			t.Fatalf("claim %d %+v %v", attempt, claimed, err)
		}
		if claimed.Attempt != attempt {
			t.Fatalf("attempt %d got %d", attempt, claimed.Attempt)
		}
		requeued, failed, err := s.ExpireLeases(ctx, start.Add(JobLease+time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if attempt < MaxJobAttempts {
			if requeued != 1 || failed != 0 {
				t.Fatalf("expire attempt %d requeued=%d failed=%d", attempt, requeued, failed)
			}
		} else if failed != 1 || requeued != 0 {
			t.Fatalf("final expire requeued=%d failed=%d", requeued, failed)
		}
	}
	got, err := s.GetJob(ctx, job.ID)
	if err != nil || got.Status != JobFailed {
		t.Fatalf("final %+v %v", got, err)
	}
	if _, ok, err := s.ClaimNextJob(ctx, agentID, start); err != nil || ok {
		t.Fatal("failed job was claimed again")
	}
}

func TestEnqueueDueOncePerDay(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	repo, err := s.CreateRepository(ctx, "disk", "/tmp/repo", "secret://kopia-test")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := s.CreateDevice(ctx, registry.Device{Name: "pc", SerialNumber: "JOB-3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateDataset(ctx, registry.Dataset{Name: "docs", DeviceID: dev.ID, Path: "/tmp/docs", RepositoryID: repo.ID, BackupTime: "07:30"}); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 11, 28, 7, 30, 10, 0, time.UTC)
	n, err := s.EnqueueDueBackups(ctx, when)
	if err != nil || n != 1 {
		t.Fatalf("first %d %v", n, err)
	}
	n, err = s.EnqueueDueBackups(ctx, when.Add(20*time.Second))
	if err != nil || n != 0 {
		t.Fatalf("second %d %v", n, err)
	}
}

func TestRestoreRequiresSnapshot(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	repo, err := s.CreateRepository(ctx, "disk", "/tmp/repo", "secret://kopia-test")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := s.CreateDevice(ctx, registry.Device{Name: "pc", SerialNumber: "JOB-4"})
	if err != nil {
		t.Fatal(err)
	}
	ds, err := s.CreateDataset(ctx, registry.Dataset{Name: "docs", DeviceID: dev.ID, Path: "/tmp/docs", RepositoryID: repo.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnqueueJob(ctx, JobRestore, ds.ID, "", `D:\restore`); !errors.Is(err, registry.ErrInvalid) {
		t.Fatal(err)
	}
}
