package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"rsg/internal/platform/db"
	"rsg/internal/platform/task"
	"rsg/internal/repository/format/docker"
	"rsg/internal/repository/maintain"
	"rsg/internal/repository/move"
	"rsg/internal/supplychain/intel"
)

// newJobs registers the background job handlers and ensures their schedules.
func newJobs(ctx context.Context, s *services, reg prometheus.Registerer) (*task.Runner, error) {
	jobs := task.New(s.pool, s.log, 4, reg)
	jobs.Register("blob-gc", func(ctx context.Context, j *task.Job) error {
		_, err := s.blobs.GC(ctx, time.Hour, j.Logf)
		return err
	})
	jobs.Register("db-maintenance", func(ctx context.Context, j *task.Job) error {
		n, err := db.EnsurePartitions(ctx, s.pool)
		if err != nil {
			return err
		}
		j.Logf("partitions created: %d", n)
		if _, err := s.retain.Prune(ctx, j.Logf); err != nil {
			return err
		}
		m, err := s.authn.DeleteExpiredSessions(ctx)
		j.Logf("expired sessions deleted: %d", m)
		return err
	})
	jobs.Register("docker-gc", func(ctx context.Context, j *task.Job) error {
		u, b, err := s.docker.GC(ctx)
		j.Logf("upload sessions expired: %d, unreferenced layers removed: %d", u, b)
		return err
	})
	jobs.Register("intel-sync", func(ctx context.Context, j *task.Job) error {
		var p intel.SyncPayload
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return err
		}
		return s.intel.Sync(ctx, p, j.Logf)
	})
	jobs.Register("intel-reevaluate", func(ctx context.Context, j *task.Job) error {
		return s.findings.Reevaluate(ctx, j.Logf)
	})
	jobs.Register("cleanup", func(ctx context.Context, j *task.Job) error {
		return s.cleanup.Run(ctx, j.Logf)
	})
	reg.MustRegister(s.findings.Collector())
	jobs.Register("external-recheck", func(ctx context.Context, j *task.Job) error {
		return s.external.Recheck(ctx, j.Logf)
	})
	jobs.Register(move.JobType, s.mover.Run)
	jobs.Register(maintain.JobType, s.maintain.RunRebuild)
	jobs.Register(docker.ScanJob, s.docker.RunScan)
	jobs.Register(docker.RescanJob, s.docker.RescanAll)
	jobs.Register("scanner-db-sync", func(ctx context.Context, j *task.Job) error {
		changed, err := s.scanner.Sync(ctx, j.Logf)
		if changed {
			if qerr := task.Enqueue(ctx, s.pool, docker.RescanJob, struct{}{}); qerr != nil && err == nil {
				err = qerr
			}
		} else if s.scanner.Ready() {
			n, qerr := s.docker.RescanNoData(ctx)
			j.Logf("scans without a database queued again: %d", n)
			if qerr != nil && err == nil {
				err = qerr
			}
		}
		return err
	})
	if err := jobs.Recover(ctx); err != nil { // before anything resumes work from the job table
		return nil, err
	}
	if err := s.docker.ResumeScans(ctx); err != nil {
		return nil, err
	}
	if err := s.mover.Resume(ctx); err != nil {
		return nil, err
	}
	for _, t := range []struct{ name, schedule string }{{"blob-gc", "30 3 * * *"}, {"db-maintenance", "10 0 * * *"}, {"docker-gc", "30 2 * * *"}, {"cleanup", "30 1 * * *"}, {"external-recheck", "15 * * * *"}, {"scanner-db-sync", "0 3 * * *"}} {
		if err := jobs.EnsureTask(ctx, t.name, t.name, t.schedule, nil); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}
