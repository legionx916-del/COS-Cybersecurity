package partnership

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// defaultReplyWindow is how long a sent message is treated as awaiting a reply
// before the module suggests a follow-up.
const defaultReplyWindow = 7 * 24 * time.Hour

// SetThesis stores the operator's mandate. Matching never runs without one.
func (s *Service) SetThesis(in ThesisInput) (Thesis, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Thesis{}, fmt.Errorf("%w: thesis name is required", ErrInvalidRequest)
	}
	weights := in.Weights
	if weights == (MatchWeights{}) {
		weights = DefaultMatchWeights()
	}
	if err := weights.validate(); err != nil {
		return Thesis{}, err
	}
	if in.MinCompatibility < 0 || in.MinCompatibility > 100 {
		return Thesis{}, fmt.Errorf("%w: min_compatibility must be between 0 and 100", ErrInvalidRequest)
	}
	thesis := Thesis{
		ID:               s.thesisID(),
		Name:             truncate(name, 120),
		Sectors:          sanitizeList(in.Sectors, 10, 80),
		Capabilities:     sanitizeList(in.Capabilities, 10, 80),
		MinCompatibility: in.MinCompatibility,
		RequireEvidence:  in.RequireEvidence,
		Weights:          weights,
		UpdatedBy:        truncate(firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), 120),
		UpdatedAt:        s.now(),
	}
	err := s.store.Update(func(st *state) error {
		st.Thesis = &thesis
		appendAudit(st, thesis.UpdatedAt, thesis.UpdatedBy, "thesis.updated", thesis.ID,
			fmt.Sprintf("%s (%d sector(s), %d capability(ies), weights %d/%d/%d/%d)",
				thesis.Name, len(thesis.Sectors), len(thesis.Capabilities),
				weights.Sector, weights.Capability, weights.Compatibility, weights.Evidence))
		return nil
	})
	if err != nil {
		return Thesis{}, err
	}
	return thesis, nil
}

func (s *Service) thesisID() string {
	snapshot, err := s.store.Snapshot()
	if err == nil && snapshot.Thesis != nil && snapshot.Thesis.ID != "" {
		return snapshot.Thesis.ID
	}
	return newID("ths")
}

// Thesis returns the stored mandate and whether one exists.
func (s *Service) Thesis() (Thesis, bool, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Thesis{}, false, err
	}
	if snapshot.Thesis == nil {
		return Thesis{}, false, nil
	}
	return *snapshot.Thesis, true, nil
}

// Match scores every open opportunity against the thesis. The score is
// arithmetic over recorded fields; a candidate with nothing recorded scores
// low and carries a gap saying so.
func (s *Service) Match(in MatchInput) (MatchReport, error) {
	var thesis Thesis
	if in.Thesis != nil {
		stored, err := s.SetThesis(*in.Thesis)
		if err != nil {
			return MatchReport{}, err
		}
		thesis.Name = stored.Name
		thesis.Sectors = stored.Sectors
		thesis.Capabilities = stored.Capabilities
		thesis.MinCompatibility = stored.MinCompatibility
		thesis.RequireEvidence = stored.RequireEvidence
		thesis.Weights = stored.Weights
		thesis.UpdatedAt = stored.UpdatedAt
		thesis.ID = stored.ID
	} else {
		snapshot, err := s.store.Snapshot()
		if err != nil {
			return MatchReport{}, err
		}
		if snapshot.Thesis == nil {
			return MatchReport{}, fmt.Errorf("%w: save a thesis before matching", ErrInsufficientData)
		}
		thesis = *snapshot.Thesis
	}
	if thesis.Weights == (MatchWeights{}) {
		thesis.Weights = DefaultMatchWeights()
	}

	snapshot, err := s.store.Snapshot()
	if err != nil {
		return MatchReport{}, err
	}
	deals := map[string]Deal{}
	for _, deal := range snapshot.Deals {
		deals[deal.OpportunityID] = deal
	}

	report := MatchReport{Thesis: thesis, Weights: thesis.Weights, CheckedAt: s.now()}
	report.Matches = []Match{}
	report.Excluded = []MatchExclusion{}
	if len(thesis.Sectors) == 0 {
		report.Warnings = append(report.Warnings, "the thesis names no sectors, so the sector weight was left out of the denominator")
	}
	if len(thesis.Capabilities) == 0 {
		report.Warnings = append(report.Warnings, "the thesis names no capabilities, so the capability weight was left out of the denominator")
	}

	category := Category(strings.TrimSpace(string(in.Category)))
	limit := in.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	for _, opportunity := range snapshot.Opportunities {
		if !in.IncludeClosed && (opportunity.Stage == StageDeclined || opportunity.Stage == StageArchived) {
			report.Excluded = append(report.Excluded, MatchExclusion{
				OpportunityID: opportunity.ID,
				Organization:  opportunity.Organization,
				Reason:        "stage " + string(opportunity.Stage) + " is out of the active pipeline",
			})
			continue
		}
		if category != "" && opportunity.Category != category {
			continue
		}
		match, exclusion := scoreOpportunity(opportunity, thesis)
		if exclusion != "" {
			report.Excluded = append(report.Excluded, MatchExclusion{
				OpportunityID: opportunity.ID,
				Organization:  opportunity.Organization,
				Reason:        exclusion,
			})
			continue
		}
		if deal, ok := deals[opportunity.ID]; ok {
			match.NextAction = deal.NextAction
		}
		report.Matches = append(report.Matches, match)
	}

	sort.SliceStable(report.Matches, func(i, j int) bool {
		if report.Matches[i].Score != report.Matches[j].Score {
			return report.Matches[i].Score > report.Matches[j].Score
		}
		if report.Matches[i].EvidenceCount != report.Matches[j].EvidenceCount {
			return report.Matches[i].EvidenceCount > report.Matches[j].EvidenceCount
		}
		return report.Matches[i].Organization < report.Matches[j].Organization
	})
	if len(report.Matches) > limit {
		report.Matches = report.Matches[:limit]
	}
	return report, nil
}

func scoreOpportunity(opportunity Opportunity, thesis Thesis) (Match, string) {
	if thesis.RequireEvidence && len(opportunity.Evidence) == 0 {
		return Match{}, "no cited evidence was recorded and the thesis requires evidence"
	}
	if thesis.MinCompatibility > 0 && opportunity.Compatibility < thesis.MinCompatibility {
		return Match{}, fmt.Sprintf("recorded compatibility %d is below the thesis minimum %d", opportunity.Compatibility, thesis.MinCompatibility)
	}

	match := Match{
		OpportunityID: opportunity.ID,
		Organization:  opportunity.Organization,
		Category:      opportunity.Category,
		Stage:         opportunity.Stage,
		Compatibility: opportunity.Compatibility,
		EvidenceCount: len(opportunity.Evidence),
		Contacts:      len(opportunity.Contacts),
	}
	for _, contact := range opportunity.Contacts {
		if strings.TrimSpace(contact.Email) != "" {
			match.Contactable++
		}
	}

	text := matchText(opportunity)
	weights := thesis.Weights
	possible := 0.0
	earned := 0.0

	if len(thesis.Sectors) > 0 {
		possible += float64(weights.Sector)
		matched := matchingTerms(thesis.Sectors, text)
		if len(matched) > 0 {
			share := float64(len(matched)) / float64(len(thesis.Sectors))
			earned += float64(weights.Sector) * share
			match.Breakdown.Sector = int(math.Round(float64(weights.Sector) * share))
			match.Reasons = append(match.Reasons, "sector match on "+strings.Join(matched, ", "))
		} else {
			match.Gaps = append(match.Gaps, "no recorded sector matches the thesis sectors")
		}
	}
	if len(thesis.Capabilities) > 0 {
		possible += float64(weights.Capability)
		matched := matchingTerms(thesis.Capabilities, text)
		if len(matched) > 0 {
			share := float64(len(matched)) / float64(len(thesis.Capabilities))
			earned += float64(weights.Capability) * share
			match.Breakdown.Capability = int(math.Round(float64(weights.Capability) * share))
			match.Reasons = append(match.Reasons, "capability overlap on "+strings.Join(matched, ", "))
		} else {
			match.Gaps = append(match.Gaps, "no thesis capability appears in the recorded profile")
		}
	}
	possible += float64(weights.Compatibility)
	if opportunity.Compatibility > 0 {
		score := float64(clampScore(opportunity.Compatibility)) / 100
		earned += float64(weights.Compatibility) * score
		match.Breakdown.Compatibility = int(math.Round(float64(weights.Compatibility) * score))
		match.Reasons = append(match.Reasons, fmt.Sprintf("recorded compatibility %d/100", opportunity.Compatibility))
	} else {
		match.Gaps = append(match.Gaps, "compatibility was never scored for this record")
	}
	possible += float64(weights.Evidence)
	if len(opportunity.Evidence) > 0 {
		cited := len(opportunity.Evidence)
		if cited > 3 {
			cited = 3
		}
		share := float64(cited) / 3
		earned += float64(weights.Evidence) * share
		match.Breakdown.Evidence = int(math.Round(float64(weights.Evidence) * share))
		match.Reasons = append(match.Reasons, fmt.Sprintf("%d cited claim(s)", len(opportunity.Evidence)))
	} else {
		match.Gaps = append(match.Gaps, "no cited evidence, so the fit is an unsupported impression")
	}

	if possible == 0 {
		match.Gaps = append(match.Gaps, "the thesis defines no criteria to score against")
		match.Band = "unscored"
		return match, ""
	}
	match.Score = int(math.Round(100 * earned / possible))
	switch {
	case match.Score >= 70:
		match.Band = "strong"
	case match.Score >= 45:
		match.Band = "moderate"
	default:
		match.Band = "weak"
	}
	return match, ""
}

func matchText(opportunity Opportunity) string {
	parts := []string{
		opportunity.Organization,
		opportunity.Industry,
		string(opportunity.Category),
		opportunity.Summary,
		opportunity.Notes,
		opportunity.CommercialValue,
		opportunity.CompatibilityBasis,
	}
	parts = append(parts, opportunity.MutualBenefits...)
	for _, item := range opportunity.Evidence {
		parts = append(parts, item.Claim)
	}
	return strings.ToLower(strings.Join(parts, "\n"))
}

// matchingTerms returns the thesis terms that appear verbatim in the record.
func matchingTerms(terms []string, text string) []string {
	matched := []string{}
	for _, term := range terms {
		term = strings.ToLower(strings.TrimSpace(term))
		if term == "" {
			continue
		}
		if strings.Contains(text, term) {
			matched = append(matched, term)
		}
	}
	return matched
}

// Deals lists the operator's planning records.
func (s *Service) Deals() ([]Deal, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Deal(nil), snapshot.Deals...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// SetDeal writes one planning record. Every number in it is the operator's.
func (s *Service) SetDeal(in DealInput) (Deal, error) {
	opportunityID := strings.TrimSpace(in.OpportunityID)
	if opportunityID == "" {
		return Deal{}, fmt.Errorf("%w: opportunity_id is required", ErrInvalidRequest)
	}
	if in.ValueCents < 0 {
		return Deal{}, fmt.Errorf("%w: value cannot be negative", ErrInvalidRequest)
	}
	if in.RealizedCents < 0 {
		return Deal{}, fmt.Errorf("%w: realized value cannot be negative", ErrInvalidRequest)
	}
	currency, err := normalizeCurrency(in.Currency)
	if err != nil {
		return Deal{}, err
	}
	if in.Probability != nil && (*in.Probability < 0 || *in.Probability > 100) {
		return Deal{}, fmt.Errorf("%w: probability must be between 0 and 100", ErrInvalidRequest)
	}
	deal := Deal{
		OpportunityID: opportunityID,
		ValueCents:    in.ValueCents,
		RealizedCents: in.RealizedCents,
		Currency:      currency,
		Probability:   in.Probability,
		CloseDate:     in.CloseDate,
		Owner:         truncate(strings.TrimSpace(in.Owner), 120),
		NextAction:    truncate(strings.TrimSpace(in.NextAction), 300),
		NextActionDue: in.NextActionDue,
		Notes:         truncate(strings.TrimSpace(in.Notes), 1000),
		UpdatedBy:     truncate(firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), 120),
		UpdatedAt:     s.now(),
	}
	if deal.Probability != nil && deal.NextAction == "" && deal.NextActionDue != nil {
		return Deal{}, fmt.Errorf("%w: a next-action date needs a next action", ErrInvalidRequest)
	}
	err = s.store.Update(func(st *state) error {
		found := false
		for _, opportunity := range st.Opportunities {
			if opportunity.ID == opportunityID {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: opportunity %q", ErrNotFound, opportunityID)
		}
		replaced := false
		for index := range st.Deals {
			if st.Deals[index].OpportunityID == deal.OpportunityID {
				st.Deals[index] = deal
				replaced = true
				break
			}
		}
		if !replaced {
			st.Deals = append(st.Deals, deal)
		}
		appendAudit(st, deal.UpdatedAt, deal.UpdatedBy, "deal.updated", deal.OpportunityID,
			fmt.Sprintf("%s %.2f (realized %.2f), probability %s, next action %q",
				deal.Currency, float64(deal.ValueCents)/100, float64(deal.RealizedCents)/100, probabilityLabel(deal.Probability), deal.NextAction))
		return nil
	})
	if err != nil {
		return Deal{}, err
	}
	return deal, nil
}

func probabilityLabel(probability *int) string {
	if probability == nil {
		return "stage default"
	}
	return fmt.Sprintf("%d%% (operator)", *probability)
}

// DeleteDeal removes one planning record.
func (s *Service) DeleteDeal(opportunityID, actor string) error {
	now := s.now()
	return s.store.Update(func(st *state) error {
		for index := range st.Deals {
			if st.Deals[index].OpportunityID == opportunityID {
				st.Deals = append(st.Deals[:index], st.Deals[index+1:]...)
				appendAudit(st, now, firstNonEmpty(actor, "operator"), "deal.removed", opportunityID, "planning record deleted")
				return nil
			}
		}
		return fmt.Errorf("%w: no planning record for %q", ErrNotFound, opportunityID)
	})
}

// Forecast weights the operator's pipeline values by documented stage
// probabilities and keeps each currency separate.
func (s *Service) Forecast() (Forecast, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Forecast{}, err
	}
	now := s.now()
	report := Forecast{
		AsOf:       now,
		ByStage:    []StageForecast{},
		Currencies: []CurrencyForecast{},
		Assumptions: []string{
			"Deal values, currencies and close dates are entered by the operator; the module estimates none of them.",
			"Probability defaults to the documented stage table unless the operator overrides it for a deal.",
			"Weighted value is value × probability. It is a planning number, not a commitment or a forecast of revenue.",
			"Partnered counts as won, Declined and Archived are excluded from the open pipeline.",
			"Currencies are never added together: mixed pipelines are reported per currency.",
			"Contracted value counts only deals whose opportunity has a signed agreement; realized value is what the operator records as received.",
			"Realized figures are operator inputs, not audited invoices or bank records.",
		},
	}

	stages := map[Stage]*StageForecast{}
	for _, stage := range Stages {
		stages[stage] = &StageForecast{Stage: stage, DefaultProbability: stageProbability(stage), Closed: closedStage(stage)}
	}
	currencies := map[string]*CurrencyForecast{}
	opportunityStage := map[string]Stage{}
	for _, opportunity := range snapshot.Opportunities {
		opportunityStage[opportunity.ID] = opportunity.Stage
	}
	signed := map[string]bool{}
	for _, negotiation := range snapshot.Negotiations {
		if negotiation.Status == NegotiationSigned {
			signed[negotiation.OpportunityID] = true
		}
	}

	for _, deal := range snapshot.Deals {
		stage, ok := opportunityStage[deal.OpportunityID]
		if !ok {
			report.Warnings = append(report.Warnings, "planning record for a missing opportunity was skipped: "+deal.OpportunityID)
			continue
		}
		report.Deals++
		if deal.ValueCents == 0 {
			report.MissingValue++
		}
		if !closedStage(stage) && deal.NextActionDue != nil && !deal.NextActionDue.After(now) {
			report.NextActionsDue++
		}
		probability := stageProbability(stage)
		if deal.Probability != nil {
			probability = *deal.Probability
			stages[stage].OperatorProbability++
		}
		row := stages[stage]
		row.Deals++
		currency := deal.Currency
		if currency == "" {
			currency = "USD"
		}
		bucket, ok := currencies[currency]
		if !ok {
			bucket = &CurrencyForecast{Currency: currency}
			currencies[currency] = bucket
		}
		bucket.Deals++
		bucket.RealizedCents += deal.RealizedCents
		if signed[deal.OpportunityID] {
			report.ContractsSigned++
			bucket.ContractedCents += deal.ValueCents
		}
		if deal.RealizedCents > 0 && deal.ValueCents > 0 && deal.RealizedCents > deal.ValueCents {
			report.Warnings = append(report.Warnings, "realized value exceeds the recorded contract value for "+deal.OpportunityID+"; both figures are operator inputs")
		}

		switch {
		case stage == StagePartnered:
			report.WonDeals++
			bucket.WonValueCents += deal.ValueCents
		case closedStage(stage):
		default:
			report.OpenDeals++
			weighted := int64(math.Round(float64(deal.ValueCents) * float64(probability) / 100))
			row.OpenValueCents += deal.ValueCents
			row.WeightedCents += weighted
			bucket.OpenValueCents += deal.ValueCents
			bucket.WeightedCents += weighted
		}
	}

	for _, stage := range Stages {
		row := stages[stage]
		if row.Deals == 0 && !closedStage(stage) {
			// Keep empty open stages visible so the pipeline shape is obvious.
			report.ByStage = append(report.ByStage, *row)
			continue
		}
		if row.Deals > 0 {
			report.ByStage = append(report.ByStage, *row)
		}
	}
	for _, bucket := range currencies {
		bucket.VarianceCents = bucket.ContractedCents - bucket.RealizedCents
		report.Currencies = append(report.Currencies, *bucket)
	}
	sort.SliceStable(report.Currencies, func(i, j int) bool { return report.Currencies[i].Currency < report.Currencies[j].Currency })
	if len(report.Currencies) == 1 {
		total := report.Currencies[0].WeightedCents
		contracted := report.Currencies[0].ContractedCents
		realized := report.Currencies[0].RealizedCents
		report.WeightedTotalCents = &total
		report.ContractedTotalCents = &contracted
		report.RealizedTotalCents = &realized
		report.Currency = report.Currencies[0].Currency
	}
	if len(report.Currencies) > 1 {
		report.Warnings = append(report.Warnings, "the pipeline holds more than one currency; totals are per currency and no combined total is reported")
	}
	if report.MissingValue > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("%d planning record(s) have no value and contribute nothing to the forecast", report.MissingValue))
	}
	return report, nil
}

// FollowUps returns scheduled actions that are due within the window plus
// sent messages that have been waiting for a reply longer than the documented
// threshold.
func (s *Service) FollowUps(within time.Duration) (FollowUpReport, error) {
	if within < 0 {
		within = 0
	}
	if within == 0 {
		within = 14 * 24 * time.Hour
	}
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return FollowUpReport{}, err
	}
	now := s.now()
	report := FollowUpReport{AsOf: now, WindowHours: int(within.Hours()), Due: []FollowUp{}, AwaitingReply: []FollowUp{}}

	deals := map[string]Deal{}
	for _, deal := range snapshot.Deals {
		deals[deal.OpportunityID] = deal
	}

	lastSent := map[string]Draft{}
	for _, draft := range snapshot.Drafts {
		if draft.Status != DraftSent || draft.SentAt == nil {
			continue
		}
		current, ok := lastSent[draft.OpportunityID]
		if !ok || draft.SentAt.After(*current.SentAt) {
			lastSent[draft.OpportunityID] = draft
		}
	}
	pending := map[string]bool{}
	replied := map[string]bool{}
	for _, draft := range snapshot.Drafts {
		switch draft.Status {
		case DraftPending, DraftApproved:
			pending[draft.OpportunityID] = true
		case DraftReplied, DraftDeclined:
			replied[draft.OpportunityID] = true
		}
	}

	for _, opportunity := range snapshot.Opportunities {
		if opportunity.Stage == StageArchived || opportunity.Stage == StageDeclined {
			continue
		}
		deal, hasDeal := deals[opportunity.ID]
		if hasDeal && strings.TrimSpace(deal.NextAction) != "" {
			due := deal.NextActionDue
			if due == nil || !due.After(now.Add(within)) {
				updatedAt := deal.UpdatedAt
				entry := FollowUp{
					OpportunityID:  opportunity.ID,
					Organization:   opportunity.Organization,
					Stage:          opportunity.Stage,
					Owner:          deal.Owner,
					Action:         deal.NextAction,
					Due:            due,
					LastOutreachAt: &updatedAt,
				}
				if sent, ok := lastSent[opportunity.ID]; ok {
					entry.LastEmail = sent.RecipientEmail
					entry.LastOutreachAt = sent.SentAt
					entry.LastDraftStatus = sent.Status
				}
				if due != nil && due.Before(now) {
					entry.Overdue = true
					entry.DaysOverdue = int(now.Sub(*due).Hours() / 24)
					report.Overdue++
				}
				report.Due = append(report.Due, entry)
			}
			continue
		}
		sent, ok := lastSent[opportunity.ID]
		if !ok || replied[opportunity.ID] || pending[opportunity.ID] {
			continue
		}
		if opportunity.Stage != StageContacted && opportunity.Stage != StageEngaged {
			continue
		}
		if now.Sub(*sent.SentAt) < defaultReplyWindow {
			continue
		}
		report.AwaitingReply = append(report.AwaitingReply, FollowUp{
			OpportunityID:   opportunity.ID,
			Organization:    opportunity.Organization,
			Stage:           opportunity.Stage,
			Action:          "no reply recorded since the last message; decide whether to follow up or close the loop",
			LastEmail:       sent.RecipientEmail,
			LastOutreachAt:  sent.SentAt,
			LastDraftStatus: sent.Status,
			DaysWaiting:     int(now.Sub(*sent.SentAt).Hours() / 24),
		})
	}

	sort.SliceStable(report.Due, func(i, j int) bool {
		left, right := report.Due[i].Due, report.Due[j].Due
		if left == nil {
			return false
		}
		if right == nil {
			return true
		}
		return left.Before(*right)
	})
	sort.SliceStable(report.AwaitingReply, func(i, j int) bool {
		left, right := report.AwaitingReply[i].LastOutreachAt, report.AwaitingReply[j].LastOutreachAt
		if left == nil || right == nil {
			return false
		}
		return left.Before(*right)
	})
	return report, nil
}

// Proposals lists generated proposals, newest first.
func (s *Service) Proposals() ([]Proposal, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Proposal(nil), snapshot.Proposals...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// GenerateProposal builds a proposal from recorded facts and the operator's
// brief. It refuses when the record holds neither cited evidence nor a
// documented overlap, because a proposal without either would be invention.
func (s *Service) GenerateProposal(in ProposalInput) (Proposal, error) {
	opportunityID := strings.TrimSpace(in.OpportunityID)
	if opportunityID == "" {
		return Proposal{}, fmt.Errorf("%w: opportunity_id is required", ErrInvalidRequest)
	}
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Proposal{}, err
	}
	var opportunity Opportunity
	found := false
	for _, candidate := range snapshot.Opportunities {
		if candidate.ID == opportunityID {
			opportunity = cloneOpportunity(candidate)
			found = true
			break
		}
	}
	if !found {
		return Proposal{}, fmt.Errorf("%w: opportunity %q", ErrNotFound, opportunityID)
	}
	if len(opportunity.Evidence) == 0 && len(opportunity.MutualBenefits) == 0 {
		return Proposal{}, fmt.Errorf("%w: record at least one cited claim or documented mutual benefit before generating a proposal for %s", ErrInsufficientData, opportunity.Organization)
	}

	now := s.now()
	actor := truncate(firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), 120)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Collaboration proposal — " + opportunity.Organization
	}
	version := 1
	for _, existing := range snapshot.Proposals {
		if existing.OpportunityID == opportunityID && existing.Version >= version {
			version = existing.Version + 1
		}
	}

	assumptions := []string{
		"This proposal is built only from the recorded evidence and the operator's own brief.",
		"No partnership, funding, customer or revenue commitment exists until both sides sign an agreement.",
		"Mutual benefits are ISI's assessment, not established facts.",
	}
	sections := []ProposalSection{}
	if summary := firstNonEmpty(opportunity.Summary, opportunity.Notes); summary != "" {
		sections = append(sections, ProposalSection{Heading: "Summary", Body: summary})
	}
	if len(opportunity.Evidence) > 0 {
		var lines []string
		for _, item := range opportunity.Evidence {
			lines = append(lines, "- "+item.Claim+" ("+item.Source+")")
		}
		sections = append(sections, ProposalSection{Heading: "What we have verified about " + opportunity.Organization, Body: strings.Join(lines, "\n")})
	}
	collaboration := []string{}
	if len(opportunity.MutualBenefits) > 0 {
		collaboration = append(collaboration, "Where the two organizations could overlap (assessment, not fact):")
		for _, benefit := range opportunity.MutualBenefits {
			collaboration = append(collaboration, "- "+benefit)
		}
	}
	if len(in.Objectives) > 0 {
		collaboration = append(collaboration, "", "Objectives ISI would bring to the partnership:")
		for _, objective := range sanitizeList(in.Objectives, 8, 300) {
			collaboration = append(collaboration, "- "+objective)
		}
	}
	if len(in.Scope) > 0 {
		collaboration = append(collaboration, "", "Proposed scope:")
		for _, item := range sanitizeList(in.Scope, 10, 300) {
			collaboration = append(collaboration, "- "+item)
		}
	}
	if len(collaboration) > 0 {
		sections = append(sections, ProposalSection{Heading: "Proposed collaboration", Body: strings.Join(collaboration, "\n")})
	}
	commercial := []string{}
	if opportunity.CommercialValue != "" {
		commercial = append(commercial, opportunity.CommercialValue)
	}
	if snapshot.Raise != nil && snapshot.Raise.Configured && opportunity.Category == CategoryInvestor {
		commercial = append(commercial, raiseFacts(*snapshot.Raise)...)
	}
	if len(commercial) > 0 {
		sections = append(sections, ProposalSection{Heading: "Commercial framing", Body: strings.Join(commercial, "\n")})
	}
	next := []string{}
	if strings.TrimSpace(in.Timeline) != "" {
		next = append(next, "Timeline: "+truncate(strings.TrimSpace(in.Timeline), 600))
	}
	for _, step := range sanitizeList(in.NextSteps, 8, 300) {
		next = append(next, "- "+step)
	}
	if len(next) == 0 {
		next = append(next, "- Review this proposal and confirm who would own the relationship on each side.")
		next = append(next, "- Hold a scoping conversation before either side commits resources.")
	}
	sections = append(sections, ProposalSection{Heading: "Next steps", Body: strings.Join(next, "\n")})
	sections = append(sections, ProposalSection{Heading: "Assumptions and limits", Body: "- " + strings.Join(assumptions, "\n- ")})

	proposal := Proposal{
		ID:            newID("prp"),
		OpportunityID: opportunity.ID,
		Organization:  opportunity.Organization,
		Title:         truncate(title, 200),
		Sections:      sections,
		Evidence:      append([]Evidence(nil), opportunity.Evidence...),
		Assumptions:   assumptions,
		Version:       version,
		GeneratedBy:   "recorded-facts",
		CreatedBy:     actor,
		CreatedAt:     now,
	}
	proposal.Markdown = renderProposalMarkdown(proposal)

	err = s.store.Update(func(st *state) error {
		st.Proposals = append(st.Proposals, proposal)
		appendAudit(st, now, actor, "proposal.generated", proposal.ID,
			fmt.Sprintf("%s v%d for %s from %d cited claim(s)", proposal.Title, proposal.Version, opportunity.Organization, len(opportunity.Evidence)))
		return nil
	})
	if err != nil {
		return Proposal{}, err
	}
	return proposal, nil
}

func renderProposalMarkdown(proposal Proposal) string {
	var builder strings.Builder
	builder.WriteString("# " + proposal.Title + "\n\n")
	builder.WriteString("Prepared for " + proposal.Organization + " · version " + fmt.Sprintf("%d", proposal.Version) + "\n")
	for _, section := range proposal.Sections {
		builder.WriteString("\n## " + section.Heading + "\n\n" + section.Body + "\n")
	}
	return builder.String()
}

// raiseFacts renders the operator's fundraising details as text.
func raiseFacts(profile RaiseProfile) []string {
	lines := []string{fmt.Sprintf("Current raise: %s of %s %s%s.", profile.Round, profile.Currency, formatAmount(profile.TargetAmountCents), instrumentSuffix(profile.Instrument))}
	if profile.MinTicketCents > 0 || profile.MaxTicketCents > 0 {
		lines = append(lines, fmt.Sprintf("Target ticket range: %s–%s %s.", formatAmount(profile.MinTicketCents), formatAmount(profile.MaxTicketCents), profile.Currency))
	}
	if len(profile.UseOfFunds) > 0 {
		lines = append(lines, "Planned use of funds: "+strings.Join(profile.UseOfFunds, "; ")+".")
	}
	if len(profile.Traction) > 0 {
		lines = append(lines, "Traction as reported by the operator: "+strings.Join(profile.Traction, "; ")+".")
	}
	return lines
}

func instrumentSuffix(instrument string) string {
	instrument = strings.TrimSpace(instrument)
	if instrument == "" {
		return ""
	}
	return " (" + instrument + ")"
}

func formatAmount(cents int64) string {
	if cents%100 == 0 {
		return fmt.Sprintf("%d", cents/100)
	}
	return fmt.Sprintf("%.2f", float64(cents)/100)
}

// RaiseProfile returns the stored fundraising profile and whether one exists.
func (s *Service) RaiseProfile() (RaiseProfile, bool, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return RaiseProfile{}, false, err
	}
	if snapshot.Raise == nil {
		return RaiseProfile{}, false, nil
	}
	return *snapshot.Raise, true, nil
}

// SetRaiseProfile stores the operator's fundraising details.
func (s *Service) SetRaiseProfile(in RaiseProfileInput) (RaiseProfile, error) {
	round := strings.TrimSpace(in.Round)
	if round == "" {
		return RaiseProfile{}, fmt.Errorf("%w: round name is required (for example Seed or Series A)", ErrInvalidRequest)
	}
	if in.TargetAmountCents <= 0 {
		return RaiseProfile{}, fmt.Errorf("%w: target_amount_cents must be greater than zero", ErrInvalidRequest)
	}
	currency, err := normalizeCurrency(in.Currency)
	if err != nil {
		return RaiseProfile{}, err
	}
	if in.MinTicketCents < 0 || in.MaxTicketCents < 0 {
		return RaiseProfile{}, fmt.Errorf("%w: ticket sizes cannot be negative", ErrInvalidRequest)
	}
	if in.MaxTicketCents > 0 && in.MinTicketCents > in.MaxTicketCents {
		return RaiseProfile{}, fmt.Errorf("%w: min_ticket_cents cannot exceed max_ticket_cents", ErrInvalidRequest)
	}
	useOfFunds := sanitizeList(in.UseOfFunds, 8, 200)
	if len(useOfFunds) == 0 {
		return RaiseProfile{}, fmt.Errorf("%w: list at least one use of funds so investor material is specific", ErrInvalidRequest)
	}
	profile := RaiseProfile{
		Round:             truncate(round, 80),
		Instrument:        truncate(strings.TrimSpace(in.Instrument), 80),
		TargetAmountCents: in.TargetAmountCents,
		Currency:          currency,
		MinTicketCents:    in.MinTicketCents,
		MaxTicketCents:    in.MaxTicketCents,
		UseOfFunds:        useOfFunds,
		Traction:          sanitizeList(in.Traction, 8, 200),
		Configured:        true,
		UpdatedBy:         truncate(firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), 120),
		UpdatedAt:         s.now(),
	}
	err = s.store.Update(func(st *state) error {
		st.Raise = &profile
		appendAudit(st, profile.UpdatedAt, profile.UpdatedBy, "raise.updated", profile.Round,
			fmt.Sprintf("%s %s, %d use-of-funds item(s)", profile.Currency, formatAmount(profile.TargetAmountCents), len(profile.UseOfFunds)))
		return nil
	})
	if err != nil {
		return RaiseProfile{}, err
	}
	return profile, nil
}

// Campaigns lists campaigns, newest first.
func (s *Service) Campaigns() ([]Campaign, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Campaign(nil), snapshot.Campaigns...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// CreateCampaign stores a reusable campaign definition.
func (s *Service) CreateCampaign(in CampaignInput) (Campaign, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Campaign{}, fmt.Errorf("%w: campaign name is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(in.SenderName) == "" {
		return Campaign{}, fmt.Errorf("%w: sender_name is required so every message has a signature", ErrInvalidRequest)
	}
	category := in.Category
	if category != "" && !category.Valid() {
		return Campaign{}, fmt.Errorf("%w: unknown category %q", ErrInvalidRequest, category)
	}
	stage := in.Stage
	if stage != "" && !stage.Valid() {
		return Campaign{}, fmt.Errorf("%w: unknown stage %q", ErrInvalidRequest, stage)
	}
	approach := in.Approach
	if approach == "" {
		approach = ApproachIntroduction
	}
	if !approach.Valid() {
		return Campaign{}, fmt.Errorf("%w: unknown approach %q", ErrInvalidRequest, approach)
	}
	tone := in.Tone
	if tone == "" {
		tone = ToneProfessional
	}
	if !tone.Valid() {
		return Campaign{}, fmt.Errorf("%w: unknown tone %q", ErrInvalidRequest, tone)
	}
	maxPerPlan := in.MaxPerPlan
	if maxPerPlan <= 0 {
		maxPerPlan = 5
	}
	if maxPerPlan > 25 {
		return Campaign{}, fmt.Errorf("%w: at most 25 messages can be planned per run", ErrInvalidRequest)
	}
	now := s.now()
	campaign := Campaign{
		ID:                 newID("cmp"),
		Name:               truncate(name, 160),
		Category:           category,
		Stage:              stage,
		Approach:           approach,
		Tone:               tone,
		SenderName:         truncate(strings.TrimSpace(in.SenderName), 120),
		SenderRole:         truncate(strings.TrimSpace(in.SenderRole), 120),
		SenderOrganization: truncate(strings.TrimSpace(in.SenderOrganization), 160),
		MaxPerPlan:         maxPerPlan,
		Status:             CampaignDraft,
		Notes:              truncate(strings.TrimSpace(in.Notes), 1000),
		CreatedBy:          truncate(firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), 120),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	err := s.store.Update(func(st *state) error {
		st.Campaigns = append(st.Campaigns, campaign)
		appendAudit(st, now, campaign.CreatedBy, "campaign.created", campaign.ID,
			fmt.Sprintf("%s (%s/%s, max %d per run)", campaign.Name, campaign.Approach, campaign.Tone, campaign.MaxPerPlan))
		return nil
	})
	if err != nil {
		return Campaign{}, err
	}
	return campaign, nil
}

// PlanCampaign renders one draft per eligible contact and stops there: each
// draft still needs its own named approval before it can be sent.
func (s *Service) PlanCampaign(ctx context.Context, id string, limit int, actor string) (CampaignPlan, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return CampaignPlan{}, err
	}
	var campaign Campaign
	found := false
	for _, candidate := range snapshot.Campaigns {
		if candidate.ID == id {
			campaign = candidate
			found = true
			break
		}
	}
	if !found {
		return CampaignPlan{}, fmt.Errorf("%w: campaign %q", ErrNotFound, id)
	}
	if campaign.Status == CampaignCanceled {
		return CampaignPlan{}, fmt.Errorf("%w: campaign is canceled", ErrInvalidRequest)
	}
	max := campaign.MaxPerPlan
	if max <= 0 {
		max = 5
	}
	if limit > 0 && limit < max {
		max = limit
	}

	plan := CampaignPlan{Campaign: campaign, Created: []Draft{}, Skipped: []CampaignSkip{}}
	alreadyDrafted := map[string]bool{}
	for _, draft := range snapshot.Drafts {
		switch draft.Status {
		case DraftPending, DraftApproved:
			alreadyDrafted[draft.ContactID] = true
		}
	}
	taken := map[string]bool{}
	for _, draftID := range campaign.DraftIDs {
		taken[draftID] = true
	}

	opportunities := append([]Opportunity(nil), snapshot.Opportunities...)
	sort.SliceStable(opportunities, func(i, j int) bool { return opportunities[i].CreatedAt.Before(opportunities[j].CreatedAt) })

	for _, opportunity := range opportunities {
		if len(plan.Created) >= max {
			break
		}
		if campaign.Category != "" && opportunity.Category != campaign.Category {
			continue
		}
		if campaign.Stage != "" && opportunity.Stage != campaign.Stage {
			continue
		}
		if opportunity.Stage == StageDeclined || opportunity.Stage == StageArchived {
			continue
		}
		for _, contact := range opportunity.Contacts {
			if len(plan.Created) >= max {
				break
			}
			email := normalizeEmail(contact.Email)
			if email == "" {
				continue
			}
			plan.Attempted++
			reason := ""
			switch {
			case suppressedBy(snapshot, email, opportunity.Website):
				reason = "recipient is on the do-not-contact list"
			case alreadyDrafted[contact.ID]:
				reason = "a draft for this contact is already awaiting approval"
			case taken[contact.ID]:
				reason = "this campaign already drafted this contact"
			}
			if reason != "" {
				plan.Skipped = append(plan.Skipped, CampaignSkip{
					OpportunityID: opportunity.ID,
					Organization:  opportunity.Organization,
					ContactID:     contact.ID,
					Email:         email,
					Reason:        reason,
				})
				continue
			}
			draft, err := s.CreateDraft(ctx, DraftInput{
				OpportunityID:      opportunity.ID,
				ContactID:          contact.ID,
				Approach:           campaign.Approach,
				Tone:               campaign.Tone,
				SenderName:         campaign.SenderName,
				SenderRole:         campaign.SenderRole,
				SenderOrganization: campaign.SenderOrganization,
				Context:            campaign.Notes,
			})
			if err != nil {
				plan.Skipped = append(plan.Skipped, CampaignSkip{
					OpportunityID: opportunity.ID,
					Organization:  opportunity.Organization,
					ContactID:     contact.ID,
					Email:         email,
					Reason:        RedactText(err.Error()),
				})
				continue
			}
			plan.Created = append(plan.Created, draft)
			alreadyDrafted[contact.ID] = true
			taken[contact.ID] = true
		}
	}

	now := s.now()
	updated := campaign
	updated.UpdatedAt = now
	if len(plan.Created) > 0 {
		updated.Status = CampaignPlanned
	}
	for _, draft := range plan.Created {
		updated.DraftIDs = append(updated.DraftIDs, draft.ID)
	}
	plan.Campaign = updated
	plan.Warnings = append(plan.Warnings, "Every planned draft is in PENDING_APPROVAL: a named person must approve each one before it can be sent.")

	err = s.store.Update(func(st *state) error {
		for index := range st.Campaigns {
			if st.Campaigns[index].ID != updated.ID {
				continue
			}
			st.Campaigns[index] = updated
			appendAudit(st, now, firstNonEmpty(actor, "operator"), "campaign.planned", updated.ID,
				fmt.Sprintf("%d draft(s) created, %d skipped", len(plan.Created), len(plan.Skipped)))
			return nil
		}
		return fmt.Errorf("%w: campaign %q disappeared while planning", ErrNotFound, updated.ID)
	})
	if err != nil {
		return CampaignPlan{}, err
	}
	return plan, nil
}

// MatchInput selects the thesis and optional filters for a matching run.
type MatchInput struct {
	Thesis        *ThesisInput `json:"thesis,omitempty"`
	Category      Category     `json:"category,omitempty"`
	Limit         int          `json:"limit,omitempty"`
	IncludeClosed bool         `json:"include_closed,omitempty"`
}
