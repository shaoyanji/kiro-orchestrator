package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// CheckResult is the outcome of one readiness check.
type CheckResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

var checkFuncs = map[string]func(dir string) (bool, string){
	"readme":    checkReadme,
	"docs":      checkDocs,
	"site":      checkSite,
	"ci":        checkCI,
	"pages":     checkPages,
	"license":   checkLicense,
	"gitignore": checkGitignore,
}

func validCheck(name string) bool { _, ok := checkFuncs[name]; return ok }

// VerifyDir runs the named checks against a checkout directory.
func VerifyDir(dir string, checks []string) []CheckResult {
	if len(checks) == 0 {
		checks = defaultChecks
	}
	out := make([]CheckResult, 0, len(checks))
	for _, c := range checks {
		f, ok := checkFuncs[c]
		if !ok {
			out = append(out, CheckResult{c, false, "unknown check"})
			continue
		}
		pass, detail := f(dir)
		out = append(out, CheckResult{c, pass, detail})
	}
	return out
}

// AllOK is true when every result passed (and there is at least one).
func AllOK(rs []CheckResult) bool {
	for _, r := range rs {
		if !r.OK {
			return false
		}
	}
	return len(rs) > 0
}

func read(dir, rel string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(dir, rel))
	return string(b), err == nil
}

func checkReadme(dir string) (bool, string) {
	s, ok := read(dir, "README.md")
	if !ok {
		return false, "README.md missing"
	}
	l := strings.ToLower(s)
	if !strings.Contains(s, "![") && !strings.Contains(s, "img.shields.io") {
		return false, "README.md has no badges"
	}
	if !strings.Contains(l, "quickstart") && !strings.Contains(l, "quick start") {
		return false, "README.md has no quickstart"
	}
	if !strings.Contains(l, "docs") {
		return false, "README.md has no docs link"
	}
	return true, ""
}

func checkDocs(dir string) (bool, string) {
	a := fileExists(dir, "docs/ARCHITECTURE.md")
	e := fileExists(dir, "docs/ENDPOINTS.md")
	if a && e {
		return true, ""
	}
	// "or equivalent": any two markdown files in docs/.
	m, _ := filepath.Glob(filepath.Join(dir, "docs", "*.md"))
	if len(m) >= 2 {
		return true, "equivalent docs"
	}
	return false, "docs/ needs ARCHITECTURE.md and ENDPOINTS.md (or two .md files)"
}

var extRe = regexp.MustCompile(`(?i)<(?:script|link)\b[^>]*?\b(?:src|href)\s*=\s*["']?(?:https?:)?//[^\s"'>]*`)

func checkSite(dir string) (bool, string) {
	s, ok := read(dir, "site/index.html")
	if !ok {
		return false, "site/index.html missing"
	}
	if m := extRe.FindString(s); m != "" {
		return false, "external resource: " + m
	}
	return true, ""
}

func checkCI(dir string) (bool, string) {
	s, ok := read(dir, ".github/workflows/ci.yml")
	if !ok {
		return false, ".github/workflows/ci.yml missing"
	}
	if strings.TrimSpace(s) == "" {
		return false, "ci.yml empty"
	}
	return true, ""
}

func checkPages(dir string) (bool, string) {
	s, ok := read(dir, ".github/workflows/pages.yml")
	if !ok {
		return false, ".github/workflows/pages.yml missing"
	}
	if !strings.Contains(s, "deploy-pages") {
		return false, "pages.yml does not use deploy-pages"
	}
	return true, ""
}

func checkLicense(dir string) (bool, string) {
	s, ok := read(dir, "LICENSE")
	if !ok {
		return false, "LICENSE missing"
	}
	if !strings.Contains(s, "MIT License") {
		return false, "LICENSE is not MIT"
	}
	return true, ""
}

func checkGitignore(dir string) (bool, string) {
	if !fileExists(dir, ".gitignore") {
		return false, ".gitignore missing"
	}
	return true, ""
}

func fileExists(dir, rel string) bool {
	st, err := os.Stat(filepath.Join(dir, rel))
	return err == nil && !st.IsDir()
}
