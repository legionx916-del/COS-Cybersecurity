package partnership

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNegotiationRequiresTermsAndAnAgreementReference(t *testing.T) {
	svc, _, _ := newTestService(t)
	opportunity, _ := seedOrg(t, svc, "Acme AI", "dana@acme.example")

	if _, err := svc.RecordNegotiation(NegotiationInput{OpportunityID: opportunity.ID, Status: "NONSENSE"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("unknown status: err = %v", err)
	}
	if _, err := svc.RecordNegotiation(NegotiationInput{OpportunityID: opportunity.ID, Status: NegotiationSigned, AgreementRef: "AG-1"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("signed without terms: err = %v", err)
	}
	if _, err := svc.RecordNegotiation(NegotiationInput{OpportunityID: opportunity.ID, Status: NegotiationSigned, Terms: []string{"20% revenue share"}}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("signed without a reference: err = %v", err)
	}
	if _, err := svc.RecordNegotiation(NegotiationInput{OpportunityID: "opp_missing", Status: NegotiationDiscussion}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown opportunity: err = %v", err)
	}

	discussion, err := svc.RecordNegotiation(NegotiationInput{
		OpportunityID:    opportunity.ID,
		Status:           NegotiationDiscussion,
		Terms:            []string{"pilot in Q1"},
		CounterpartyName: "Dana Lee",
		Actor:            "Ilya",
	})
	if err != nil {
		t.Fatalf("record discussion: %v", err)
	}
	if discussion.ID == "" || discussion.Organization != "Acme AI" {
		t.Fatalf("negotiation = %+v", discussion)
	}

	signed, err := svc.RecordNegotiation(NegotiationInput{
		OpportunityID: opportunity.ID,
		Status:        NegotiationSigned,
		Terms:         []string{"20% revenue share", "12 month term"},
		AgreementRef:  "AG-2026-014",
		Actor:         "Ilya",
	})
	if err != nil {
		t.Fatalf("record signed: %v", err)
	}
	if signed.SignedAt == nil || signed.AgreementRef != "AG-2026-014" {
		t.Fatalf("signed record = %+v", signed)
	}
	updated, err := svc.Opportunity(opportunity.ID)
	if err != nil {
		t.Fatalf("opportunity: %v", err)
	}
	if updated.Stage != StagePartnered {
		t.Fatalf("stage = %s, want PARTNERED after a signed agreement", updated.Stage)
	}
	list, err := svc.Negotiations()
	if err != nil || len(list) != 1 {
		t.Fatalf("negotiations = %+v err=%v", list, err)
	}
	audit, err := svc.Audit()
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	recorded := 0
	for _, entry := range audit {
		if entry.Action == "negotiation.recorded" {
			recorded++
		}
	}
	if recorded != 2 {
		t.Fatalf("negotiation audit entries = %d, want 2", recorded)
	}
}

func TestMarketSignalsRequireAnAttributableSource(t *testing.T) {
	svc, _, _ := newTestService(t)
	if _, err := svc.AddMarketSignal(MarketSignalInput{Organization: "Rival", Claim: "raised a Series B"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("unsourced signal: err = %v", err)
	}
	if _, err := svc.AddMarketSignal(MarketSignalInput{Organization: "Rival", Claim: "raised a Series B", Source: "ftp://rival.example"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("non-http source: err = %v", err)
	}
	if _, err := svc.AddMarketSignal(MarketSignalInput{Kind: "rumour", Organization: "Rival", Claim: "x", Source: "https://rival.example"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("unknown kind: err = %v", err)
	}
	signal, err := svc.AddMarketSignal(MarketSignalInput{
		Kind:         "competitor",
		Organization: "Rival",
		Claim:        "publishes an integration with the same model providers",
		Source:       "https://rival.example/changelog",
		Impact:       "differentiation depends on verified breadth, not claims",
		Actor:        "Ilya",
	})
	if err != nil {
		t.Fatalf("add signal: %v", err)
	}
	if signal.ID == "" || signal.CreatedBy != "Ilya" {
		t.Fatalf("signal = %+v", signal)
	}
	signals, err := svc.MarketSignals()
	if err != nil || len(signals) != 1 {
		t.Fatalf("signals = %+v err=%v", signals, err)
	}
}

func TestNextActionsPrioritiseRecordedUrgency(t *testing.T) {
	svc, _, clock := newTestService(t)
	approvedOrg, approvedContact := seedOrg(t, svc, "Acme AI", "dana@acme.example")
	dueOrg, _ := seedOrg(t, svc, "Beta Labs", "sam@beta.example")
	pendingOrg, pendingContact := seedOrg(t, svc, "Gamma Systems", "team@gamma.example")
	archivedOrg, _ := seedOrg(t, svc, "Closed Corp", "old@closed.example")

	draft, err := svc.CreateDraft(context.Background(), draftInput(approvedOrg, approvedContact))
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if _, err := svc.ApproveDraft(draft.ID, "Ilya Novak"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := svc.CreateDraft(context.Background(), draftInput(pendingOrg, pendingContact)); err != nil {
		t.Fatalf("create pending draft: %v", err)
	}
	due := clock.Add(-2 * 24 * time.Hour)
	if _, err := svc.SetDeal(DealInput{OpportunityID: dueOrg.ID, ValueCents: 900_000_000, NextAction: "call the CTO", NextActionDue: &due}); err != nil {
		t.Fatalf("set deal: %v", err)
	}
	if _, err := svc.UpdateStage(archivedOrg.ID, StageArchived, "Ilya"); err != nil {
		t.Fatalf("archive: %v", err)
	}

	report, err := svc.NextActions(ActionInput{})
	if err != nil {
		t.Fatalf("next actions: %v", err)
	}
	if len(report.Actions) != 3 {
		t.Fatalf("actions = %+v, want three (archived excluded)", report.Actions)
	}
	kinds := map[string]NextAction{}
	for _, action := range report.Actions {
		kinds[action.Organization] = action
		if action.OpportunityID == archivedOrg.ID {
			t.Fatal("an archived opportunity was queued")
		}
	}
	if kinds["Acme AI"].Kind != ActionSendApprovedDraft || kinds["Acme AI"].DraftID != draft.ID {
		t.Fatalf("approved draft action = %+v", kinds["Acme AI"])
	}
	if kinds["Beta Labs"].Kind != ActionFollowUp || !kinds["Beta Labs"].Overdue {
		t.Fatalf("due action = %+v", kinds["Beta Labs"])
	}
	if kinds["Gamma Systems"].Kind != ActionApproveDraft {
		t.Fatalf("pending draft action = %+v", kinds["Gamma Systems"])
	}
	// The overdue $9m action outranks an approved message at an unidentified org.
	if report.Actions[0].OpportunityID != dueOrg.ID {
		t.Fatalf("first action = %+v, want the overdue high-value follow-up", report.Actions[0])
	}
	if !strings.Contains(strings.Join(report.Warnings, " "), "no thesis is saved") {
		t.Fatalf("warnings = %v, want the missing-thesis note", report.Warnings)
	}
	for index := 1; index < len(report.Actions); index++ {
		if report.Actions[index-1].Priority < report.Actions[index].Priority {
			t.Fatal("actions are not sorted by priority")
		}
	}
	if _, err := svc.NextActions(ActionInput{Weights: ActionWeights{Fit: 80, Urgency: 80}}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("bad weights: err = %v", err)
	}
}

func TestPrepareNextActionNeverSends(t *testing.T) {
	svc, _, clock := newTestService(t)
	opportunity, contact := seedOrg(t, svc, "Beta Labs", "sam@beta.example")
	due := clock.Add(-time.Hour)
	if _, err := svc.SetDeal(DealInput{OpportunityID: opportunity.ID, ValueCents: 100_000, NextAction: "send the follow-up note", NextActionDue: &due}); err != nil {
		t.Fatalf("set deal: %v", err)
	}

	prepared, err := svc.PrepareNextAction(context.Background(), PrepareActionInput{
		OpportunityID:      opportunity.ID,
		SenderName:         "Ilya Novak",
		SenderRole:         "Founder",
		SenderOrganization: "Omnibot Buddy",
		Actor:              "Ilya",
	})
	if err != nil {
		t.Fatalf("prepare action: %v", err)
	}
	if prepared.Status != DraftPending || !prepared.RequiresHuman {
		t.Fatalf("prepared draft = %s requires_human=%t, want PENDING_APPROVAL", prepared.Status, prepared.RequiresHuman)
	}
	if prepared.RecipientEmail != contact.Email {
		t.Fatalf("prepared draft recipient = %s, want %s", prepared.RecipientEmail, contact.Email)
	}
	if !strings.Contains(prepared.Body, "next-best-action queue") {
		t.Fatal("prepared draft lost the queue context")
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: prepared.ID, Provider: "testmail"}); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("unapproved prepared draft: err = %v, want ErrApprovalRequired", err)
	}

	// A second preparation is refused because a draft already covers the action.
	if _, err := svc.PrepareNextAction(context.Background(), PrepareActionInput{OpportunityID: opportunity.ID, SenderName: "Ilya"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("second prepare: err = %v, want a refusal", err)
	}

	// A record without evidence cannot be turned into a message that asserts fit.
	gap, _ := seedOrg(t, svc, "Quiet Co", "hi@quiet.example")
	if _, err := svc.UpdateStage(gap.ID, StageQualified, "Ilya"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if _, err := svc.PrepareNextAction(context.Background(), PrepareActionInput{OpportunityID: gap.ID, SenderName: "Ilya"}); !errors.Is(err, ErrInsufficientData) {
		t.Fatalf("evidence gap prepare: err = %v, want ErrInsufficientData", err)
	}
}

func TestForecastSeparatesContractedAndRealizedValue(t *testing.T) {
	svc, _, _ := newTestService(t)
	opportunity, _ := seedOrg(t, svc, "Acme AI", "dana@acme.example")
	if _, err := svc.SetDeal(DealInput{OpportunityID: opportunity.ID, ValueCents: 1_000_000}); err != nil {
		t.Fatalf("set deal: %v", err)
	}
	if _, err := svc.RecordNegotiation(NegotiationInput{
		OpportunityID: opportunity.ID,
		Status:        NegotiationSigned,
		Terms:         []string{"annual licence"},
		AgreementRef:  "AG-7",
		Actor:         "Ilya",
	}); err != nil {
		t.Fatalf("record signed: %v", err)
	}

	forecast, err := svc.Forecast()
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if forecast.ContractsSigned != 1 {
		t.Fatalf("contracts signed = %d, want 1", forecast.ContractsSigned)
	}
	if forecast.ContractedTotalCents == nil || *forecast.ContractedTotalCents != 1_000_000 {
		t.Fatalf("contracted total = %v, want 1000000", forecast.ContractedTotalCents)
	}
	if forecast.RealizedTotalCents == nil || *forecast.RealizedTotalCents != 0 {
		t.Fatalf("realized total = %v, want 0", forecast.RealizedTotalCents)
	}
	if forecast.Currencies[0].VarianceCents != 1_000_000 {
		t.Fatalf("variance = %d, want 1000000", forecast.Currencies[0].VarianceCents)
	}
	if !strings.Contains(strings.Join(forecast.Assumptions, " "), "not audited") {
		t.Fatalf("assumptions do not separate realized from audited revenue: %v", forecast.Assumptions)
	}

	if _, err := svc.SetDeal(DealInput{OpportunityID: opportunity.ID, ValueCents: 1_000_000, RealizedCents: 250_000}); err != nil {
		t.Fatalf("record realized: %v", err)
	}
	forecast, err = svc.Forecast()
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if *forecast.RealizedTotalCents != 250_000 || forecast.Currencies[0].VarianceCents != 750_000 {
		t.Fatalf("realized = %d variance = %d", *forecast.RealizedTotalCents, forecast.Currencies[0].VarianceCents)
	}

	if _, err := svc.SetDeal(DealInput{OpportunityID: opportunity.ID, ValueCents: 1_000_000, RealizedCents: 2_000_000}); err != nil {
		t.Fatalf("record over-realized: %v", err)
	}
	forecast, err = svc.Forecast()
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if !strings.Contains(strings.Join(forecast.Warnings, " "), "exceeds the recorded contract value") {
		t.Fatalf("warnings = %v, want the over-realization note", forecast.Warnings)
	}
	if _, err := svc.SetDeal(DealInput{OpportunityID: opportunity.ID, RealizedCents: -1}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("negative realized: err = %v", err)
	}
}
