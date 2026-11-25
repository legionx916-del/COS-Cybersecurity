// Package intelligence is the reasoning layer between the Omnibot Buddy
// assistant and the model connections.
//
// It does three things and nothing magical:
//
//   - Plan: reads the operator's request and chooses which recorded evidence to
//     gather and how to distribute the answer across connected models. The rules
//     are deterministic and documented, never a pretend model.
//   - Tool: runs the chosen read-only tools over the workspace and returns
//     evidence (facts, items, notes, failures).
//   - Verify: checks the model's answer against that evidence and flags figures
//     nothing recorded, plus claims of actions the assistant cannot take.
//
// The model still does the language work; this package makes sure it is grounded,
// that its routing is visible, and that its answer is not accepted unexamined.
package intelligence

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Fact is one recorded number or statement the assistant may quote.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Item is one recorded record the assistant may reason about.
type Item struct {
	Kind    string     `json:"kind"`
	Title   string     `json:"title"`
	Detail  string     `json:"detail,omitempty"`
	Due     *time.Time `json:"due,omitempty"`
	Overdue bool       `json:"overdue,omitempty"`
}

// Evidence is what one tool found. A failed tool is evidence too: it says the
// assistant could not read that part of the workspace.
type Evidence struct {
	Tool      string   `json:"tool"`
	OK        bool     `json:"ok"`
	Error     string   `json:"error,omitempty"`
	LatencyMS int64    `json:"latency_ms,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Facts     []Fact   `json:"facts,omitempty"`
	Items     []Item   `json:"items,omitempty"`
	Notes     []string `json:"notes,omitempty"`
}

// Tool is one read-only capability the assistant may run. Run is supplied by the
// connector; this package only orders and executes it.
type Tool struct {
	Name        string                                      `json:"name"`
	Description string                                      `json:"description"`
	Run         func(ctx context.Context) (Evidence, error) `json:"-"`
}

// Registry is the ordered tool catalogue for one request.
type Registry struct {
	tools []Tool
}

// NewRegistry builds a catalogue.
func NewRegistry(tools ...Tool) *Registry { return &Registry{tools: tools} }

// Add appends a tool and returns the registry for chaining.
func (r *Registry) Add(tool Tool) *Registry {
	r.tools = append(r.tools, tool)
	return r
}

// List returns the catalogue in registration order.
func (r *Registry) List() []Tool { return append([]Tool(nil), r.tools...) }

// Names lists the tool names.
func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.tools))
	for _, tool := range r.tools {
		out = append(out, tool.Name)
	}
	return out
}

// Run executes the named tools in parallel, bounded by a per-tool timeout, and
// returns evidence in the requested order. An unknown name yields a failed
// evidence entry rather than an error: the plan stays visible either way.
func (r *Registry) Run(ctx context.Context, names []string, timeout time.Duration) []Evidence {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	byName := map[string]Tool{}
	for _, tool := range r.tools {
		byName[tool.Name] = tool
	}
	selected := make([]Tool, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		tool, ok := byName[name]
		if !ok {
			selected = append(selected, Tool{Name: name})
			continue
		}
		selected = append(selected, tool)
	}

	out := make([]Evidence, len(selected))
	var wg sync.WaitGroup
	for index, tool := range selected {
		wg.Add(1)
		go func(index int, tool Tool) {
			defer wg.Done()
			if tool.Run == nil {
				out[index] = Evidence{Tool: tool.Name, OK: false, Error: "this tool is not available"}
				return
			}
			toolCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			started := time.Now()
			evidence, err := tool.Run(toolCtx)
			evidence.Tool = tool.Name
			evidence.LatencyMS = time.Since(started).Milliseconds()
			if err != nil {
				evidence.OK = false
				evidence.Error = err.Error()
			} else {
				evidence.OK = true
			}
			out[index] = evidence
		}(index, tool)
	}
	wg.Wait()
	return out
}

// Intent names the kind of request the planner recognised.
const (
	IntentWorkspace     = "workspace"
	IntentAttention     = "attention"
	IntentPipeline      = "pipeline"
	IntentRelationships = "relationships"
	IntentOutreach      = "outreach"
	IntentNegotiation   = "negotiation"
	IntentModels        = "models"
	IntentIntegrations  = "integrations"
)

// Strategy names how an answer is distributed across connections.
const (
	StrategyAuto  = "auto"
	StrategyPanel = "panel"
	StrategyChain = "chain"
)

// Plan is the visible routing decision for one request.
type Plan struct {
	Intent   string   `json:"intent"`
	Strategy string   `json:"strategy"`
	Tools    []string `json:"tools"`
	Reasons  []string `json:"reasons,omitempty"`
}

type intentRule struct {
	intent   string
	keywords []string
	tools    []string
	reason   string
}

// The rules are ordered: the first matching intent wins, and the compact
// workspace briefing is always gathered first when it is in the catalogue.
var intentRules = []intentRule{
	{
		intent:   IntentIntegrations,
		keywords: []string{"integration", "connector", "github", "receipt", "external action", "approval request"},
		tools:    []string{"integrations.status"},
		reason:   "the request is about connected integrations, approvals or execution receipts",
	},
	{
		intent:   IntentModels,
		keywords: []string{"model", "provider", "connection", "routing", "which ai", "agent", "panel"},
		tools:    []string{"models.health"},
		reason:   "the request asks about model connections or routing",
	},
	{
		intent:   IntentOutreach,
		keywords: []string{"draft", "email", "outreach", "approv", "send", "reply", "campaign", "message"},
		tools:    []string{"workspace.outreach"},
		reason:   "the request is about outreach, drafts or approvals",
	},
	{
		intent:   IntentAttention,
		keywords: []string{"overdue", "due", "attention", "priorit", "next action", "next step", "follow-up", "follow up", "what should", "focus", "this week"},
		tools:    []string{"workspace.next_actions", "workspace.follow_ups"},
		reason:   "the request asks what needs attention or what to do next",
	},
	{
		intent:   IntentPipeline,
		keywords: []string{"pipeline", "revenue", "forecast", "deal", "money", "weighted", "won", "contract value", "closed"},
		tools:    []string{"workspace.pipeline"},
		reason:   "the request is about pipeline, deals or revenue",
	},
	{
		intent:   IntentNegotiation,
		keywords: []string{"negotiat", "agreement", "terms", "proposal", "signed"},
		tools:    []string{"workspace.negotiations"},
		reason:   "the request is about negotiations or agreements",
	},
	{
		intent:   IntentRelationships,
		keywords: []string{"relationship", "partner", "contact", "organization", "organisation", "investor", "who are", "who is"},
		tools:    []string{"workspace.relationships"},
		reason:   "the request is about the recorded relationships",
	},
}

var panelKeywords = []string{"compare", "second opinion", "another model", "multiple models", "several models", "panel", "cross-check", "cross check", "two models", "agents"}
var chainKeywords = []string{"fallback", "failover", "try another", "try a different model"}

// PlanFor decides intent, tools and strategy from the request text. It reads no
// model and no workspace data, so the decision itself is auditable.
func PlanFor(message string, catalog []Tool) Plan {
	text := strings.ToLower(strings.TrimSpace(message))
	available := map[string]bool{}
	for _, tool := range catalog {
		available[tool.Name] = true
	}
	plan := Plan{Intent: IntentWorkspace, Strategy: StrategyAuto}

	// Strategy first, so an explicit request for several models always wins.
	for _, keyword := range panelKeywords {
		if strings.Contains(text, keyword) {
			plan.Strategy = StrategyPanel
			plan.Reasons = append(plan.Reasons, fmt.Sprintf("the request mentions %q, so several connected models are consulted", keyword))
			break
		}
	}
	if plan.Strategy == StrategyAuto {
		for _, keyword := range chainKeywords {
			if strings.Contains(text, keyword) {
				plan.Strategy = StrategyChain
				plan.Reasons = append(plan.Reasons, fmt.Sprintf("the request mentions %q, so routing falls back across connections", keyword))
				break
			}
		}
	}

	for _, rule := range intentRules {
		matched := ""
		for _, keyword := range rule.keywords {
			if strings.Contains(text, keyword) {
				matched = keyword
				break
			}
		}
		if matched == "" {
			continue
		}
		plan.Intent = rule.intent
		plan.Reasons = append(plan.Reasons, fmt.Sprintf("%s (matched %q)", rule.reason, matched))
		for _, tool := range rule.tools {
			if available[tool] {
				plan.Tools = append(plan.Tools, tool)
			}
		}
		break
	}
	if plan.Intent == IntentWorkspace {
		plan.Reasons = append(plan.Reasons, "no specialised intent matched, so the compact workspace briefing is used")
	}
	// The workspace briefing always grounds the answer; it is cheap and read-only.
	if available["workspace.briefing"] {
		plan.Tools = append([]string{"workspace.briefing"}, plan.Tools...)
	}
	plan.Tools = dedupe(plan.Tools)
	if len(plan.Tools) > 4 {
		plan.Tools = plan.Tools[:4]
	}
	return plan
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// Verification verdicts.
const (
	VerdictVerified    = "verified"
	VerdictPartial     = "partial"
	VerdictUnsupported = "unsupported"
	VerdictNoFigures   = "no_figures"
	VerdictNoEvidence  = "no_evidence"
)

// Verification is the result of checking an answer against tool evidence.
type Verification struct {
	Verdict          string   `json:"verdict"`
	FiguresChecked   int      `json:"figures_checked"`
	FiguresSupported int      `json:"figures_supported"`
	Unsupported      []string `json:"unsupported,omitempty"`
	UnsafeClaims     []string `json:"unsafe_claims,omitempty"`
	Notes            []string `json:"notes,omitempty"`
}

var figurePattern = regexp.MustCompile(`\b\d[\d,]*(?:\.\d+)?\b`)

// unsafePhrases are claims of actions Omnibot Buddy cannot perform. They are
// flagged, never silently tolerated.
var unsafePhrases = []string{
	"i sent", "i've sent", "i have sent", "i emailed", "i've emailed",
	"i approved", "i deleted", "i removed", "i rotated", "i invited",
	"i changed the record", "email has been sent", "message sent",
}

// Verify compares the answer's numeric claims with the recorded evidence.
func Verify(answer string, evidence []Evidence) Verification {
	verification := Verification{Verdict: VerdictNoFigures}
	if len(evidence) == 0 {
		verification.Verdict = VerdictNoEvidence
		verification.Notes = append(verification.Notes, "no tools were run, so no recorded evidence supports this answer")
		return verification
	}
	recorded := map[string]bool{}
	toolFailures := []string{}
	for _, entry := range evidence {
		if !entry.OK {
			toolFailures = append(toolFailures, entry.Tool)
		}
		for _, fact := range entry.Facts {
			for _, number := range figurePattern.FindAllString(fact.Value+" "+fact.Label, -1) {
				recorded[normalizeFigure(number)] = true
			}
		}
		for _, item := range entry.Items {
			for _, number := range figurePattern.FindAllString(item.Title+" "+item.Detail, -1) {
				recorded[normalizeFigure(number)] = true
			}
		}
	}
	if len(toolFailures) > 0 {
		sort.Strings(toolFailures)
		verification.Notes = append(verification.Notes, "could not read: "+strings.Join(toolFailures, ", "))
	}

	seen := map[string]bool{}
	for _, raw := range figurePattern.FindAllString(answer, -1) {
		normalized := normalizeFigure(raw)
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		verification.FiguresChecked++
		if recorded[normalized] {
			verification.FiguresSupported++
			continue
		}
		verification.Unsupported = append(verification.Unsupported, raw)
	}
	if verification.FiguresChecked > 0 {
		switch {
		case verification.FiguresSupported == verification.FiguresChecked:
			verification.Verdict = VerdictVerified
		case verification.FiguresSupported == 0:
			verification.Verdict = VerdictUnsupported
		default:
			verification.Verdict = VerdictPartial
		}
	} else {
		verification.Notes = append(verification.Notes, "the answer makes no numeric claim that can be checked against the records")
	}
	if len(verification.Unsupported) > 0 {
		verification.Notes = append(verification.Notes, "figures with no recorded source: "+strings.Join(verification.Unsupported, ", "))
	}

	lower := strings.ToLower(answer)
	for _, phrase := range unsafePhrases {
		if strings.Contains(lower, phrase) {
			verification.UnsafeClaims = append(verification.UnsafeClaims, phrase)
		}
	}
	if len(verification.UnsafeClaims) > 0 {
		verification.Notes = append(verification.Notes, "the assistant cannot send, approve, delete or change records; this answer claims otherwise")
	}
	return verification
}

// normalizeFigure strips grouping separators and a trailing .0 so 12,000 and
// 12000 compare equal.
func normalizeFigure(raw string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	if strings.HasSuffix(cleaned, ".0") {
		cleaned = strings.TrimSuffix(cleaned, ".0")
	}
	if value, err := strconv.ParseFloat(cleaned, 64); err == nil {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	return cleaned
}

// RenderEvidence turns tool output into the CONTEXT block used in the prompt.
func RenderEvidence(evidence []Evidence) string {
	var sb strings.Builder
	if len(evidence) == 0 {
		sb.WriteString("No tools were run, so no workspace records are available.\n")
		return sb.String()
	}
	for _, entry := range evidence {
		fmt.Fprintf(&sb, "Tool %s", entry.Tool)
		if !entry.OK {
			sb.WriteString(": UNAVAILABLE — " + strings.TrimSpace(entry.Error) + "\n")
			continue
		}
		if summary := strings.TrimSpace(entry.Summary); summary != "" {
			sb.WriteString(": " + summary + "\n")
		} else {
			sb.WriteString("\n")
		}
		for _, fact := range entry.Facts {
			fmt.Fprintf(&sb, "- %s: %s\n", fact.Label, fact.Value)
		}
		for _, item := range entry.Items {
			line := fmt.Sprintf("- [%s] %s", item.Kind, item.Title)
			if item.Detail != "" {
				line += " — " + item.Detail
			}
			if item.Overdue {
				line += " (overdue)"
			} else if item.Due != nil {
				line += " (due " + item.Due.Format("2006-01-02") + ")"
			}
			sb.WriteString(line + "\n")
		}
		for _, note := range entry.Notes {
			sb.WriteString("- note: " + note + "\n")
		}
	}
	return sb.String()
}
