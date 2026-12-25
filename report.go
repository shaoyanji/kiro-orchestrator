package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"strings"
)

// Report summarizes a set of outcomes with a fan-in Bagua.
type Report struct {
	Overall Bagua     `json:"bagua"`
	Tag     string    `json:"tag"`
	Items   []Outcome `json:"projects"`
}

// BuildReport fans in the outcomes' trigrams.
func BuildReport(outs []Outcome) Report {
	var names []string
	for _, o := range outs {
		names = append(names, o.Record.Bagua.Trigram)
	}
	b := BaguaFor(TrigramToStatus(FanIn(names)))
	return Report{Overall: b, Tag: b.Tag(), Items: outs}
}

// TrigramToStatus returns a (status, readiness) pair that renders trigram t.
// It exists so the overall annotation reuses the same constructor.
func TrigramToStatus(t string) (string, string) {
	switch t {
	case "li":
		return StDone, RdVerified
	case "dui":
		return StDone, RdUnverified
	case "kan":
		return StQueued, ""
	case "zhen":
		return StDispatched, ""
	case "xun":
		return StFailed, ""
	case "gen":
		return StBlocked, ""
	}
	return "", ""
}

// WriteText prints a human-readable summary.
func (r Report) WriteText(w io.Writer) {
	for _, o := range r.Items {
		rec := o.Record
		skip := ""
		if o.Skipped {
			skip = " (skipped, already done)"
		}
		fmt.Fprintf(w, "%-40s %-10s %-10s %s%s\n", rec.Repo, rec.Status, rec.Readiness, rec.Bagua.Tag(), skip)
		if rec.Detail != "" {
			fmt.Fprintf(w, "    %s\n", rec.Detail)
		}
	}
	fmt.Fprintf(w, "overall %s\n", r.Tag)
}

// WriteJSON prints the report as indented JSON.
func (r Report) WriteJSON(w io.Writer) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(r)
}

var htmlTpl = template.Must(template.New("r").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>kiro-orchestrator report</title>
<style>body{font:14px monospace;margin:2rem}table{border-collapse:collapse}td,th{border:1px solid #888;padding:.3rem .6rem;text-align:left}</style>
</head><body>
<h1>kiro-orchestrator report</h1>
<p>overall {{.Tag}}</p>
<table><tr><th>repo</th><th>status</th><th>readiness</th><th>job</th><th>duration ms</th><th>bagua</th><th>detail</th></tr>
{{range .Items}}<tr><td>{{.Record.Repo}}</td><td>{{.Record.Status}}</td><td>{{.Record.Readiness}}</td><td>{{.Record.JobID}}</td><td>{{.Record.DurationMS}}</td><td>{{.Record.Bagua.Tag}}</td><td>{{.Record.Detail}}</td></tr>
{{end}}</table>
</body></html>
`))

// WriteHTML renders a self-contained HTML report.
func (r Report) WriteHTML(w io.Writer) error { return htmlTpl.Execute(w, r) }

// Explain returns the built-in description printed by `explain`.
func Explain() string {
	var b strings.Builder
	b.WriteString("kiro-orchestrator: queue -> kiro_run -> poll kiro_result -> verify -> ledger\n\n")
	b.WriteString("Record status -> trigram:\n")
	b.WriteString("  queued -> kan; dispatched -> zhen; done+verified -> li;\n")
	b.WriteString("  done+unverified -> dui; done+unchecked -> kan; failed -> xun;\n")
	b.WriteString("  blocked/canceled -> gen\n")
	b.WriteString("Fan-in precedence: " + strings.Join(FanInOrder, " > ") + "\n\n")
	for _, t := range Trigrams {
		fmt.Fprintf(&b, "  %s %-5s %s %d %-18s %s\n", t.Glyph, t.Name, t.Bits, t.Code, t.Meaning, t.Act)
	}
	b.WriteString("\nExit codes: 0 ok, 1 failures or unverified, 2 usage, 3 authorization window closed.\n")
	return b.String()
}
