package intelligence

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func catalog() []Tool {
	return []Tool{
		{Name: "workspace.briefing", Description: "compact workspace summary"},
		{Name: "workspace.pipeline", Description: "deals and forecast"},
		{Name: "workspace.next_actions", Description: "ranked actions"},
		{Name: "workspace.follow_ups", Description: "due and overdue"},
		{Name: "workspace.relationships", Description: "recorded organizations"},
		{Name: "workspace.outreach", Description: "drafts and sends"},
		{Name: "workspace.negotiations", Description: "negotiations"},
		{Name: "models.health", Description: "model connectivity"},
	}
}

func TestPlanSelectsIntentAndTools(t *testing.T) {
	cases := []struct {
		message  string
		intent   string
		contains string
	}{
		{"What needs attention this week?", IntentAttention, "workspace.next_actions"},
		{"Summarize the pipeline and deals", IntentPipeline, "workspace.pipeline"},
		{"Which drafts are awaiting approval?", IntentOutreach, "workspace.outreach"},
		{"What is the status of our negotiations?", IntentNegotiation, "workspace.negotiations"},
		{"Who are the investors we recorded?", IntentRelationships, "workspace.relationships"},
		{"Which models are connected?", IntentModels, "models.health"},
		{"Tell me about this workspace", IntentWorkspace, "workspace.briefing"},
	}
	for _, testCase := range cases {
		plan := PlanFor(testCase.message, catalog())
		if plan.Intent != testCase.intent {
			t.Fatalf("%q: intent = %q, want %q", testCase.message, plan.Intent, testCase.intent)
		}
		if !contains(plan.Tools, testCase.contains) {
			t.Fatalf("%q: tools = %v, want %q", testCase.message, plan.Tools, testCase.contains)
		}
		if plan.Tools[0] != "workspace.briefing" {
			t.Fatalf("%q: briefing should ground every plan, got %v", testCase.message, plan.Tools)
		}
		if len(plan.Tools) > 4 {
			t.Fatalf("%q: plan has %d tools, want at most 4", testCase.message, len(plan.Tools))
		}
		if len(plan.Reasons) == 0 {
			t.Fatalf("%q: plan has no recorded reason", testCase.message)
		}
	}
}

func TestPlanRoutesIntegrationQuestions(t *testing.T) {
	catalog := []Tool{{Name: "workspace.briefing"}, {Name: "integrations.status"}}
	plan := PlanFor("Which integrations are connected and what needs approval?", catalog)
	if plan.Intent != IntentIntegrations {
		t.Fatalf("intent = %q, want integrations", plan.Intent)
	}
	found := false
	for _, tool := range plan.Tools {
		if tool == "integrations.status" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tools = %v, want integrations.status", plan.Tools)
	}
}

func TestPlanChoosesPanelAndChain(t *testing.T) {
	if plan := PlanFor("Compare the answer across multiple models", catalog()); plan.Strategy != StrategyPanel {
		t.Fatalf("strategy = %q, want panel", plan.Strategy)
	}
	if plan := PlanFor("Give me a second opinion on the pipeline", catalog()); plan.Strategy != StrategyPanel {
		t.Fatalf("strategy = %q, want panel", plan.Strategy)
	}
	if plan := PlanFor("Use fallback if the first model fails", catalog()); plan.Strategy != StrategyChain {
		t.Fatalf("strategy = %q, want chain", plan.Strategy)
	}
	if plan := PlanFor("Summarize the pipeline", catalog()); plan.Strategy != StrategyAuto {
		t.Fatalf("strategy = %q, want auto", plan.Strategy)
	}
}

func TestPlanOnlyUsesAvailableTools(t *testing.T) {
	plan := PlanFor("Which drafts await approval?", []Tool{{Name: "workspace.briefing"}})
	if len(plan.Tools) != 1 || plan.Tools[0] != "workspace.briefing" {
		t.Fatalf("tools = %v, want only the briefing", plan.Tools)
	}
	plan = PlanFor("anything", nil)
	if len(plan.Tools) != 0 {
		t.Fatalf("tools = %v, want none", plan.Tools)
	}
}

func TestRegistryRunsInOrderAndIsolatesFailures(t *testing.T) {
	registry := NewRegistry(
		Tool{Name: "a", Run: func(context.Context) (Evidence, error) {
			time.Sleep(20 * time.Millisecond)
			return Evidence{Facts: []Fact{{Label: "A", Value: "1"}}}, nil
		}},
		Tool{Name: "b", Run: func(context.Context) (Evidence, error) {
			return Evidence{}, errors.New("store unavailable")
		}},
	)
	evidence := registry.Run(context.Background(), []string{"a", "b", "missing", "a"}, 2*time.Second)
	if len(evidence) != 3 {
		t.Fatalf("evidence = %d entries, want 3", len(evidence))
	}
	if evidence[0].Tool != "a" || !evidence[0].OK || len(evidence[0].Facts) != 1 {
		t.Fatalf("first evidence = %+v", evidence[0])
	}
	if evidence[1].OK || evidence[1].Error != "store unavailable" {
		t.Fatalf("second evidence = %+v", evidence[1])
	}
	if evidence[2].Tool != "missing" || evidence[2].OK {
		t.Fatalf("unknown tool evidence = %+v", evidence[2])
	}
}

func TestRegistryHonoursTimeout(t *testing.T) {
	registry := NewRegistry(Tool{Name: "slow", Run: func(ctx context.Context) (Evidence, error) {
		<-ctx.Done()
		return Evidence{}, ctx.Err()
	}})
	started := time.Now()
	evidence := registry.Run(context.Background(), []string{"slow"}, 30*time.Millisecond)
	if len(evidence) != 1 || evidence[0].OK {
		t.Fatalf("evidence = %+v", evidence)
	}
	if time.Since(started) > time.Second {
		t.Fatal("timeout was not honoured")
	}
}

func recordedEvidence() []Evidence {
	return []Evidence{{
		Tool: "workspace.pipeline",
		OK:   true,
		Facts: []Fact{
			{Label: "Weighted pipeline (USD)", Value: "USD 12,000 across 3 open deals"},
			{Label: "Overdue follow-ups", Value: "2"},
		},
		Items: []Item{{Kind: "next_action", Title: "Acme", Detail: "Send the approved proposal"}},
	}}
}

func TestVerifyRecognisesRecordedFigures(t *testing.T) {
	verification := Verify("USD 12,000 is open across 3 deals, with 2 overdue follow-ups.", recordedEvidence())
	if verification.Verdict != VerdictVerified {
		t.Fatalf("verdict = %q, want verified (%+v)", verification.Verdict, verification)
	}
	if verification.FiguresChecked != 3 || verification.FiguresSupported != 3 {
		t.Fatalf("figures = %d/%d, want 3/3", verification.FiguresSupported, verification.FiguresChecked)
	}
}

func TestVerifyFlagsUnrecordedFigures(t *testing.T) {
	verification := Verify("Weighted pipeline is USD 12,000 and revenue is USD 99,000.", recordedEvidence())
	if verification.Verdict != VerdictPartial {
		t.Fatalf("verdict = %q, want partial (%+v)", verification.Verdict, verification)
	}
	if len(verification.Unsupported) != 1 || verification.Unsupported[0] != "99,000" {
		t.Fatalf("unsupported = %v, want [99,000]", verification.Unsupported)
	}
}

func TestVerifyRejectsAnAnswerWithNoRecordedSource(t *testing.T) {
	verification := Verify("Revenue is 4000000 and we signed 17 contracts.", recordedEvidence())
	if verification.Verdict != VerdictUnsupported {
		t.Fatalf("verdict = %q, want unsupported", verification.Verdict)
	}
}

func TestVerifyFlagsActionsTheAssistantCannotTake(t *testing.T) {
	verification := Verify("I sent the proposal and approved the draft. Pipeline is USD 12,000.", recordedEvidence())
	if len(verification.UnsafeClaims) == 0 {
		t.Fatalf("unsafe claims were not flagged: %+v", verification)
	}
	joined := strings.Join(verification.Notes, " ")
	if !strings.Contains(joined, "cannot send") {
		t.Fatalf("notes do not explain the limit: %v", verification.Notes)
	}
}

func TestVerifyWithoutEvidenceOrFigures(t *testing.T) {
	if verification := Verify("Here is a general suggestion.", nil); verification.Verdict != VerdictNoEvidence {
		t.Fatalf("verdict = %q, want no_evidence", verification.Verdict)
	}
	verification := Verify("The workspace looks calm.", recordedEvidence())
	if verification.Verdict != VerdictNoFigures {
		t.Fatalf("verdict = %q, want no_figures", verification.Verdict)
	}
	if verification.FiguresChecked != 0 {
		t.Fatalf("figures checked = %d, want 0", verification.FiguresChecked)
	}
}

func TestRenderEvidenceStatesFailures(t *testing.T) {
	rendered := RenderEvidence([]Evidence{
		{Tool: "workspace.pipeline", OK: true, Facts: []Fact{{Label: "Open deals", Value: "3"}}},
		{Tool: "workspace.follow_ups", OK: false, Error: "store unavailable"},
	})
	if !strings.Contains(rendered, "Open deals: 3") {
		t.Fatalf("facts missing: %s", rendered)
	}
	if !strings.Contains(rendered, "UNAVAILABLE — store unavailable") {
		t.Fatalf("failure not stated: %s", rendered)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
