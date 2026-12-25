package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

// Orchestrator runs projects one at a time against a Gateway.
type Orchestrator struct {
	GW           Gateway
	StatePath    string
	LocalRoot    string
	CheckDirs    map[string]string
	WaitSeconds  int           // kiro_result wait_seconds (spec: 30)
	PollInterval time.Duration // pause between non-terminal polls
	MaxBytes     int
	Now          func() time.Time
	Sleep        func(ctx context.Context, d time.Duration)
	Log          io.Writer
}

// Outcome is the final state of one project in a run.
type Outcome struct {
	Repo    string        `json:"repo"`
	Skipped bool          `json:"skipped,omitempty"`
	Record  Record        `json:"record"`
	Checks  []CheckResult `json:"checks,omitempty"`
}

func (o *Orchestrator) logf(format string, a ...any) {
	if o.Log != nil {
		fmt.Fprintf(o.Log, format+"\n", a...)
	}
}

func (o *Orchestrator) append(r Record) error {
	if o.StatePath == "" {
		return nil
	}
	return AppendRecord(o.StatePath, r)
}

// Prompt assembles the dispatch prompt for a project.
func (o *Orchestrator) Prompt(p Project) string {
	dir := ResolveDir(p.Repo, o.CheckDirs, o.LocalRoot)
	name, text, err := LoadSpec(p, dir)
	if err != nil {
		o.logf("warn: %s: %v (prompt sent without spec text)", p.Repo, err)
	}
	return BuildPrompt(p.Prompt, name, text)
}

// Readiness verifies the checkout when one is known, else reports unchecked.
func (o *Orchestrator) Readiness(p Project) (string, []CheckResult) {
	dir := ResolveDir(p.Repo, o.CheckDirs, o.LocalRoot)
	if dir == "" {
		return RdUnchecked, nil
	}
	rs := VerifyDir(dir, p.Checks)
	if AllOK(rs) {
		return RdVerified, rs
	}
	return RdUnverified, rs
}

// RunAll processes projects sequentially (concurrency 1), skipping repos
// already done in the ledger.
func (o *Orchestrator) RunAll(ctx context.Context, projects []Project) ([]Outcome, error) {
	prior, err := ReadLedger(o.StatePath)
	if o.StatePath == "" {
		prior, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	done := DoneRepos(prior)
	var outs []Outcome
	for _, p := range projects {
		if done[p.Repo] {
			o.logf("skip %s (already done)", p.Repo)
			var last Record
			for _, r := range prior {
				if r.Repo == p.Repo && r.Status == StDone {
					last = r
				}
			}
			outs = append(outs, Outcome{Repo: p.Repo, Skipped: true, Record: last})
			continue
		}
		out, err := o.runOne(ctx, p)
		if err != nil {
			return outs, err
		}
		outs = append(outs, out)
		if ctx.Err() != nil {
			break
		}
	}
	return outs, nil
}

func (o *Orchestrator) runOne(ctx context.Context, p Project) (Outcome, error) {
	start := o.Now()
	fail := func(jobID, session, status, detail string, outBytes int) (Outcome, error) {
		r := NewRecord(o.Now(), p.Repo, jobID, session, status, "", o.Now().Sub(start), outBytes, detail)
		return Outcome{Repo: p.Repo, Record: r}, o.append(r)
	}
	job, err := o.GW.Run(ctx, p.Repo, o.Prompt(p), p.TimeoutSeconds)
	if err != nil {
		return fail("", "", StFailed, "dispatch: "+err.Error(), 0)
	}
	if job.JobID == "" {
		return fail("", job.SessionID, StFailed, "dispatch: gateway returned no job_id", 0)
	}
	if err := o.append(NewRecord(o.Now(), p.Repo, job.JobID, job.SessionID, StDispatched, "", 0, 0, "")); err != nil {
		return Outcome{}, err
	}
	o.logf("dispatched %s job=%s", p.Repo, job.JobID)

	deadline := start.Add(time.Duration(p.TimeoutSeconds) * time.Second)
	session := job.SessionID
	errs := 0
	for {
		if ctx.Err() != nil {
			_ = o.GW.Cancel(context.Background(), job.JobID)
			return fail(job.JobID, session, StCanceled, "interrupted", 0)
		}
		if !o.Now().Before(deadline) {
			_ = o.GW.Cancel(ctx, job.JobID)
			return fail(job.JobID, session, StFailed, fmt.Sprintf("timeout after %ds", p.TimeoutSeconds), 0)
		}
		res, err := o.GW.Result(ctx, job.JobID, o.WaitSeconds, o.MaxBytes)
		if err != nil {
			errs++
			if errs >= 3 {
				return fail(job.JobID, session, StFailed, "poll: "+err.Error(), 0)
			}
			o.Sleep(ctx, o.PollInterval)
			continue
		}
		errs = 0
		if res.SessionID != "" {
			session = res.SessionID
		}
		switch res.Status {
		case StDone:
			rd, checks := o.Readiness(p)
			d := ""
			if rd == RdUnverified {
				d = failedChecks(checks)
			}
			r := NewRecord(o.Now(), p.Repo, job.JobID, session, StDone, rd, o.Now().Sub(start), len(res.Output), d)
			return Outcome{Repo: p.Repo, Record: r, Checks: checks}, o.append(r)
		case StFailed, StCanceled, StBlocked:
			d := res.Error
			if d == "" {
				d = "gateway reported " + res.Status
			}
			return fail(job.JobID, session, res.Status, d, len(res.Output))
		}
		o.Sleep(ctx, o.PollInterval)
	}
}

func failedChecks(rs []CheckResult) string {
	s := ""
	for _, r := range rs {
		if !r.OK {
			if s != "" {
				s += "; "
			}
			s += r.Name + ": " + r.Detail
		}
	}
	return s
}
