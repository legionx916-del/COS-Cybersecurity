package partnership

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedOrg adds one organization with an attributed contact.
func seedOrg(t *testing.T, svc *Service, organization, email string) (Opportunity, Contact) {
	t.Helper()
	result := ResearchResult{
		Organization: organization,
		Method:       MethodOperatorOnly,
		Analysis: Opportunity{
			Organization:   organization,
			Industry:       "inference infrastructure",
			Category:       CategoryTechnologyPartnership,
			MutualBenefits: []string{"Distribution through " + organization + "'s marketplace"},
			Contacts: []Contact{{
				Name:   "Dana Lee",
				Role:   "Head of Partnerships",
				Email:  email,
				Source: "https://" + strings.ToLower(strings.ReplaceAll(organization, " ", "")) + ".example/team",
			}},
		},
	}
	opportunity, created, err := svc.AcceptResearch(result, "tester")
	if err != nil {
		t.Fatalf("accept research: %v", err)
	}
	if !created {
		t.Fatalf("expected a new opportunity for %s", organization)
	}
	return opportunity, opportunity.Contacts[0]
}

// seedEvidencedOrg adds an organization with one cited claim and a score.
func seedEvidencedOrg(t *testing.T, svc *Service, organization string, category Category, compatibility int) Opportunity {
	t.Helper()
	result := ResearchResult{
		Organization: organization,
		Method:       MethodAIAssisted,
		Backend:      "fake-ai",
		Analysis: Opportunity{
			Organization:   organization,
			Industry:       "developer tooling",
			Category:       category,
			Summary:        organization + " publishes developer tooling used by AI teams.",
			Compatibility:  compatibility,
			MutualBenefits: []string{"Shared distribution to AI engineering teams"},
			Evidence: []Evidence{{
				Claim:  "publishes developer tooling for AI teams",
				Source: "https://" + strings.ToLower(strings.ReplaceAll(organization, " ", "")) + ".example/about",
			}},
			Confidence: "medium",
		},
	}
	opportunity, created, err := svc.AcceptResearch(result, "tester")
	if err != nil {
		t.Fatalf("accept research: %v", err)
	}
	if !created {
		t.Fatalf("expected a new opportunity for %s", organization)
	}
	return opportunity
}

func TestMatchScoresRecordedFieldsAndRequiresThesis(t *testing.T) {
	svc, _, _ := newTestService(t)
	opportunity, _ := seedOrg(t, svc, "Acme AI", "dana@acme.example")

	if _, err := svc.Match(MatchInput{}); !errors.Is(err, ErrInsufficientData) {
		t.Fatalf("match without a thesis: err = %v, want ErrInsufficientData", err)
	}

	thesis, err := svc.SetThesis(ThesisInput{
		Name:         "AI infrastructure partners",
		Sectors:      []string{"inference infrastructure"},
		Capabilities: []string{"marketplace"},
	})
	if err != nil {
		t.Fatalf("set thesis: %v", err)
	}
	if thesis.Weights != DefaultMatchWeights() {
		t.Fatalf("weights = %+v, want the documented defaults", thesis.Weights)
	}

	report, err := svc.Match(MatchInput{})
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if len(report.Matches) != 1 {
		t.Fatalf("matches = %+v, want one", report.Matches)
	}
	match := report.Matches[0]
	if match.OpportunityID != opportunity.ID {
		t.Fatalf("matched %s, want %s", match.OpportunityID, opportunity.ID)
	}
	// Sector 40 + capability 30 out of a possible 100: compatibility and
	// evidence are recorded as zero, so they contribute nothing.
	if match.Score != 70 {
		t.Fatalf("score = %d, want 70 (breakdown %+v)", match.Score, match.Breakdown)
	}
	if match.Band != "strong" {
		t.Fatalf("band = %q, want strong", match.Band)
	}
	joinedReasons := strings.Join(match.Reasons, " | ")
	if !strings.Contains(joinedReasons, "sector match") || !strings.Contains(joinedReasons, "capability overlap") {
		t.Fatalf("reasons do not cite the recorded fields: %s", joinedReasons)
	}
	joinedGaps := strings.Join(match.Gaps, " | ")
	if !strings.Contains(joinedGaps, "compatibility was never scored") || !strings.Contains(joinedGaps, "no cited evidence") {
		t.Fatalf("gaps do not report the missing fields: %s", joinedGaps)
	}
	if match.Contactable != 1 {
		t.Fatalf("contactable = %d, want 1", match.Contactable)
	}

	if _, err := svc.SetThesis(ThesisInput{
		Name:            "Evidence only",
		Sectors:         []string{"inference infrastructure"},
		RequireEvidence: true,
	}); err != nil {
		t.Fatalf("set thesis: %v", err)
	}
	report, err = svc.Match(MatchInput{})
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if len(report.Matches) != 0 {
		t.Fatalf("a record without evidence passed an evidence-gated thesis: %+v", report.Matches)
	}
	if len(report.Excluded) != 1 || !strings.Contains(report.Excluded[0].Reason, "requires evidence") {
		t.Fatalf("exclusion = %+v, want an evidence reason", report.Excluded)
	}
}

func TestMatchRejectsInvalidWeightsAndLowCompatibility(t *testing.T) {
	svc, _, _ := newTestService(t)
	seedEvidencedOrg(t, svc, "Beta Labs", CategoryTechnologyPartnership, 40)

	if _, err := svc.SetThesis(ThesisInput{Name: "bad weights", Weights: MatchWeights{Sector: 90, Capability: 90}}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("weights summing to 180: err = %v, want ErrInvalidRequest", err)
	}
	if _, err := svc.SetThesis(ThesisInput{Name: "threshold", MinCompatibility: 80, RequireEvidence: true}); err != nil {
		t.Fatalf("set thesis: %v", err)
	}
	report, err := svc.Match(MatchInput{})
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if len(report.Matches) != 0 || len(report.Excluded) != 1 {
		t.Fatalf("report = %+v, want the low-compatibility record excluded", report)
	}
	if !strings.Contains(report.Excluded[0].Reason, "below the thesis minimum") {
		t.Fatalf("exclusion reason = %q", report.Excluded[0].Reason)
	}
}

func TestDealValidationAndForecastArithmetic(t *testing.T) {
	svc, _, _ := newTestService(t)
	acme, _ := seedOrg(t, svc, "Acme AI", "dana@acme.example")
	beta, _ := seedOrg(t, svc, "Beta Labs", "sam@beta.example")

	if _, err := svc.SetDeal(DealInput{OpportunityID: "", ValueCents: 1}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("missing opportunity: err = %v", err)
	}
	if _, err := svc.SetDeal(DealInput{OpportunityID: acme.ID, ValueCents: -1}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("negative value: err = %v", err)
	}
	if _, err := svc.SetDeal(DealInput{OpportunityID: acme.ID, ValueCents: 1, Currency: "DOLLARS"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("bad currency: err = %v", err)
	}
	tooHigh := 101
	if _, err := svc.SetDeal(DealInput{OpportunityID: acme.ID, ValueCents: 1, Probability: &tooHigh}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("probability 101: err = %v", err)
	}
	if _, err := svc.SetDeal(DealInput{OpportunityID: "opp_missing", ValueCents: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown opportunity: err = %v", err)
	}

	if _, err := svc.SetDeal(DealInput{OpportunityID: acme.ID, ValueCents: 1_000_000, Actor: "tester"}); err != nil {
		t.Fatalf("set deal: %v", err)
	}
	operator := 80
	if _, err := svc.SetDeal(DealInput{OpportunityID: beta.ID, ValueCents: 5_000_000, Currency: "eur", Probability: &operator}); err != nil {
		t.Fatalf("set beta deal: %v", err)
	}

	forecast, err := svc.Forecast()
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if forecast.Deals != 2 || forecast.OpenDeals != 2 {
		t.Fatalf("deals = %d open = %d, want 2/2", forecast.Deals, forecast.OpenDeals)
	}
	if forecast.WeightedTotalCents != nil {
		t.Fatalf("mixed currencies produced a combined total: %d", *forecast.WeightedTotalCents)
	}
	if len(forecast.Currencies) != 2 {
		t.Fatalf("currencies = %+v, want USD and EUR", forecast.Currencies)
	}
	for _, bucket := range forecast.Currencies {
		switch bucket.Currency {
		case "USD":
			// IDENTIFIED defaults to 10% of 10,000.00.
			if bucket.WeightedCents != 100_000 {
				t.Fatalf("USD weighted = %d, want 100000", bucket.WeightedCents)
			}
		case "EUR":
			// The operator overrode the QUALIFIED default of 25% with 80%.
			if bucket.WeightedCents != 4_000_000 {
				t.Fatalf("EUR weighted = %d, want 4000000", bucket.WeightedCents)
			}
		default:
			t.Fatalf("unexpected currency %q", bucket.Currency)
		}
	}
	if !strings.Contains(strings.Join(forecast.Warnings, " "), "more than one currency") {
		t.Fatalf("mixed-currency warning missing: %v", forecast.Warnings)
	}
	if !strings.Contains(strings.Join(forecast.Assumptions, " "), "not a commitment") {
		t.Fatalf("assumptions do not state the forecast is planning-only: %v", forecast.Assumptions)
	}

	if _, err := svc.UpdateStage(beta.ID, StagePartnered, "tester"); err != nil {
		t.Fatalf("update stage: %v", err)
	}
	forecast, err = svc.Forecast()
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if forecast.WonDeals != 1 || forecast.OpenDeals != 1 {
		t.Fatalf("won = %d open = %d, want 1/1", forecast.WonDeals, forecast.OpenDeals)
	}
	for _, bucket := range forecast.Currencies {
		if bucket.Currency == "EUR" {
			if bucket.WonValueCents != 5_000_000 || bucket.WeightedCents != 0 {
				t.Fatalf("won EUR bucket = %+v, want won 5000000 and no open weight", bucket)
			}
		}
	}
}

func TestForecastReportsSingleCurrencyTotalAndMissingValue(t *testing.T) {
	svc, _, _ := newTestService(t)
	acme, _ := seedOrg(t, svc, "Acme AI", "dana@acme.example")
	if _, err := svc.SetDeal(DealInput{OpportunityID: acme.ID, ValueCents: 2_500_000}); err != nil {
		t.Fatalf("set deal: %v", err)
	}
	forecast, err := svc.Forecast()
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if forecast.Currency != "USD" || forecast.WeightedTotalCents == nil {
		t.Fatalf("forecast = %+v, want a USD total", forecast)
	}
	if *forecast.WeightedTotalCents != 250_000 {
		t.Fatalf("weighted total = %d, want 250000", *forecast.WeightedTotalCents)
	}
	beta, _ := seedOrg(t, svc, "Beta Labs", "sam@beta.example")
	if _, err := svc.SetDeal(DealInput{OpportunityID: beta.ID}); err != nil {
		t.Fatalf("set zero-value deal: %v", err)
	}
	forecast, err = svc.Forecast()
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	if forecast.MissingValue != 1 {
		t.Fatalf("missing value = %d, want 1", forecast.MissingValue)
	}
	if *forecast.WeightedTotalCents != 250_000 {
		t.Fatalf("a zero-value deal changed the weighted total: %d", *forecast.WeightedTotalCents)
	}
}

func TestFollowUpsReportOverdueActionsAndSilentThreads(t *testing.T) {
	svc, _, clock := newTestService(t)
	acme, acmeContact := seedOrg(t, svc, "Acme AI", "dana@acme.example")
	beta, betaContact := seedOrg(t, svc, "Beta Labs", "sam@beta.example")

	due := clock.Add(-3 * 24 * time.Hour)
	if _, err := svc.SetDeal(DealInput{
		OpportunityID: acme.ID,
		ValueCents:    1_000_000,
		NextAction:    "send the integration brief",
		NextActionDue: &due,
		Owner:         "Ilya",
	}); err != nil {
		t.Fatalf("set deal: %v", err)
	}

	draft, err := svc.CreateDraft(context.Background(), draftInput(beta, betaContact))
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if _, err := svc.ApproveDraft(draft.ID, "Ilya Novak"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: draft.ID, Provider: "testmail", Actor: "Ilya Novak"}); err != nil {
		t.Fatalf("send: %v", err)
	}

	report, err := svc.FollowUps(0)
	if err != nil {
		t.Fatalf("follow ups: %v", err)
	}
	if len(report.Due) != 1 || report.Due[0].OpportunityID != acme.ID {
		t.Fatalf("due = %+v, want the scheduled Acme action", report.Due)
	}
	if !report.Due[0].Overdue || report.Due[0].DaysOverdue != 3 || report.Overdue != 1 {
		t.Fatalf("overdue = %+v", report.Due[0])
	}
	// A message sent today is not yet a silent thread.
	if len(report.AwaitingReply) != 0 {
		t.Fatalf("awaiting reply = %+v, want none on the send day", report.AwaitingReply)
	}

	*clock = clock.Add(8 * 24 * time.Hour)
	report, err = svc.FollowUps(0)
	if err != nil {
		t.Fatalf("follow ups: %v", err)
	}
	if len(report.AwaitingReply) != 1 || report.AwaitingReply[0].OpportunityID != beta.ID {
		t.Fatalf("awaiting reply = %+v, want the Beta thread", report.AwaitingReply)
	}
	if report.AwaitingReply[0].DaysWaiting != 8 || report.AwaitingReply[0].LastEmail != betaContact.Email {
		t.Fatalf("awaiting reply detail = %+v", report.AwaitingReply[0])
	}
	_ = acmeContact
}

func TestProposalRefusesInventionAndCarriesEvidence(t *testing.T) {
	svc, _, _ := newTestService(t)
	empty, _ := seedOrg(t, svc, "No Evidence Ltd", "team@noevidence.example")
	// seedOrg records a mutual benefit, so strip it to test the empty case.
	if err := svc.store.Update(func(st *state) error {
		for index := range st.Opportunities {
			if st.Opportunities[index].ID == empty.ID {
				st.Opportunities[index].MutualBenefits = nil
				st.Opportunities[index].Summary = ""
				st.Opportunities[index].Notes = ""
				st.Opportunities[index].Evidence = nil
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("strip record: %v", err)
	}
	if _, err := svc.GenerateProposal(ProposalInput{OpportunityID: empty.ID}); !errors.Is(err, ErrInsufficientData) {
		t.Fatalf("proposal without evidence: err = %v, want ErrInsufficientData", err)
	}

	gamma := seedEvidencedOrg(t, svc, "Gamma Systems", CategoryInvestor, 72)
	proposal, err := svc.GenerateProposal(ProposalInput{
		OpportunityID: gamma.ID,
		Objectives:    []string{"reach AI engineering teams"},
		Timeline:      "first working session within a month",
		Actor:         "Ilya Novak",
	})
	if err != nil {
		t.Fatalf("generate proposal: %v", err)
	}
	if proposal.Version != 1 || proposal.GeneratedBy != "recorded-facts" {
		t.Fatalf("proposal meta = %+v", proposal)
	}
	if !strings.Contains(proposal.Markdown, "publishes developer tooling for AI teams") {
		t.Fatal("proposal does not quote the recorded evidence")
	}
	if !strings.Contains(proposal.Markdown, gamma.Evidence[0].Source) {
		t.Fatal("proposal dropped the evidence source")
	}
	if !strings.Contains(proposal.Markdown, "Assumptions and limits") || !strings.Contains(proposal.Markdown, "No partnership") {
		t.Fatal("proposal does not state its limits")
	}
	if len(proposal.Evidence) != 1 {
		t.Fatalf("proposal evidence = %+v", proposal.Evidence)
	}

	second, err := svc.GenerateProposal(ProposalInput{OpportunityID: gamma.ID})
	if err != nil {
		t.Fatalf("generate second proposal: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("version = %d, want 2", second.Version)
	}
	audit, err := svc.Audit()
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	generated := 0
	for _, entry := range audit {
		if entry.Action == "proposal.generated" && entry.Subject == proposal.ID {
			generated++
		}
	}
	if generated != 1 {
		t.Fatalf("audit entries for the proposal = %d, want 1", generated)
	}
}

func TestRaiseProfileValidationAndInvestorProposal(t *testing.T) {
	svc, _, _ := newTestService(t)
	if _, err := svc.SetRaiseProfile(RaiseProfileInput{Round: "Seed", TargetAmountCents: 1}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("missing use of funds: err = %v", err)
	}
	if _, err := svc.SetRaiseProfile(RaiseProfileInput{Round: "Seed", TargetAmountCents: -1, UseOfFunds: []string{"engineering"}}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("negative target: err = %v", err)
	}

	profile, err := svc.SetRaiseProfile(RaiseProfileInput{
		Round:             "Seed",
		Instrument:        "SAFE",
		TargetAmountCents: 150_000_000,
		MinTicketCents:    2_500_000,
		MaxTicketCents:    25_000_000,
		UseOfFunds:        []string{"engineering", "go-to-market"},
		Traction:          []string{"two signed design partners"},
		Actor:             "Ilya Novak",
	})
	if err != nil {
		t.Fatalf("set raise: %v", err)
	}
	if !profile.Configured || profile.Currency != "USD" {
		t.Fatalf("profile = %+v", profile)
	}
	stored, configured, err := svc.RaiseProfile()
	if err != nil || !configured || stored.Round != "Seed" {
		t.Fatalf("stored raise = %+v configured=%t err=%v", stored, configured, err)
	}

	investor := seedEvidencedOrg(t, svc, "Kestrel Ventures", CategoryInvestor, 65)
	proposal, err := svc.GenerateProposal(ProposalInput{OpportunityID: investor.ID})
	if err != nil {
		t.Fatalf("generate proposal: %v", err)
	}
	if !strings.Contains(proposal.Markdown, "Current raise: Seed of USD 1500000") {
		t.Fatalf("investor proposal omits the raise facts:\n%s", proposal.Markdown)
	}
	if !strings.Contains(proposal.Markdown, "SAFE") || !strings.Contains(proposal.Markdown, "engineering") {
		t.Fatal("investor proposal omits instrument or use of funds")
	}
}

func TestCampaignPlanningCreatesPendingDraftsAndSkipsSuppressed(t *testing.T) {
	svc, _, _ := newTestService(t)
	acme, _ := seedOrg(t, svc, "Acme AI", "dana@acme.example")
	_, betaContact := seedOrg(t, svc, "Beta Labs", "sam@beta.example")
	if _, err := svc.AddSuppression(betaContact.Email, "email", "asked us not to write again", "tester"); err != nil {
		t.Fatalf("suppress: %v", err)
	}

	if _, err := svc.CreateCampaign(CampaignInput{Name: "", SenderName: "Ilya"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("campaign without a name: err = %v", err)
	}
	campaign, err := svc.CreateCampaign(CampaignInput{
		Name:               "Infrastructure partners — Q4",
		Category:           CategoryTechnologyPartnership,
		Approach:           ApproachPartnership,
		Tone:               ToneDirect,
		SenderName:         "Ilya Novak",
		SenderRole:         "Founder",
		SenderOrganization: "Omnibot Buddy",
		MaxPerPlan:         5,
		Actor:              "Ilya Novak",
	})
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	if campaign.Status != CampaignDraft {
		t.Fatalf("status = %s, want DRAFT", campaign.Status)
	}

	plan, err := svc.PlanCampaign(context.Background(), campaign.ID, 0, "Ilya Novak")
	if err != nil {
		t.Fatalf("plan campaign: %v", err)
	}
	if len(plan.Created) != 1 {
		t.Fatalf("created = %+v, want one draft for Acme", plan.Created)
	}
	created := plan.Created[0]
	if created.Status != DraftPending || !created.RequiresHuman {
		t.Fatalf("campaign draft = %s requires_human=%t, want PENDING_APPROVAL", created.Status, created.RequiresHuman)
	}
	if created.Approach != ApproachPartnership || created.Tone != ToneDirect {
		t.Fatalf("campaign draft approach/tone = %s/%s", created.Approach, created.Tone)
	}
	if !strings.Contains(strings.ToLower(created.Body), "unsubscribe") {
		t.Fatal("campaign draft has no unsubscribe instruction")
	}
	if len(plan.Skipped) != 1 || !strings.Contains(plan.Skipped[0].Reason, "do-not-contact") {
		t.Fatalf("skipped = %+v, want the suppressed Beta contact", plan.Skipped)
	}
	if plan.Campaign.Status != CampaignPlanned || len(plan.Campaign.DraftIDs) != 1 {
		t.Fatalf("campaign after planning = %+v", plan.Campaign)
	}
	if plan.Created[0].OpportunityID != acme.ID {
		t.Fatalf("draft written for %s, want %s", plan.Created[0].OpportunityID, acme.ID)
	}

	// Planning again must not produce a second draft for the same contact.
	second, err := svc.PlanCampaign(context.Background(), campaign.ID, 0, "Ilya Novak")
	if err != nil {
		t.Fatalf("plan again: %v", err)
	}
	if len(second.Created) != 0 {
		t.Fatalf("second plan created %d draft(s); duplicate protection failed", len(second.Created))
	}
	reasons := strings.Join(func() []string {
		out := make([]string, 0, len(second.Skipped))
		for _, skip := range second.Skipped {
			out = append(out, skip.Reason)
		}
		return out
	}(), " | ")
	if !strings.Contains(reasons, "already awaiting approval") && !strings.Contains(reasons, "already drafted") {
		t.Fatalf("second plan reasons = %s", reasons)
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: created.ID, Provider: "testmail"}); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("unapproved campaign draft send: err = %v, want ErrApprovalRequired", err)
	}
}

func TestBusinessLayerStoresEncryptedAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partnership.enc.json")
	key := bytes.Repeat([]byte{7}, 32)
	store, err := NewEncryptedStore(path, key)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	clock := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	svc := NewService(WithStore(store), WithClock(func() time.Time { return clock }))
	opportunity, _ := seedOrg(t, svc, "Acme AI", "dana@acme.example")
	if _, err := svc.SetThesis(ThesisInput{Name: "confidential mandate", Sectors: []string{"inference"}}); err != nil {
		t.Fatalf("set thesis: %v", err)
	}
	if _, err := svc.SetDeal(DealInput{OpportunityID: opportunity.ID, ValueCents: 900_000, NextAction: "confidential next action"}); err != nil {
		t.Fatalf("set deal: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	for _, secret := range []string{"confidential mandate", "confidential next action", "dana@acme.example"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("plaintext %q found in the encrypted store", secret)
		}
	}

	reopened, err := NewEncryptedStore(path, key)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	next := NewService(WithStore(reopened), WithClock(func() time.Time { return clock }))
	thesis, configured, err := next.Thesis()
	if err != nil || !configured {
		t.Fatalf("thesis after reopen: %+v configured=%t err=%v", thesis, configured, err)
	}
	if thesis.Name != "confidential mandate" || len(thesis.Sectors) != 1 {
		t.Fatalf("thesis after reopen = %+v", thesis)
	}
	deals, err := next.Deals()
	if err != nil || len(deals) != 1 || deals[0].NextAction != "confidential next action" {
		t.Fatalf("deals after reopen = %+v err=%v", deals, err)
	}
}
