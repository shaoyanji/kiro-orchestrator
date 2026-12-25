package main

import (
	"fmt"
	"strings"
)

// Trigram is one row of the canonical Bagua table.
type Trigram struct {
	Glyph   string
	Name    string
	Bits    string
	Code    int
	Meaning string
	Act     string
}

// Trigrams is ordered by fan-in-neutral table order (qian..kun).
var Trigrams = []Trigram{
	{"☰", "qian", "111", 7, "full-triad-oracle", "synthesize"},
	{"☱", "dui", "110", 6, "structural-policy", "validate"},
	{"☲", "li", "101", 5, "evidenced-policy", "ground"},
	{"☳", "zhen", "100", 4, "policy-boundary", "act"},
	{"☴", "xun", "011", 3, "typed-claim", "tension"},
	{"☵", "kan", "010", 2, "ontology-only", "uncertainty"},
	{"☶", "gen", "001", 1, "epistemic-only", "halt"},
	{"☷", "kun", "000", 0, "ungrounded-prose", "eof"},
}

// FanInOrder is the defensive-beats-forward precedence, strongest first.
var FanInOrder = []string{"gen", "xun", "kan", "dui", "zhen", "li", "qian", "kun"}

// Bagua is the JSON annotation object attached to records and reports.
type Bagua struct {
	V            int    `json:"v"`
	Trigram      string `json:"trigram"`
	Bits         string `json:"bits"`
	Code         int    `json:"code"`
	Meaning      string `json:"meaning"`
	Act          string `json:"act"`
	EvidenceTier string `json:"evidence_tier"`
	EvidenceRank int    `json:"evidence_rank"`
	ParetoParity bool   `json:"pareto_parity"`
	Holds        bool   `json:"holds"`
	Byte         int    `json:"byte"`
}

// LookupTrigram finds a trigram by name.
func LookupTrigram(name string) (Trigram, bool) {
	for _, t := range Trigrams {
		if t.Name == name {
			return t, true
		}
	}
	return Trigram{}, false
}

// OracleByte computes code + rank*8 + parity*64 + holds*128.
func OracleByte(code, rank int, parity, holds bool) int {
	b := code + rank*8
	if parity {
		b += 64
	}
	if holds {
		b += 128
	}
	return b
}

// NewBagua builds the annotation object for a trigram name. Unknown names
// fall back to kun (ungrounded).
func NewBagua(name, tier string, rank int, parity, holds bool) Bagua {
	t, ok := LookupTrigram(name)
	if !ok {
		t, _ = LookupTrigram("kun")
	}
	return Bagua{
		V: 1, Trigram: t.Name, Bits: t.Bits, Code: t.Code, Meaning: t.Meaning, Act: t.Act,
		EvidenceTier: tier, EvidenceRank: rank, ParetoParity: parity, Holds: holds,
		Byte: OracleByte(t.Code, rank, parity, holds),
	}
}

// Tag renders the greppable form [bagua:<trigram>:<bits>:<code>:<meaning>:<act>].
func (b Bagua) Tag() string {
	return fmt.Sprintf("[bagua:%s:%s:%d:%s:%s]", b.Trigram, b.Bits, b.Code, b.Meaning, b.Act)
}

// Record status values written to the ledger.
const (
	StQueued     = "queued"
	StDispatched = "dispatched"
	StDone       = "done"
	StFailed     = "failed"
	StCanceled   = "canceled"
	StBlocked    = "blocked"
)

// Readiness values.
const (
	RdVerified   = "verified"
	RdUnverified = "unverified"
	RdUnchecked  = "unchecked"
)

// TrigramFor maps a record status and readiness to a trigram name.
// queued->kan, dispatched->zhen, done+verified->li, done+unverified->dui,
// done+unchecked->kan, failed->xun, blocked/canceled->gen.
func TrigramFor(status, readiness string) string {
	switch status {
	case StQueued:
		return "kan"
	case StDispatched:
		return "zhen"
	case StDone:
		switch readiness {
		case RdVerified:
			return "li"
		case RdUnverified:
			return "dui"
		default:
			return "kan"
		}
	case StFailed:
		return "xun"
	case StBlocked, StCanceled:
		return "gen"
	}
	return "kun"
}

// BaguaFor builds the annotation for a record. Evidence is "eval" (rank 0)
// when the result was verified, otherwise "none" (rank 1). Holds is true only
// for li.
func BaguaFor(status, readiness string) Bagua {
	tri := TrigramFor(status, readiness)
	if tri == "li" {
		return NewBagua(tri, "eval", 0, true, true)
	}
	return NewBagua(tri, "none", 1, false, false)
}

// FanIn returns the dominant trigram among names using FanInOrder.
// An empty input yields kun.
func FanIn(names []string) string {
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	for _, n := range FanInOrder {
		if have[n] {
			return n
		}
	}
	return "kun"
}

// GuardCtx carries the facts a validator knows when checking a transition.
type GuardCtx struct {
	History    []string // trigrams already recorded, oldest first
	ActiveKan  bool
	ActiveXun  bool
	Blocker    string // typed blocker (xun)
	Gap        string // explicit gap (kan)
	StopReason string // gen
	Target     string // dui
	Provenance string // li
	DryRunSeen bool   // zhen alternative to li
	StaleHead  bool
}

// CheckGuard validates moving to trigram next under the SPEC guard rules.
func CheckGuard(next string, c GuardCtx) error {
	if c.StaleHead && next != "dui" && next != "kan" && next != "gen" {
		return fmt.Errorf("stale HEAD downgrades posture to kan and forces dui")
	}
	seen := func(n string) bool {
		for _, h := range c.History {
			if h == n {
				return true
			}
		}
		return false
	}
	switch next {
	case "qian":
		if !seen("li") && !seen("dui") {
			return fmt.Errorf("qian requires prior li or dui")
		}
		if c.ActiveKan || c.ActiveXun {
			return fmt.Errorf("qian blocked by active kan or xun")
		}
	case "xun":
		if strings.TrimSpace(c.Blocker) == "" {
			return fmt.Errorf("xun requires a typed blocker")
		}
	case "kan":
		if strings.TrimSpace(c.Gap) == "" {
			return fmt.Errorf("kan requires an explicit gap")
		}
	case "zhen":
		if c.ActiveKan {
			return fmt.Errorf("zhen blocked by active kan")
		}
		if !seen("li") && !c.DryRunSeen {
			return fmt.Errorf("zhen requires li or a recorded dry-run")
		}
	case "gen":
		if strings.TrimSpace(c.StopReason) == "" {
			return fmt.Errorf("gen requires a stop reason")
		}
	case "dui":
		if strings.TrimSpace(c.Target) == "" {
			return fmt.Errorf("dui requires a target reference")
		}
	case "li":
		if strings.TrimSpace(c.Provenance) == "" {
			return fmt.Errorf("li requires provenance")
		}
	case "kun":
		return fmt.Errorf("kun is transport only and never a semantic claim")
	default:
		return fmt.Errorf("unknown trigram %q", next)
	}
	return nil
}
