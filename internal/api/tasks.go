package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"rsg/internal/platform/httpjson"
	"rsg/internal/platform/task"
	"rsg/internal/repository/move"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
)

func (a *API) listTasks(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("tasks", "read")) {
		return
	}
	out, err := task.Tasks(r.Context(), a.pool)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

func (a *API) runTask(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("tasks", "edit")) {
		return
	}
	id, err := task.RunNow(r.Context(), a.pool, r.PathValue("name"), auth.AuditEntry(r, "task.run", "", "", nil))
	switch {
	case errors.Is(err, task.ErrNoTask):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, task.ErrRunning):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case err != nil:
		a.internal(w, r, err)
	default:
		httpjson.Write(w, http.StatusAccepted, map[string]int64{"id": id})
	}
}

// updateTask: PUT /api/v1/tasks/{name} sets the schedule and enabled (spec 034).
func (a *API) updateTask(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("tasks", "edit")) {
		return
	}
	var in struct {
		Schedule string `json:"schedule"`
		Enabled  *bool  `json:"enabled"`
	}
	if !httpjson.Decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid task", map[string]string{"enabled": "required"})
		return
	}
	name := r.PathValue("name")
	err := task.UpdateTask(r.Context(), a.pool, name, in.Schedule, *in.Enabled, auth.AuditEntry(r, "task.update", "", "", nil))
	switch {
	case errors.Is(err, task.ErrNoTask):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, task.ErrOwned):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case err != nil && task.ValidSchedule(in.Schedule) != nil:
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid task", map[string]string{"schedule": err.Error()})
	case err != nil:
		a.internal(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// cancelJob: POST /api/v1/jobs/{id}/cancel (spec 034). Moves are not
// cancellable: they own the repository's moving state and resume at start.
func (a *API) cancelJob(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("tasks", "edit")) {
		return
	}
	id := intParam(r.PathValue("id"))
	j, err := task.JobByID(r.Context(), a.pool, id)
	switch {
	case err != nil:
		a.internal(w, r, err)
		return
	case j == nil:
		httpjson.Error(w, http.StatusNotFound, "job not found", nil)
		return
	case j.Type == move.JobType:
		httpjson.Error(w, http.StatusConflict, "a blob store move cannot be cancelled", nil)
		return
	}
	err = task.CancelJob(r.Context(), a.pool, id, auth.AuditEntry(r, "job.cancel", "", "", nil))
	switch {
	case errors.Is(err, task.ErrNoJob):
		httpjson.Error(w, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, task.ErrFinished):
		httpjson.Error(w, http.StatusConflict, err.Error(), nil)
	case err != nil:
		a.internal(w, r, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

func (a *API) listJobs(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("tasks", "read")) {
		return
	}
	q := r.URL.Query()
	out, err := task.Jobs(r.Context(), a.pool, task.JobFilter{
		Task: q.Get("task"), Status: q.Get("status"), Q: q.Get("q"), Before: intParam(q.Get("before")), Limit: int(intParam(q.Get("limit"))),
	})
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

func (a *API) getJob(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("tasks", "read")) {
		return
	}
	j, err := task.JobByID(r.Context(), a.pool, intParam(r.PathValue("id")))
	switch {
	case err != nil:
		a.internal(w, r, err)
	case j == nil:
		httpjson.Error(w, http.StatusNotFound, "job not found", nil)
	default:
		httpjson.Write(w, http.StatusOK, j)
	}
}

func (a *API) listAuditActions(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("audit", "read")) {
		return
	}
	out, err := audit.Actions(r.Context(), a.pool)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

func (a *API) listAudit(w http.ResponseWriter, r *http.Request) {
	if !need(w, r, sysPerm("audit", "read")) {
		return
	}
	q := r.URL.Query()
	f := audit.Filter{Actor: q.Get("actor"), Action: q.Get("action"), Target: q.Get("target"),
		Before: intParam(q.Get("before")), Limit: int(intParam(q.Get("limit")))}
	fields := map[string]string{}
	for _, p := range []struct {
		name string
		dst  **time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := q.Get(p.name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				fields[p.name] = "must be an RFC 3339 time"
				continue
			}
			*p.dst = &t
		}
	}
	if len(fields) > 0 {
		httpjson.Error(w, http.StatusUnprocessableEntity, "invalid filter", fields)
		return
	}
	out, err := audit.Query(r.Context(), a.pool, f)
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, out)
}

// intParam parses a non-negative integer; anything else reads as 0 (the default).
func intParam(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
