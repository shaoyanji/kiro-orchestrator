package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVersion(t *testing.T) {
	if version == "" {
		t.Fatal("empty version")
	}
}

// ---- Bagua ----

func TestOracleByte(t *testing.T) {
	cases := []struct {
		code, rank int
		par, holds bool
		want       int
	}{
		{5, 0, true, true, 5 + 64 + 128},
		{2, 0, false, false, 2},
		{7, 3, true, false, 7 + 24 + 64},
		{0, 1, false, true, 8 + 128},
	}
	for _, c := range cases {
		if got := OracleByte(c.code, c.rank, c.par, c.holds); got != c.want {
			t.Errorf("%+v: got %d", c, got)
		}
	}
}

func TestTagAndJSON(t *testing.T) {
	b := NewBagua("li", "eval", 0, true, true)
	if got, want := b.Tag(), "[bagua:li:101:5:evidenced-policy:ground]"; got != want {
		t.Fatalf("tag %q", got)
	}
	if NewBagua("kan", "x", 0, false, false).Tag() != "[bagua:kan:010:2:ontology-only:uncertainty]" {
		t.Fatal("kan tag")
	}
	j, _ := json.Marshal(b)
	for _, k := range []string{`"v":1`, `"trigram":"li"`, `"bits":"101"`, `"evidence_tier":"eval"`, `"pareto_parity":true`, `"byte":197`} {
		if !strings.Contains(string(j), k) {
			t.Errorf("missing %s in %s", k, j)
		}
	}
	if NewBagua("nope", "", 0, false, false).Trigram != "kun" {
		t.Fatal("unknown should be kun")
	}
}

func TestTrigramTableConsistent(t *testing.T) {
	for _, tr := range Trigrams {
		code := 0
		for i, ch := range tr.Bits { // bits written policy,ontology,epistemics
			if ch == '1' {
				code |= 1 << (2 - i)
			}
		}
		if code != tr.Code {
			t.Errorf("%s: bits %s != code %d", tr.Name, tr.Bits, tr.Code)
		}
	}
}

func TestTrigramFor(t *testing.T) {
	cases := []struct{ st, rd, want string }{
		{StQueued, "", "kan"},
		{StDispatched, "", "zhen"},
		{StDone, RdVerified, "li"},
		{StDone, RdUnverified, "dui"},
		{StDone, RdUnchecked, "kan"},
		{StFailed, "", "xun"},
		{StBlocked, "", "gen"},
		{StCanceled, "", "gen"},
		{"weird", "", "kun"},
	}
	for _, c := range cases {
		if got := TrigramFor(c.st, c.rd); got != c.want {
			t.Errorf("%s/%s: got %s want %s", c.st, c.rd, got, c.want)
		}
	}
}

func TestFanIn(t *testing.T) {
	if FanIn(nil) != "kun" {
		t.Fatal("empty")
	}
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{"li", "zhen", "kun"}, "zhen"},
		{[]string{"li", "kan", "dui"}, "kan"},
		{[]string{"li", "xun", "kan", "gen"}, "gen"},
		{[]string{"qian", "kun"}, "qian"},
		{[]string{"li", "dui"}, "dui"},
		{[]string{"xun", "kan"}, "xun"},
	}
	for _, c := range cases {
		if got := FanIn(c.in); got != c.want {
			t.Errorf("%v: got %s want %s", c.in, got, c.want)
		}
	}
}

func TestGuards(t *testing.T) {
	ok := func(next string, c GuardCtx) {
		t.Helper()
		if err := CheckGuard(next, c); err != nil {
			t.Errorf("%s should pass: %v", next, err)
		}
	}
	bad := func(next string, c GuardCtx) {
		t.Helper()
		if err := CheckGuard(next, c); err == nil {
			t.Errorf("%s should fail", next)
		}
	}
	bad("qian", GuardCtx{})
	ok("qian", GuardCtx{History: []string{"li"}})
	ok("qian", GuardCtx{History: []string{"dui"}})
	bad("qian", GuardCtx{History: []string{"li"}, ActiveKan: true})
	bad("qian", GuardCtx{History: []string{"li"}, ActiveXun: true})
	bad("xun", GuardCtx{})
	ok("xun", GuardCtx{Blocker: "ci red"})
	bad("kan", GuardCtx{})
	ok("kan", GuardCtx{Gap: "unknown token scope"})
	bad("zhen", GuardCtx{})
	ok("zhen", GuardCtx{DryRunSeen: true})
	ok("zhen", GuardCtx{History: []string{"li"}})
	bad("zhen", GuardCtx{History: []string{"li"}, ActiveKan: true})
	bad("gen", GuardCtx{})
	ok("gen", GuardCtx{StopReason: "window closed"})
	bad("dui", GuardCtx{})
	ok("dui", GuardCtx{Target: "README.md"})
	bad("li", GuardCtx{})
	ok("li", GuardCtx{Provenance: "main.go:1"})
	bad("kun", GuardCtx{})
	bad("bogus", GuardCtx{})
	bad("li", GuardCtx{Provenance: "x", StaleHead: true})
	ok("dui", GuardCtx{Target: "HEAD", StaleHead: true})
}

// ---- queue ----

func TestParseQueueDefaults(t *testing.T) {
	q, err := ParseQueue([]byte(`{"projects":[{"repo":"a/b"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p := q.Projects[0]
	if p.TimeoutSeconds != 1800 || len(p.Checks) != 6 || !strings.Contains(p.Prompt, "SPEC.md") {
		t.Fatalf("defaults: %+v", p)
	}
}

func TestParseQueueErrors(t *testing.T) {
	for name, in := range map[string]string{
		"empty":    `{"projects":[]}`,
		"badrepo":  `{"projects":[{"repo":"nope"}]}`,
		"dup":      `{"projects":[{"repo":"a/b"},{"repo":"a/b"}]}`,
		"check":    `{"projects":[{"repo":"a/b","checks":["zzz"]}]}`,
		"negative": `{"projects":[{"repo":"a/b","timeout_seconds":-1}]}`,
		"unknown":  `{"projects":[{"repo":"a/b","wat":1}]}`,
		"json":     `{`,
	} {
		if _, err := ParseQueue([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestTruncateSpec(t *testing.T) {
	if TruncateSpec("abc", 5) != "abc" {
		t.Fatal("short")
	}
	got := TruncateSpec(strings.Repeat("é", 30), 10)
	if !strings.HasPrefix(got, strings.Repeat("é", 10)+"\n[truncated") || !strings.Contains(got, "10 of 30") {
		t.Fatalf("got %q", got)
	}
	long := BuildPrompt("p", "SPEC.md", strings.Repeat("x", 25000))
	if !strings.Contains(long, "[truncated: included 20000 of 25000 chars]") {
		t.Fatal("note missing")
	}
	if BuildPrompt("p", "n", "  ") != "p" {
		t.Fatal("blank spec")
	}
}

func TestUntilWindow(t *testing.T) {
	u, err := ParseUntil("2027-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseUntil("31/01/2027"); err == nil {
		t.Fatal("bad date accepted")
	}
	at := func(s string) time.Time { x, _ := time.Parse(time.RFC3339, s); return x }
	if WindowClosed(at("2027-01-31T23:59:59Z"), u) {
		t.Error("last day should be open")
	}
	if !WindowClosed(at("2027-02-01T00:00:00Z"), u) {
		t.Error("next day should be closed")
	}
	// 2027-01-31 23:30 in UTC-5 is already Feb 1 UTC.
	loc := time.FixedZone("x", -5*3600)
	if !WindowClosed(time.Date(2027, 1, 31, 20, 0, 0, 0, loc), u) {
		t.Error("must use UTC date")
	}
}

func TestResolveDirAndLoadSpec(t *testing.T) {
	if ResolveDir("a/b", map[string]string{"a/b": "/x"}, "/root") != "/x" {
		t.Fatal("map")
	}
	if ResolveDir("a/b", nil, "/root") != filepath.Join("/root", "b") {
		t.Fatal("root")
	}
	if ResolveDir("a/b", nil, "") != "" {
		t.Fatal("none")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("hello"), 0o644)
	n, s, err := LoadSpec(Project{SpecFile: "SPEC.md"}, dir)
	if err != nil || s != "hello" || n != "SPEC.md" {
		t.Fatalf("%q %q %v", n, s, err)
	}
	_, s, _ = LoadSpec(Project{SpecFile: "SPEC.md", Spec: "inline"}, dir)
	if s != "inline" {
		t.Fatal("inline should win")
	}
	if _, _, err := LoadSpec(Project{SpecFile: "missing.md"}, dir); err == nil {
		t.Fatal("expected error")
	}
	if _, s, err := LoadSpec(Project{}, dir); s != "" || err != nil {
		t.Fatal("no spec")
	}
}

// ---- verify ----

func writeFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readyRepo(t *testing.T) string {
	d := t.TempDir()
	writeFile(t, d, "README.md", "# x\n![b](b.svg)\n## Quick start\nsee docs/\n")
	writeFile(t, d, "docs/ARCHITECTURE.md", "a")
	writeFile(t, d, "docs/ENDPOINTS.md", "e")
	writeFile(t, d, "site/index.html", `<html><a href="https://example.com">x</a><style>a{}</style></html>`)
	writeFile(t, d, ".github/workflows/ci.yml", "name: CI\n")
	writeFile(t, d, ".github/workflows/pages.yml", "uses: actions/deploy-pages@v4\n")
	writeFile(t, d, "LICENSE", "MIT License\n")
	writeFile(t, d, ".gitignore", "*.test\n")
	return d
}

func TestVerifyReady(t *testing.T) {
	d := readyRepo(t)
	rs := VerifyDir(d, append(defaultChecks, "gitignore"))
	if !AllOK(rs) {
		t.Fatalf("%+v", rs)
	}
	if AllOK(nil) {
		t.Fatal("empty must not be ok")
	}
}

func TestVerifyFailures(t *testing.T) {
	d := readyRepo(t)
	rm := func(rel string) { os.Remove(filepath.Join(d, rel)) }
	rm("LICENSE")
	rm(".github/workflows/pages.yml")
	rm("docs/ENDPOINTS.md")
	writeFile(t, d, "README.md", "# x\n")
	writeFile(t, d, "site/index.html", `<script src="https://cdn.example.com/x.js"></script>`)
	rs := VerifyDir(d, nil)
	failed := map[string]bool{}
	for _, r := range rs {
		if !r.OK {
			failed[r.Name] = true
		}
	}
	for _, n := range []string{"readme", "docs", "site", "pages", "license"} {
		if !failed[n] {
			t.Errorf("%s should fail: %+v", n, rs)
		}
	}
	if failed["ci"] {
		t.Error("ci should pass")
	}
	if got := failedChecks(rs); !strings.Contains(got, "license") {
		t.Errorf("failedChecks %q", got)
	}
}

func TestVerifySiteExternalLink(t *testing.T) {
	d := readyRepo(t)
	writeFile(t, d, "site/index.html", `<link rel="stylesheet" href="//cdn.x/y.css">`)
	if ok, _ := checkSite(d); ok {
		t.Fatal("external stylesheet should fail")
	}
}

func TestVerifyDocsEquivalent(t *testing.T) {
	d := readyRepo(t)
	os.Remove(filepath.Join(d, "docs/ENDPOINTS.md"))
	os.Remove(filepath.Join(d, "docs/ARCHITECTURE.md"))
	writeFile(t, d, "docs/one.md", "1")
	if ok, _ := checkDocs(d); ok {
		t.Fatal("one file is not enough")
	}
	writeFile(t, d, "docs/two.md", "2")
	if ok, _ := checkDocs(d); !ok {
		t.Fatal("two md files should pass")
	}
}

// ---- ledger ----

func TestLedgerAppendOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	if rs, err := ReadLedger(p); err != nil || rs != nil {
		t.Fatalf("missing file: %v %v", rs, err)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	r1 := NewRecord(now, "a/b", "j1", "s1", StDispatched, "", 0, 0, "")
	r2 := NewRecord(now, "a/b", "j1", "s1", StDone, RdVerified, 1500*time.Millisecond, 42, "")
	r3 := NewRecord(now, "c/d", "j2", "", StFailed, "", 0, 0, "boom")
	for _, r := range []Record{r1, r2, r3} {
		if err := AppendRecord(p, r); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(p)
	if n := strings.Count(string(raw), "\n"); n != 3 {
		t.Fatalf("lines %d", n)
	}
	rs, err := ReadLedger(p)
	if err != nil || len(rs) != 3 {
		t.Fatalf("%v %d", err, len(rs))
	}
	if rs[1].DurationMS != 1500 || rs[1].OutputBytes != 42 || rs[1].Bagua.Trigram != "li" || rs[1].Timestamp != "2026-01-02T03:04:05Z" {
		t.Fatalf("%+v", rs[1])
	}
	if !DoneRepos(rs)["a/b"] || DoneRepos(rs)["c/d"] {
		t.Fatal("done set")
	}
	latest := LatestByRepo(rs)
	if len(latest) != 2 || latest[0].Status != StDone {
		t.Fatalf("%+v", latest)
	}
	if OverallTrigram(rs) != "xun" {
		t.Fatalf("overall %s", OverallTrigram(rs))
	}
	// appending again keeps earlier lines
	AppendRecord(p, r1)
	raw2, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(raw2), string(raw)) {
		t.Fatal("ledger not append-only")
	}
}

func TestLedgerCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	os.WriteFile(p, []byte("{bad\n"), 0o644)
	if _, err := ReadLedger(p); err == nil {
		t.Fatal("expected error")
	}
}

// ---- gateway + orchestrator with mock server ----

type mock struct {
	mu        sync.Mutex
	posts     int
	runs      []map[string]any
	results   int
	cancels   int
	auth      string
	resultSeq []string // statuses returned by successive kiro_result calls (last repeats)
	output    string
	wrap      bool // wrap job in content[0].text
	failRun   bool
}

func (m *mock) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.posts++
		m.auth = r.Header.Get("Authorization")
		var req rpcRequest
		json.NewDecoder(r.Body).Decode(&req)
		var job map[string]any
		switch req.Params.Name {
		case "kiro_run":
			if m.failRun {
				w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"message":"busy"}}`))
				return
			}
			m.runs = append(m.runs, req.Params.Arguments)
			job = map[string]any{"job_id": "job-" + req.Params.Arguments["repo"].(string), "status": "running", "session_id": "sess-1"}
		case "kiro_result":
			st := "running"
			if len(m.resultSeq) > 0 {
				i := m.results
				if i >= len(m.resultSeq) {
					i = len(m.resultSeq) - 1
				}
				st = m.resultSeq[i]
			}
			m.results++
			job = map[string]any{"job_id": req.Params.Arguments["job_id"], "status": st, "output": m.output}
		case "kiro_cancel":
			m.cancels++
			job = map[string]any{"status": "canceled"}
		}
		var res any = job
		if m.wrap {
			b, _ := json.Marshal(job)
			res = map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}}
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
	})
}

// fakeClock advances only when Sleep is called.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(_ context.Context, d time.Duration) {
	c.t = c.t.Add(d)
}

func newOrch(t *testing.T, m *mock) (*Orchestrator, *fakeClock, func()) {
	srv := httptest.NewServer(m.handler())
	clk := &fakeClock{t: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	o := &Orchestrator{
		GW:          &HTTPGateway{URL: srv.URL, Token: "sekret"},
		StatePath:   filepath.Join(t.TempDir(), "state.jsonl"),
		WaitSeconds: 30, PollInterval: 10 * time.Second, MaxBytes: 1000,
		Now: clk.now, Sleep: clk.sleep,
	}
	return o, clk, srv.Close
}

func TestRunDoneVerified(t *testing.T) {
	m := &mock{resultSeq: []string{"running", "done"}, output: "built it"}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	repo := readyRepo(t)
	o.CheckDirs = map[string]string{"a/b": repo}
	outs, err := o.RunAll(context.Background(), []Project{{Repo: "a/b", Prompt: "go", TimeoutSeconds: 600, Checks: defaultChecks}})
	if err != nil {
		t.Fatal(err)
	}
	r := outs[0].Record
	if r.Status != StDone || r.Readiness != RdVerified || r.Bagua.Trigram != "li" || r.OutputBytes != 8 || r.JobID != "job-a/b" || r.SessionID != "sess-1" {
		t.Fatalf("%+v", r)
	}
	if r.DurationMS != 10000 {
		t.Errorf("duration %d", r.DurationMS)
	}
	if m.auth != "Bearer sekret" {
		t.Error("auth header")
	}
	args := m.runs[0]
	if args["trust_all_tools"] != true || args["timeout_seconds"] != float64(600) || args["repo"] != "a/b" {
		t.Fatalf("run args %v", args)
	}
	rs, _ := ReadLedger(o.StatePath)
	if len(rs) != 2 || rs[0].Status != StDispatched || rs[0].Bagua.Trigram != "zhen" || rs[1].Status != StDone {
		t.Fatalf("ledger %+v", rs)
	}
}

func TestRunUncheckedAndUnverified(t *testing.T) {
	m := &mock{resultSeq: []string{"done"}}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	outs, _ := o.RunAll(context.Background(), []Project{{Repo: "a/b", TimeoutSeconds: 60}})
	if r := outs[0].Record; r.Readiness != RdUnchecked || r.Bagua.Trigram != "kan" {
		t.Fatalf("%+v", r)
	}
	empty := t.TempDir()
	o.StatePath = filepath.Join(t.TempDir(), "s2.jsonl")
	o.LocalRoot = filepath.Dir(empty)
	o.CheckDirs = map[string]string{"c/d": empty}
	outs, _ = o.RunAll(context.Background(), []Project{{Repo: "c/d", TimeoutSeconds: 60}})
	r := outs[0].Record
	if r.Readiness != RdUnverified || r.Bagua.Trigram != "dui" || r.Detail == "" {
		t.Fatalf("%+v", r)
	}
}

func TestRunWrappedContentResponse(t *testing.T) {
	m := &mock{resultSeq: []string{"done"}, wrap: true}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	outs, err := o.RunAll(context.Background(), []Project{{Repo: "a/b", TimeoutSeconds: 60}})
	if err != nil || outs[0].Record.Status != StDone {
		t.Fatalf("%v %+v", err, outs)
	}
}

func TestResumeSkipsDone(t *testing.T) {
	m := &mock{resultSeq: []string{"done"}}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	ps := []Project{{Repo: "a/b", TimeoutSeconds: 60}, {Repo: "c/d", TimeoutSeconds: 60}}
	if _, err := o.RunAll(context.Background(), ps[:1]); err != nil {
		t.Fatal(err)
	}
	before := m.posts
	outs, err := o.RunAll(context.Background(), ps)
	if err != nil {
		t.Fatal(err)
	}
	if !outs[0].Skipped || outs[1].Skipped {
		t.Fatalf("%+v", outs)
	}
	if len(m.runs) != 2 || m.runs[1]["repo"] != "c/d" {
		t.Fatalf("runs %v", m.runs)
	}
	if m.posts == before {
		t.Fatal("second project should have been dispatched")
	}
	// third pass: nothing posted at all.
	before = m.posts
	o.RunAll(context.Background(), ps)
	if m.posts != before {
		t.Fatal("idempotent resume must not POST")
	}
}

func TestFailedIsRetried(t *testing.T) {
	m := &mock{resultSeq: []string{"failed"}}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	p := []Project{{Repo: "a/b", TimeoutSeconds: 60}}
	outs, _ := o.RunAll(context.Background(), p)
	if outs[0].Record.Status != StFailed || outs[0].Record.Bagua.Trigram != "xun" {
		t.Fatalf("%+v", outs[0].Record)
	}
	m.resultSeq = []string{"done"}
	m.results = 0
	outs, _ = o.RunAll(context.Background(), p)
	if outs[0].Skipped || outs[0].Record.Status != StDone {
		t.Fatalf("%+v", outs[0])
	}
}

func TestTimeoutBecomesFailed(t *testing.T) {
	m := &mock{resultSeq: []string{"running"}}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	outs, err := o.RunAll(context.Background(), []Project{{Repo: "a/b", TimeoutSeconds: 35}})
	if err != nil {
		t.Fatal(err)
	}
	r := outs[0].Record
	if r.Status != StFailed || !strings.Contains(r.Detail, "timeout") || r.Bagua.Trigram != "xun" {
		t.Fatalf("%+v", r)
	}
	if m.cancels != 1 {
		t.Errorf("cancels %d", m.cancels)
	}
	if m.results != 4 { // t=0,10,20,30 then 40 >= 35
		t.Errorf("polls %d", m.results)
	}
}

func TestCanceledAndBlockedMapToGen(t *testing.T) {
	for _, st := range []string{"canceled", "cancelled", "blocked"} {
		m := &mock{resultSeq: []string{st}}
		o, _, closeFn := newOrch(t, m)
		outs, _ := o.RunAll(context.Background(), []Project{{Repo: "a/b", TimeoutSeconds: 60}})
		closeFn()
		if outs[0].Record.Bagua.Trigram != "gen" {
			t.Errorf("%s: %+v", st, outs[0].Record)
		}
	}
}

func TestDispatchError(t *testing.T) {
	m := &mock{failRun: true}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	outs, err := o.RunAll(context.Background(), []Project{{Repo: "a/b", TimeoutSeconds: 60}})
	if err != nil {
		t.Fatal(err)
	}
	r := outs[0].Record
	if r.Status != StFailed || !strings.Contains(r.Detail, "busy") {
		t.Fatalf("%+v", r)
	}
	if m.results != 0 {
		t.Fatal("must not poll")
	}
}

func TestSequentialOrder(t *testing.T) {
	m := &mock{resultSeq: []string{"done"}}
	o, _, closeFn := newOrch(t, m)
	defer closeFn()
	o.RunAll(context.Background(), []Project{{Repo: "a/b", TimeoutSeconds: 60}, {Repo: "c/d", TimeoutSeconds: 60}})
	rs, _ := ReadLedger(o.StatePath)
	var seq []string
	for _, r := range rs {
		seq = append(seq, r.Repo+":"+r.Status)
	}
	want := "a/b:dispatched a/b:done c/d:dispatched c/d:done"
	if strings.Join(seq, " ") != want {
		t.Fatalf("got %v", seq)
	}
}

func TestParseToolResponseErrors(t *testing.T) {
	for _, in := range []string{
		`not json`,
		`{"error":{"message":"x"}}`,
		`{}`,
		`{"result":{"isError":true,"content":[{"type":"text","text":"nope"}]}}`,
		`{"result":{"content":[{"type":"text","text":"not-json"}]}}`,
	} {
		if _, err := ParseToolResponse([]byte(in)); err == nil {
			t.Errorf("expected error for %s", in)
		}
	}
	j, err := ParseToolResponse([]byte(`{"result":{"structuredContent":{"job_id":"j","status":"DONE"}}}`))
	if err != nil || j.Status != "done" || j.JobID != "j" {
		t.Fatalf("%+v %v", j, err)
	}
}

func TestHTTPErrorRedactsAndReports(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unauthorized", 401)
	}))
	defer srv.Close()
	g := &HTTPGateway{URL: srv.URL, Token: "sekret"}
	_, err := g.Run(context.Background(), "a/b", "p", 1)
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "sekret") {
		t.Fatalf("%v", err)
	}
	if redact(errString("x sekret y"), "sekret").Error() != "x *** y" {
		t.Fatal("redact")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// ---- CLI ----

func writeQueue(t *testing.T, body string) string {
	p := filepath.Join(t.TempDir(), "q.json")
	os.WriteFile(p, []byte(body), 0o644)
	return p
}

func runCLI(t *testing.T, now time.Time, env map[string]string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := execute(context.Background(), args, &out, &errb, func(k string) string { return env[k] }, func() time.Time { return now }, 0)
	return code, out.String(), errb.String()
}

var jun = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func TestCLIDryRunNoPost(t *testing.T) {
	m := &mock{}
	srv := httptest.NewServer(m.handler())
	defer srv.Close()
	q := writeQueue(t, `{"projects":[{"repo":"a/b","spec":"SPECTEXT","timeout_seconds":99}]}`)
	state := filepath.Join(t.TempDir(), "s.jsonl")
	code, out, _ := runCLI(t, jun, map[string]string{"KIRO_MCP_TOKEN": "sekret"},
		"run", "--queue", q, "--url", srv.URL, "--state", state, "--dry-run")
	if code != 0 || m.posts != 0 {
		t.Fatalf("code %d posts %d", code, m.posts)
	}
	for _, s := range []string{`"name":"kiro_run"`, `"trust_all_tools":true`, `"timeout_seconds":99`, "SPECTEXT", `"name":"kiro_result"`, `"wait_seconds":30`, "[bagua:zhen:100:4:policy-boundary:act]"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q in\n%s", s, out)
		}
	}
	if strings.Contains(out, "sekret") {
		t.Fatal("token leaked")
	}
	if _, err := os.Stat(state); err == nil {
		t.Fatal("dry-run wrote ledger")
	}
}

func TestCLIDryRunIgnoresWindow(t *testing.T) {
	q := writeQueue(t, `{"projects":[{"repo":"a/b"}]}`)
	code, _, _ := runCLI(t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), nil, "run", "--queue", q, "--dry-run", "--state", filepath.Join(t.TempDir(), "s"))
	if code != 0 {
		t.Fatalf("code %d", code)
	}
}

func TestCLIUntilRefusal(t *testing.T) {
	m := &mock{}
	srv := httptest.NewServer(m.handler())
	defer srv.Close()
	q := writeQueue(t, `{"projects":[{"repo":"a/b"}]}`)
	code, _, errs := runCLI(t, time.Date(2027, 2, 1, 1, 0, 0, 0, time.UTC), map[string]string{"KIRO_MCP_TOKEN": "t"},
		"run", "--queue", q, "--url", srv.URL, "--state", filepath.Join(t.TempDir(), "s"))
	if code != 3 || m.posts != 0 {
		t.Fatalf("code %d posts %d", code, m.posts)
	}
	if !strings.Contains(errs, "2027-02-01") || !strings.Contains(errs, "2027-01-31") {
		t.Fatalf("message %q", errs)
	}
	// custom --until in the past
	code, _, _ = runCLI(t, jun, map[string]string{"KIRO_MCP_TOKEN": "t"},
		"run", "--queue", q, "--url", srv.URL, "--until", "2026-05-31", "--state", filepath.Join(t.TempDir(), "s"))
	if code != 3 {
		t.Fatalf("custom until: %d", code)
	}
}

func TestCLIRunEndToEnd(t *testing.T) {
	m := &mock{resultSeq: []string{"done"}, output: "ok"}
	srv := httptest.NewServer(m.handler())
	defer srv.Close()
	repo := readyRepo(t)
	q := writeQueue(t, `{"projects":[{"repo":"a/b","timeout_seconds":60}]}`)
	dir := t.TempDir()
	state := filepath.Join(dir, "s.jsonl")
	html := filepath.Join(dir, "r.html")
	env := map[string]string{"KIRO_MCP_TOKEN": "sekret"}
	code, out, errs := runCLI(t, jun, env, "run", "--queue", q, "--url", srv.URL, "--state", state,
		"--check-dir", "a/b="+repo, "--html", html, "--json")
	if code != 0 {
		t.Fatalf("code %d\n%s\n%s", code, out, errs)
	}
	var rep Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if rep.Overall.Trigram != "li" || rep.Tag != "[bagua:li:101:5:evidenced-policy:ground]" {
		t.Fatalf("%+v", rep.Overall)
	}
	h, _ := os.ReadFile(html)
	if !strings.Contains(string(h), "a/b") || !strings.Contains(string(h), "bagua:li") {
		t.Fatalf("html %s", h)
	}
	// resume: no further POSTs
	posts := m.posts
	code, out, _ = runCLI(t, jun, env, "run", "--queue", q, "--url", srv.URL, "--state", state, "--check-dir", "a/b="+repo)
	if code != 0 || m.posts != posts || !strings.Contains(out, "skipped") {
		t.Fatalf("resume code %d posts %d->%d\n%s", code, posts, m.posts, out)
	}
	// status
	code, out, _ = runCLI(t, jun, nil, "status", "--state", state)
	if code != 0 || !strings.Contains(out, "a/b") || !strings.Contains(out, "overall [bagua:li:") {
		t.Fatalf("status %d %s", code, out)
	}
	code, out, _ = runCLI(t, jun, nil, "status", "--state", state, "--json")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("status json %s", out)
	}
}

func TestCLIRunFailureExit(t *testing.T) {
	m := &mock{resultSeq: []string{"failed"}}
	srv := httptest.NewServer(m.handler())
	defer srv.Close()
	q := writeQueue(t, `{"projects":[{"repo":"a/b"}]}`)
	code, out, _ := runCLI(t, jun, map[string]string{"KIRO_MCP_TOKEN": "t"}, "run", "--queue", q, "--url", srv.URL, "--state", filepath.Join(t.TempDir(), "s"))
	if code != 1 || !strings.Contains(out, "[bagua:xun:") {
		t.Fatalf("%d %s", code, out)
	}
}

func TestCLIMissingToken(t *testing.T) {
	q := writeQueue(t, `{"projects":[{"repo":"a/b"}]}`)
	code, _, errs := runCLI(t, jun, nil, "run", "--queue", q, "--state", filepath.Join(t.TempDir(), "s"))
	if code != 2 || !strings.Contains(errs, "KIRO_MCP_TOKEN") {
		t.Fatalf("%d %s", code, errs)
	}
}

func TestCLIVerifyOnly(t *testing.T) {
	repo := readyRepo(t)
	q := writeQueue(t, `{"projects":[{"repo":"a/b"}]}`)
	m := &mock{}
	srv := httptest.NewServer(m.handler())
	defer srv.Close()
	code, out, _ := runCLI(t, jun, nil, "run", "--queue", q, "--url", srv.URL, "--verify-only", "--check-dir", "a/b="+repo)
	if code != 0 || m.posts != 0 || !strings.Contains(out, "[bagua:li:") {
		t.Fatalf("%d %s", code, out)
	}
	os.Remove(filepath.Join(repo, "LICENSE"))
	code, out, _ = runCLI(t, jun, nil, "run", "--queue", q, "--verify-only", "--check-dir", "a/b="+repo)
	if code != 1 || !strings.Contains(out, "[bagua:dui:") {
		t.Fatalf("%d %s", code, out)
	}
	code, _, _ = runCLI(t, jun, nil, "run", "--queue", q, "--verify-only")
	if code != 2 {
		t.Fatalf("needs dir: %d", code)
	}
}

func TestCLIVerifyCommand(t *testing.T) {
	repo := readyRepo(t)
	code, out, _ := runCLI(t, jun, nil, "verify", "--repo", "a/b", "--local", repo)
	if code != 0 || !strings.Contains(out, "a/b [bagua:li:") {
		t.Fatalf("%d %s", code, out)
	}
	os.Remove(filepath.Join(repo, "README.md"))
	code, out, _ = runCLI(t, jun, nil, "verify", "--repo", "a/b", "--local", repo, "--json")
	if code != 1 || !strings.Contains(out, `"ok":false`) {
		t.Fatalf("%d %s", code, out)
	}
	if c, _, _ := runCLI(t, jun, nil, "verify", "--repo", "a/b"); c != 2 {
		t.Fatal("usage")
	}
	if c, _, _ := runCLI(t, jun, nil, "verify", "--repo", "a/b", "--local", "/nonexistent-dir"); c != 2 {
		t.Fatal("bad dir")
	}
	if c, _, _ := runCLI(t, jun, nil, "verify", "--repo", "a/b", "--local", repo, "--checks", "zzz"); c != 2 {
		t.Fatal("bad check")
	}
}

func TestCLIMisc(t *testing.T) {
	if c, out, _ := runCLI(t, jun, nil, "explain"); c != 0 || !strings.Contains(out, "gen > xun > kan > dui > zhen > li > qian > kun") {
		t.Fatalf("explain %d %s", c, out)
	}
	if c, _, _ := runCLI(t, jun, nil); c != 2 {
		t.Fatal("no args")
	}
	if c, _, _ := runCLI(t, jun, nil, "bogus"); c != 2 {
		t.Fatal("unknown")
	}
	if c, _, _ := runCLI(t, jun, nil, "run"); c != 2 {
		t.Fatal("no queue")
	}
	if c, _, _ := runCLI(t, jun, nil, "run", "--queue", "/nonexistent"); c != 2 {
		t.Fatal("bad queue path")
	}
	if c, out, _ := runCLI(t, jun, nil, "status", "--state", filepath.Join(t.TempDir(), "none")); c != 0 || !strings.Contains(out, "no records") {
		t.Fatal("empty status")
	}
}

func TestCLISpecFlagInline(t *testing.T) {
	q := writeQueue(t, `{"projects":[{"repo":"a/b"}]}`)
	_, out, _ := runCLI(t, jun, nil, "run", "--queue", q, "--dry-run", "--spec", "a/b=INLINE-SPEC", "--state", filepath.Join(t.TempDir(), "s"))
	if !strings.Contains(out, "INLINE-SPEC") {
		t.Fatal(out)
	}
	if c, _, _ := runCLI(t, jun, nil, "run", "--queue", q, "--dry-run", "--spec", "bad"); c != 2 {
		t.Fatal("bad --spec")
	}
}

func TestSpecFileFromCheckout(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, "SPEC.md", "FROM-CHECKOUT")
	q := writeQueue(t, `{"projects":[{"repo":"a/b","spec_file":"SPEC.md"}]}`)
	_, out, _ := runCLI(t, jun, nil, "run", "--queue", q, "--dry-run", "--check-dir", "a/b="+repo, "--state", filepath.Join(t.TempDir(), "s"))
	if !strings.Contains(out, "FROM-CHECKOUT") {
		t.Fatal(out)
	}
}

func TestReportOverallAndHTMLEscape(t *testing.T) {
	rec := NewRecord(jun, "a/b", "j", "", StFailed, "", 0, 0, "<script>x</script>")
	rep := BuildReport([]Outcome{{Repo: "a/b", Record: rec}, {Repo: "c/d", Record: NewRecord(jun, "c/d", "", "", StDone, RdVerified, 0, 0, "")}})
	if rep.Overall.Trigram != "xun" {
		t.Fatal(rep.Overall)
	}
	var b bytes.Buffer
	if err := rep.WriteHTML(&b); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "<script>x") {
		t.Fatal("html not escaped")
	}
	if BuildReport(nil).Overall.Trigram != "kun" {
		t.Fatal("empty report")
	}
}
