package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultTimeoutSeconds = 1800
	maxSpecChars          = 20000
	defaultUntil          = "2027-01-31"
)

var defaultChecks = []string{"readme", "docs", "site", "ci", "pages", "license"}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// Project is one queue entry.
type Project struct {
	Repo           string   `json:"repo"`
	SpecFile       string   `json:"spec_file,omitempty"`
	Spec           string   `json:"spec,omitempty"` // inline spec text
	Prompt         string   `json:"prompt,omitempty"`
	Checks         []string `json:"checks,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

// Queue is the queue file.
type Queue struct {
	Projects []Project `json:"projects"`
}

// ParseQueue decodes and validates queue JSON, applying defaults.
func ParseQueue(data []byte) (Queue, error) {
	var q Queue
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil {
		return Queue{}, fmt.Errorf("parse queue: %w", err)
	}
	if len(q.Projects) == 0 {
		return Queue{}, fmt.Errorf("queue has no projects")
	}
	seen := map[string]bool{}
	for i := range q.Projects {
		p := &q.Projects[i]
		if !repoRe.MatchString(p.Repo) {
			return Queue{}, fmt.Errorf("project %d: invalid repo %q (want owner/name)", i, p.Repo)
		}
		if seen[p.Repo] {
			return Queue{}, fmt.Errorf("project %d: duplicate repo %q", i, p.Repo)
		}
		seen[p.Repo] = true
		if p.TimeoutSeconds < 0 {
			return Queue{}, fmt.Errorf("project %q: negative timeout_seconds", p.Repo)
		}
		if p.TimeoutSeconds == 0 {
			p.TimeoutSeconds = defaultTimeoutSeconds
		}
		if p.Prompt == "" {
			p.Prompt = "Read SPEC.md and implement it. Commit and push to main."
		}
		if len(p.Checks) == 0 {
			p.Checks = append([]string(nil), defaultChecks...)
		}
		for _, c := range p.Checks {
			if !validCheck(c) {
				return Queue{}, fmt.Errorf("project %q: unknown check %q", p.Repo, c)
			}
		}
	}
	return q, nil
}

// TruncateSpec bounds s to max characters (runes) and appends a note when cut.
func TruncateSpec(s string, max int) string {
	n := utf8.RuneCountInString(s)
	if n <= max {
		return s
	}
	cut := []rune(s)[:max]
	return string(cut) + fmt.Sprintf("\n[truncated: included %d of %d chars]", max, n)
}

// BuildPrompt joins the prompt with a bounded spec section (when spec != "").
func BuildPrompt(prompt, specName, spec string) string {
	if strings.TrimSpace(spec) == "" {
		return prompt
	}
	return prompt + "\n\n--- " + specName + " ---\n" + TruncateSpec(spec, maxSpecChars)
}

// ParseUntil parses a YYYY-MM-DD date.
func ParseUntil(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid --until %q (want YYYY-MM-DD)", s)
	}
	return t, nil
}

// WindowClosed reports whether the UTC date of now is after until.
func WindowClosed(now, until time.Time) bool {
	n := now.UTC()
	d := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	return d.After(until)
}

// ResolveDir returns the local checkout directory for repo, from an explicit
// mapping, then localRoot/<name>. Empty when unknown.
func ResolveDir(repo string, checkDirs map[string]string, localRoot string) string {
	if d, ok := checkDirs[repo]; ok {
		return d
	}
	if localRoot != "" {
		return filepath.Join(localRoot, repo[strings.Index(repo, "/")+1:])
	}
	return ""
}

// LoadSpec returns the spec text for a project: inline text wins, then
// spec_file under the checkout dir, then spec_file as a local path.
func LoadSpec(p Project, dir string) (name, text string, err error) {
	if p.Spec != "" {
		return "SPEC (inline)", p.Spec, nil
	}
	if p.SpecFile == "" {
		return "", "", nil
	}
	var cands []string
	if dir != "" && !filepath.IsAbs(p.SpecFile) {
		cands = append(cands, filepath.Join(dir, p.SpecFile))
	}
	cands = append(cands, p.SpecFile)
	for _, c := range cands {
		if b, e := os.ReadFile(c); e == nil {
			return p.SpecFile, string(b), nil
		}
	}
	return "", "", fmt.Errorf("spec_file %q not readable locally", p.SpecFile)
}
