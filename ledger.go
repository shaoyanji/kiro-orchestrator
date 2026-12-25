package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"
)

// Record is one append-only ledger line.
type Record struct {
	Timestamp   string `json:"ts"`
	Repo        string `json:"repo"`
	JobID       string `json:"job_id"`
	SessionID   string `json:"session_id"`
	Status      string `json:"status"`
	Readiness   string `json:"readiness,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	OutputBytes int    `json:"output_bytes"`
	Detail      string `json:"detail,omitempty"`
	Bagua       Bagua  `json:"bagua"`
}

// NewRecord stamps a record and attaches its Bagua object.
func NewRecord(now time.Time, repo, jobID, sessionID, status, readiness string, d time.Duration, outBytes int, detail string) Record {
	return Record{
		Timestamp: now.UTC().Format(time.RFC3339), Repo: repo, JobID: jobID, SessionID: sessionID,
		Status: status, Readiness: readiness, DurationMS: d.Milliseconds(), OutputBytes: outBytes,
		Detail: detail, Bagua: BaguaFor(status, readiness),
	}
}

// AppendRecord appends one JSON line to path (created if missing).
func AppendRecord(path string, r Record) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReadLedger loads all records. A missing file yields no records.
func ReadLedger(path string) ([]Record, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var r Record
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

// LatestByRepo returns the last record per repo, sorted by repo.
func LatestByRepo(rs []Record) []Record {
	m := map[string]Record{}
	for _, r := range rs {
		m[r.Repo] = r
	}
	out := make([]Record, 0, len(m))
	for _, r := range m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Repo < out[j].Repo })
	return out
}

// DoneRepos is the set of repos whose record history contains status done.
func DoneRepos(rs []Record) map[string]bool {
	m := map[string]bool{}
	for _, r := range rs {
		if r.Status == StDone {
			m[r.Repo] = true
		}
	}
	return m
}

// OverallTrigram fans in the latest record of every repo.
func OverallTrigram(rs []Record) string {
	var names []string
	for _, r := range LatestByRepo(rs) {
		names = append(names, r.Bagua.Trigram)
	}
	return FanIn(names)
}
