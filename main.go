package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"
)

var version = "0.1.0-dev"

const (
	exitOK       = 0
	exitFail     = 1
	exitUsage    = 2
	exitWindow   = 3
	defaultURL   = "https://mcp-kiro.bountystash.com"
	defaultEnv   = "KIRO_MCP_TOKEN"
	defaultState = "state.jsonl"
)

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(execute(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv, time.Now, 2*time.Second))
}

func usage(w io.Writer) {
	fmt.Fprint(w, `kiro-orchestrator `+version+`

usage:
  kiro-orchestrator run --queue FILE [--url URL] [--token-env VAR] [--state FILE]
        [--dry-run] [--until YYYY-MM-DD] [--verify-only] [--json] [--html PATH]
        [--local-root DIR] [--check-dir owner/name=DIR]... [--spec owner/name=TEXT]...
  kiro-orchestrator verify --repo owner/name --local DIR
  kiro-orchestrator status --state FILE [--json]
  kiro-orchestrator explain
`)
}

func execute(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string, now func() time.Time, pollEvery time.Duration) int {
	if len(args) == 0 {
		usage(stderr)
		return exitUsage
	}
	switch args[0] {
	case "run":
		return cmdRun(ctx, args[1:], stdout, stderr, getenv, now, pollEvery)
	case "verify":
		return cmdVerify(args[1:], stdout, stderr)
	case "status":
		return cmdStatus(args[1:], stdout, stderr)
	case "explain":
		fmt.Fprint(stdout, Explain())
		return exitOK
	case "version", "--version":
		fmt.Fprintln(stdout, "kiro-orchestrator "+version)
		return exitOK
	case "help", "-h", "--help":
		usage(stdout)
		return exitOK
	}
	fmt.Fprintf(stderr, "unknown command %q\n", args[0])
	usage(stderr)
	return exitUsage
}

func newFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func parseKV(items []string) (map[string]string, error) {
	m := map[string]string{}
	for _, it := range items {
		i := strings.Index(it, "=")
		if i <= 0 || !repoRe.MatchString(it[:i]) {
			return nil, fmt.Errorf("want owner/name=VALUE, got %q", it)
		}
		m[it[:i]] = it[i+1:]
	}
	return m, nil
}

func cmdRun(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string, now func() time.Time, pollEvery time.Duration) int {
	fs := newFlags("run", stderr)
	queuePath := fs.String("queue", "", "queue JSON file")
	url := fs.String("url", defaultURL, "kiro-mcp gateway URL")
	tokenEnv := fs.String("token-env", defaultEnv, "env var holding the bearer token")
	state := fs.String("state", defaultState, "JSONL ledger path")
	dry := fs.Bool("dry-run", false, "print tool calls, send nothing")
	untilS := fs.String("until", defaultUntil, "last authorized UTC date")
	verifyOnly := fs.Bool("verify-only", false, "verify local checkouts, dispatch nothing")
	asJSON := fs.Bool("json", false, "JSON output")
	htmlPath := fs.String("html", "", "write HTML report to PATH")
	localRoot := fs.String("local-root", "", "directory containing <name> checkouts")
	var checkDirs, specs multiFlag
	fs.Var(&checkDirs, "check-dir", "owner/name=DIR checkout mapping (repeatable)")
	fs.Var(&specs, "spec", "owner/name=TEXT inline spec (repeatable)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, format+"\n", a...)
		return exitUsage
	}
	if *queuePath == "" {
		return fail("--queue is required")
	}
	until, err := ParseUntil(*untilS)
	if err != nil {
		return fail("%v", err)
	}
	data, err := os.ReadFile(*queuePath)
	if err != nil {
		return fail("read queue: %v", err)
	}
	q, err := ParseQueue(data)
	if err != nil {
		return fail("%v", err)
	}
	dirs, err := parseKV(checkDirs)
	if err != nil {
		return fail("--check-dir: %v", err)
	}
	inline, err := parseKV(specs)
	if err != nil {
		return fail("--spec: %v", err)
	}
	for i := range q.Projects {
		if t, ok := inline[q.Projects[i].Repo]; ok {
			q.Projects[i].Spec = t
		}
	}

	o := &Orchestrator{
		StatePath: *state, LocalRoot: *localRoot, CheckDirs: dirs,
		WaitSeconds: 30, PollInterval: pollEvery, MaxBytes: 65536,
		Now: now, Log: stderr, Sleep: realSleep,
	}

	if *verifyOnly {
		if *localRoot == "" && len(dirs) == 0 {
			return fail("--verify-only needs --local-root or --check-dir")
		}
		var outs []Outcome
		for _, p := range q.Projects {
			rd, checks := o.Readiness(p)
			st := StDone
			rec := NewRecord(now(), p.Repo, "", "", st, rd, 0, 0, failedChecks(checks))
			outs = append(outs, Outcome{Repo: p.Repo, Record: rec, Checks: checks})
		}
		return emit(outs, *asJSON, *htmlPath, stdout, stderr)
	}

	if *dry {
		prior, err := ReadLedger(*state)
		if err != nil {
			return fail("%v", err)
		}
		done := DoneRepos(prior)
		for i, p := range q.Projects {
			if done[p.Repo] {
				fmt.Fprintf(stdout, "# skip %s (already done in %s)\n", p.Repo, *state)
				continue
			}
			fmt.Fprintf(stdout, "# %s %s POST %s (Authorization: Bearer $%s)\n", p.Repo, NewBagua("zhen", "none", 1, false, false).Tag(), *url, *tokenEnv)
			printJSON(stdout, ToolCall(2*i+1, "kiro_run", RunArgs(p.Repo, o.Prompt(p), p.TimeoutSeconds)))
			printJSON(stdout, ToolCall(2*i+2, "kiro_result", ResultArgs("<job_id>", 30, o.MaxBytes)))
		}
		return exitOK
	}

	if WindowClosed(now(), until) {
		fmt.Fprintf(stderr, "authorization window closed: today %s UTC is after --until %s %s\n",
			now().UTC().Format("2006-01-02"), until.Format("2006-01-02"), NewBagua("gen", "none", 1, false, false).Tag())
		return exitWindow
	}
	tok := getenv(*tokenEnv)
	if tok == "" {
		return fail("token env %s is empty", *tokenEnv)
	}
	o.GW = &HTTPGateway{URL: *url, Token: tok}
	outs, err := o.RunAll(ctx, q.Projects)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
	}
	code := emit(outs, *asJSON, *htmlPath, stdout, stderr)
	if err != nil && code == exitOK {
		code = exitFail
	}
	return code
}

func realSleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func printJSON(w io.Writer, v any) {
	b, _ := json.Marshal(v)
	fmt.Fprintln(w, string(b))
}

// emit writes the report and returns the exit code: 0 only when every
// outcome is done and not unverified.
func emit(outs []Outcome, asJSON bool, htmlPath string, stdout, stderr io.Writer) int {
	rep := BuildReport(outs)
	if asJSON {
		_ = rep.WriteJSON(stdout)
	} else {
		rep.WriteText(stdout)
	}
	if htmlPath != "" {
		f, err := os.Create(htmlPath)
		if err != nil {
			fmt.Fprintf(stderr, "html: %v\n", err)
			return exitFail
		}
		err = rep.WriteHTML(f)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			fmt.Fprintf(stderr, "html: %v\n", err)
			return exitFail
		}
	}
	for _, o := range outs {
		if o.Record.Status != StDone || o.Record.Readiness == RdUnverified {
			return exitFail
		}
	}
	return exitOK
}

func cmdVerify(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("verify", stderr)
	repo := fs.String("repo", "", "owner/name")
	local := fs.String("local", "", "checkout directory")
	checks := fs.String("checks", strings.Join(defaultChecks, ","), "comma-separated checks")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if *repo == "" || *local == "" {
		fmt.Fprintln(stderr, "--repo and --local are required")
		return exitUsage
	}
	list := strings.Split(*checks, ",")
	for _, c := range list {
		if !validCheck(c) {
			fmt.Fprintf(stderr, "unknown check %q\n", c)
			return exitUsage
		}
	}
	if st, err := os.Stat(*local); err != nil || !st.IsDir() {
		fmt.Fprintf(stderr, "--local %q is not a directory\n", *local)
		return exitUsage
	}
	rs := VerifyDir(*local, list)
	ok := AllOK(rs)
	rd := RdUnverified
	if ok {
		rd = RdVerified
	}
	b := BaguaFor(StDone, rd)
	if *asJSON {
		printJSON(stdout, map[string]any{"repo": *repo, "ok": ok, "checks": rs, "bagua": b})
	} else {
		for _, r := range rs {
			mark := "ok  "
			if !r.OK {
				mark = "FAIL"
			}
			fmt.Fprintf(stdout, "%s %-9s %s\n", mark, r.Name, r.Detail)
		}
		fmt.Fprintf(stdout, "%s %s\n", *repo, b.Tag())
	}
	if !ok {
		return exitFail
	}
	return exitOK
}

func cmdStatus(args []string, stdout, stderr io.Writer) int {
	fs := newFlags("status", stderr)
	state := fs.String("state", defaultState, "JSONL ledger path")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	rs, err := ReadLedger(*state)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitFail
	}
	latest := LatestByRepo(rs)
	var outs []Outcome
	for _, r := range latest {
		outs = append(outs, Outcome{Repo: r.Repo, Record: r})
	}
	rep := BuildReport(outs)
	if *asJSON {
		_ = rep.WriteJSON(stdout)
	} else {
		if len(outs) == 0 {
			fmt.Fprintln(stdout, "no records")
		}
		rep.WriteText(stdout)
	}
	return exitOK
}
