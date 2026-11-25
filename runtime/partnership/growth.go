package partnership

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Negotiations and agreements
// ---------------------------------------------------------------------------

// NegotiationStatus is where a commercial conversation stands. Nothing moves
// here automatically except the pipeline stage when an agreement is recorded as
// signed, and that is an explicit operator action.
type NegotiationStatus string

const (
	NegotiationPreparing  NegotiationStatus = "PREPARING"
	NegotiationDiscussion NegotiationStatus = "IN_DISCUSSION"
	NegotiationTerms      NegotiationStatus = "TERMS_PROPOSED"
	NegotiationSigned     NegotiationStatus = "AGREEMENT_SIGNED"
	NegotiationStalled    NegotiationStatus = "STALLED"
	NegotiationAbandoned  NegotiationStatus = "ABANDONED"
)

// NegotiationStatuses lists every supported state.
var NegotiationStatuses = []NegotiationStatus{
	NegotiationPreparing,
	NegotiationDiscussion,
	NegotiationTerms,
	NegotiationSigned,
	NegotiationStalled,
	NegotiationAbandoned,
}

// Valid reports whether s is a documented negotiation status.
func (s NegotiationStatus) Valid() bool {
	for _, known := range NegotiationStatuses {
		if s == known {
			return true
		}
	}
	return false
}

// Negotiation is the operator's record of terms discussed and, once signed, the
// agreement reference. The module never infers that an agreement exists.
type Negotiation struct {
	ID               string            `json:"id"`
	OpportunityID    string            `json:"opportunity_id"`
	Organization     string            `json:"organization"`
	Status           NegotiationStatus `json:"status"`
	Terms            []string          `json:"terms,omitempty"`
	CounterpartyName string            `json:"counterparty_name,omitempty"`
	CounterpartyRole string            `json:"counterparty_role,omitempty"`
	AgreementRef     string            `json:"agreement_ref,omitempty"`
	SignedAt         *time.Time        `json:"signed_at,omitempty"`
	Notes            string            `json:"notes,omitempty"`
	UpdatedBy        string            `json:"updated_by,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// NegotiationInput replaces the negotiation record for one opportunity.
type NegotiationInput struct {
	OpportunityID    string            `json:"opportunity_id"`
	Status           NegotiationStatus `json:"status"`
	Terms            []string          `json:"terms,omitempty"`
	CounterpartyName string            `json:"counterparty_name,omitempty"`
	CounterpartyRole string            `json:"counterparty_role,omitempty"`
	AgreementRef     string            `json:"agreement_ref,omitempty"`
	SignedAt         *time.Time        `json:"signed_at,omitempty"`
	Notes            string            `json:"notes,omitempty"`
	Actor            string            `json:"actor,omitempty"`
}

// RecordNegotiation writes the negotiation state for one opportunity. A signed
// agreement requires a reference and at least one recorded term: an empty
// "signed" record would be a claim the operator did not make.
func (s *Service) RecordNegotiation(in NegotiationInput) (Negotiation, error) {
	opportunityID := strings.TrimSpace(in.OpportunityID)
	if opportunityID == "" {
		return Negotiation{}, fmt.Errorf("%w: opportunity_id is required", ErrInvalidRequest)
	}
	status := in.Status
	if status == "" {
		status = NegotiationPreparing
	}
	if !status.Valid() {
		return Negotiation{}, fmt.Errorf("%w: unknown negotiation status %q", ErrInvalidRequest, status)
	}
	terms := sanitizeList(in.Terms, 12, 300)
	agreementRef := truncate(strings.TrimSpace(in.AgreementRef), 300)
	var signedAt *time.Time
	if status == NegotiationSigned {
		if len(terms) == 0 {
			return Negotiation{}, fmt.Errorf("%w: record at least one agreed term before marking an agreement signed", ErrInvalidRequest)
		}
		if agreementRef == "" {
			return Negotiation{}, fmt.Errorf("%w: an agreement reference is required when marking an agreement signed", ErrInvalidRequest)
		}
		when := s.now()
		if in.SignedAt != nil {
			when = *in.SignedAt
		}
		signedAt = &when
	}

	now := s.now()
	actor := truncate(firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), 120)
	var saved Negotiation
	err := s.store.Update(func(st *state) error {
		var opportunity *Opportunity
		for index := range st.Opportunities {
			if st.Opportunities[index].ID == opportunityID {
				opportunity = &st.Opportunities[index]
				break
			}
		}
		if opportunity == nil {
			return fmt.Errorf("%w: opportunity %q", ErrNotFound, opportunityID)
		}
		record := Negotiation{
			OpportunityID:    opportunityID,
			Organization:     opportunity.Organization,
			Status:           status,
			Terms:            terms,
			CounterpartyName: truncate(strings.TrimSpace(in.CounterpartyName), 160),
			CounterpartyRole: truncate(strings.TrimSpace(in.CounterpartyRole), 160),
			AgreementRef:     agreementRef,
			SignedAt:         signedAt,
			Notes:            truncate(strings.TrimSpace(in.Notes), 2000),
			UpdatedBy:        actor,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		replaced := false
		for index := range st.Negotiations {
			if st.Negotiations[index].OpportunityID != opportunityID {
				continue
			}
			record.ID = st.Negotiations[index].ID
			record.CreatedAt = st.Negotiations[index].CreatedAt
			st.Negotiations[index] = record
			replaced = true
			break
		}
		if !replaced {
			record.ID = newID("neg")
			st.Negotiations = append(st.Negotiations, record)
		}
		if status == NegotiationSigned && opportunity.Stage != StagePartnered {
			opportunity.Stage = StagePartnered
		}
		opportunity.UpdatedAt = now
		saved = record
		appendAudit(st, now, actor, "negotiation.recorded", record.ID,
			fmt.Sprintf("%s for %s (%s, %d term(s))", status, opportunity.Organization, firstNonEmpty(agreementRef, "no agreement reference"), len(terms)))
		return nil
	})
	if err != nil {
		return Negotiation{}, err
	}
	return saved, nil
}

// Negotiations lists negotiation records, newest first.
func (s *Service) Negotiations() ([]Negotiation, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Negotiation(nil), snapshot.Negotiations...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// ---------------------------------------------------------------------------
// Market and competitor signals
// ---------------------------------------------------------------------------

// SignalKinds lists the documented kinds of market observation.
var SignalKinds = []string{"competitor", "market", "funding", "regulation", "customer"}

// MarketSignal is one attributed observation about a company or the market. A
// signal without a source is rejected by AddSignal rather than stored.
type MarketSignal struct {
	ID           string     `json:"id"`
	Kind         string     `json:"kind"`
	Organization string     `json:"organization"`
	Claim        string     `json:"claim"`
	Source       string     `json:"source"`
	Impact       string     `json:"impact,omitempty"`
	ObservedAt   *time.Time `json:"observed_at,omitempty"`
	CreatedBy    string     `json:"created_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// MarketSignalInput is the operator's write payload.
type MarketSignalInput struct {
	Kind         string     `json:"kind"`
	Organization string     `json:"organization"`
	Claim        string     `json:"claim"`
	Source       string     `json:"source"`
	Impact       string     `json:"impact,omitempty"`
	ObservedAt   *time.Time `json:"observed_at,omitempty"`
	Actor        string     `json:"actor,omitempty"`
}

// AddMarketSignal records one attributed market observation.
func (s *Service) AddMarketSignal(in MarketSignalInput) (MarketSignal, error) {
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = "market"
	}
	known := false
	for _, candidate := range SignalKinds {
		if kind == candidate {
			known = true
			break
		}
	}
	if !known {
		return MarketSignal{}, fmt.Errorf("%w: kind must be one of %s", ErrInvalidRequest, strings.Join(SignalKinds, ", "))
	}
	organization := strings.TrimSpace(in.Organization)
	if organization == "" {
		return MarketSignal{}, fmt.Errorf("%w: organization is required", ErrInvalidRequest)
	}
	claim := strings.TrimSpace(in.Claim)
	if claim == "" {
		return MarketSignal{}, fmt.Errorf("%w: claim is required", ErrInvalidRequest)
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		return MarketSignal{}, fmt.Errorf("%w: a source is required; an unsourced observation is not a signal", ErrInvalidRequest)
	}
	lower := strings.ToLower(source)
	if source != "operator-provided" && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return MarketSignal{}, fmt.Errorf("%w: source must be an http(s) URL or operator-provided", ErrInvalidRequest)
	}
	now := s.now()
	signal := MarketSignal{
		ID:           newID("sig"),
		Kind:         kind,
		Organization: truncate(organization, 200),
		Claim:        truncate(claim, 600),
		Source:       truncate(source, 500),
		Impact:       truncate(strings.TrimSpace(in.Impact), 600),
		ObservedAt:   in.ObservedAt,
		CreatedBy:    truncate(firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), 120),
		CreatedAt:    now,
	}
	err := s.store.Update(func(st *state) error {
		st.Signals = append(st.Signals, signal)
		appendAudit(st, now, signal.CreatedBy, "signal.recorded", signal.ID,
			fmt.Sprintf("%s: %s (%s)", signal.Kind, truncate(signal.Claim, 200), signal.Source))
		return nil
	})
	if err != nil {
		return MarketSignal{}, err
	}
	return signal, nil
}

// MarketSignals lists recorded signals, newest first.
func (s *Service) MarketSignals() ([]MarketSignal, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]MarketSignal(nil), snapshot.Signals...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// ---------------------------------------------------------------------------
// Next best action
// ---------------------------------------------------------------------------

// Action kinds. Each one is a suggestion; none of them sends anything.
const (
	ActionSendApprovedDraft  = "send_approved_draft"
	ActionApproveDraft       = "approve_or_edit_draft"
	ActionRecordRevenue      = "record_realized_revenue"
	ActionAdvanceNegotiation = "advance_negotiation"
	ActionFollowUp           = "follow_up"
	ActionFollowUpSilent     = "follow_up_silent_thread"
	ActionCloseResearchGap   = "close_research_gap"
	ActionPrepInvestorDeck   = "prepare_investor_proposal"
	ActionReviewOpportunity  = "review_opportunity"
)

// ActionWeights distributes the priority score and must add up to 100.
type ActionWeights struct {
	Fit      int `json:"fit"`
	Urgency  int `json:"urgency"`
	Value    int `json:"value"`
	Momentum int `json:"momentum"`
}

// DefaultActionWeights is the documented starting distribution.
func DefaultActionWeights() ActionWeights {
	return ActionWeights{Fit: 40, Urgency: 30, Value: 20, Momentum: 10}
}

func (w ActionWeights) validate() error {
	for name, value := range map[string]int{"fit": w.Fit, "urgency": w.Urgency, "value": w.Value, "momentum": w.Momentum} {
		if value < 0 {
			return fmt.Errorf("%w: weight %q cannot be negative", ErrInvalidRequest, name)
		}
	}
	if w.Fit+w.Urgency+w.Value+w.Momentum != 100 {
		return fmt.Errorf("%w: action weights must add up to 100", ErrInvalidRequest)
	}
	return nil
}

// ActionBreakdown shows how many points each component contributed.
type ActionBreakdown struct {
	Fit      int `json:"fit"`
	Urgency  int `json:"urgency"`
	Value    int `json:"value"`
	Momentum int `json:"momentum"`
}

// NextAction is one ranked suggestion with the evidence it was derived from.
type NextAction struct {
	OpportunityID string          `json:"opportunity_id"`
	Organization  string          `json:"organization"`
	Stage         Stage           `json:"stage"`
	Kind          string          `json:"kind"`
	Priority      int             `json:"priority"`
	Breakdown     ActionBreakdown `json:"breakdown"`
	Reasons       []string        `json:"reasons,omitempty"`
	Action        string          `json:"action"`
	DraftID       string          `json:"draft_id,omitempty"`
	Due           *time.Time      `json:"due,omitempty"`
	Overdue       bool            `json:"overdue"`
}

// ActionReport is the ranked queue.
type ActionReport struct {
	AsOf     time.Time     `json:"as_of"`
	Actions  []NextAction  `json:"actions"`
	Weights  ActionWeights `json:"weights"`
	Criteria []string      `json:"criteria"`
	Warnings []string      `json:"warnings,omitempty"`
}

// ActionInput selects weights and a limit.
type ActionInput struct {
	Weights ActionWeights `json:"weights,omitempty"`
	Limit   int           `json:"limit,omitempty"`
}

// NextActions ranks what to do next using recorded facts only. It reads the
// pipeline, drafts, negotiations and deals; it writes nothing and sends nothing.
func (s *Service) NextActions(in ActionInput) (ActionReport, error) {
	weights := in.Weights
	if weights == (ActionWeights{}) {
		weights = DefaultActionWeights()
	}
	if err := weights.validate(); err != nil {
		return ActionReport{}, err
	}
	limit := in.Limit
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return ActionReport{}, err
	}
	now := s.now()
	report := ActionReport{
		AsOf:    now,
		Weights: weights,
		Criteria: []string{
			"fit: the recorded match against the saved thesis (0 when no thesis is saved)",
			"urgency: approved drafts, overdue actions and silent threads raise it",
			"value: the operator's recorded deal value, capped at the first 100 points of $10k steps",
			"momentum: how far the opportunity has already moved through the pipeline",
			"Every component is computed from stored records; no model and no estimate is used.",
		},
	}

	var thesis *Thesis
	report.Warnings = []string{}
	if snapshot.Thesis != nil {
		thesis = snapshot.Thesis
	} else {
		report.Warnings = append(report.Warnings, "no thesis is saved, so fit was left out of every priority")
	}

	dealByOpportunity := map[string]Deal{}
	hasValue := false
	for _, deal := range snapshot.Deals {
		dealByOpportunity[deal.OpportunityID] = deal
		if deal.ValueCents > 0 {
			hasValue = true
		}
	}
	if !hasValue {
		report.Warnings = append(report.Warnings, "no planning values are recorded, so value contributed nothing")
	}
	negotiationByOpportunity := map[string]Negotiation{}
	for _, negotiation := range snapshot.Negotiations {
		negotiationByOpportunity[negotiation.OpportunityID] = negotiation
	}
	approvedDrafts := map[string]Draft{}
	pendingDrafts := map[string]Draft{}
	lastSent := map[string]Draft{}
	replied := map[string]bool{}
	for _, draft := range snapshot.Drafts {
		switch draft.Status {
		case DraftApproved:
			approvedDrafts[draft.OpportunityID] = draft
		case DraftPending:
			pendingDrafts[draft.OpportunityID] = draft
		case DraftSent:
			if current, ok := lastSent[draft.OpportunityID]; !ok || (draft.SentAt != nil && current.SentAt != nil && draft.SentAt.After(*current.SentAt)) {
				lastSent[draft.OpportunityID] = draft
			}
		case DraftReplied, DraftDeclined:
			replied[draft.OpportunityID] = true
		}
	}
	proposalOpportunities := map[string]bool{}
	for _, proposal := range snapshot.Proposals {
		proposalOpportunities[proposal.OpportunityID] = true
	}

	for _, opportunity := range snapshot.Opportunities {
		if opportunity.Stage == StageDeclined || opportunity.Stage == StageArchived {
			continue
		}
		action := NextAction{
			OpportunityID: opportunity.ID,
			Organization:  opportunity.Organization,
			Stage:         opportunity.Stage,
		}
		deal, hasDeal := dealByOpportunity[opportunity.ID]

		// Fit.
		fitPossible := 0
		if thesis != nil {
			fitPossible = weights.Fit
			match, exclusion := scoreOpportunity(opportunity, *thesis)
			if exclusion == "" {
				action.Breakdown.Fit = int(math.Round(float64(weights.Fit) * float64(match.Score) / 100))
				action.Reasons = append(action.Reasons, fmt.Sprintf("thesis fit %d/100", match.Score))
			} else {
				action.Reasons = append(action.Reasons, "thesis fit unavailable: "+exclusion)
			}
		}

		// Value.
		if hasDeal && deal.ValueCents > 0 {
			scaled := int(math.Min(100, float64(deal.ValueCents)/1_000_000))
			action.Breakdown.Value = int(math.Round(float64(weights.Value) * float64(scaled) / 100))
			action.Reasons = append(action.Reasons, fmt.Sprintf("recorded value %s %s", deal.Currency, formatAmount(deal.ValueCents)))
		}

		// Momentum.
		momentum := stageMomentum(opportunity.Stage)
		action.Breakdown.Momentum = int(math.Round(float64(weights.Momentum) * float64(momentum) / 100))

		// Kind and urgency, in precedence order.
		urgency := 0
		switch {
		case approvedDrafts[opportunity.ID].ID != "":
			draft := approvedDrafts[opportunity.ID]
			action.Kind = ActionSendApprovedDraft
			action.DraftID = draft.ID
			action.Action = fmt.Sprintf("Send the approved draft to %s (approved by %s).", draft.RecipientEmail, firstNonEmpty(draft.ApprovedBy, "a named approver"))
			action.Reasons = append(action.Reasons, "a draft is APPROVED and waiting for an explicit send")
			urgency = 100
		case pendingDrafts[opportunity.ID].ID != "":
			draft := pendingDrafts[opportunity.ID]
			action.Kind = ActionApproveDraft
			action.DraftID = draft.ID
			action.Action = fmt.Sprintf("Review the pending draft to %s, then approve, edit or discard it.", draft.RecipientEmail)
			action.Reasons = append(action.Reasons, "a draft is PENDING_APPROVAL; nothing is sent until a named person approves it")
			urgency = 80
		case negotiationByOpportunity[opportunity.ID].Status == NegotiationSigned && hasDeal && deal.RealizedCents < deal.ValueCents:
			action.Kind = ActionRecordRevenue
			action.Action = "Record what has actually been invoiced or received against the signed agreement."
			action.Reasons = append(action.Reasons, fmt.Sprintf("agreement signed; %s of %s recorded as realized", formatAmount(deal.RealizedCents), formatAmount(deal.ValueCents)))
			urgency = 60
		case negotiationByOpportunity[opportunity.ID].Status == NegotiationTerms || negotiationByOpportunity[opportunity.ID].Status == NegotiationDiscussion:
			action.Kind = ActionAdvanceNegotiation
			action.Action = "Record the next negotiation step and the terms discussed so the record stays current."
			action.Reasons = append(action.Reasons, "negotiation is in "+string(negotiationByOpportunity[opportunity.ID].Status))
			urgency = 70
		case hasDeal && deal.NextAction != "" && deal.NextActionDue != nil && !deal.NextActionDue.After(now):
			action.Kind = ActionFollowUp
			action.Action = deal.NextAction
			action.Due = deal.NextActionDue
			action.Overdue = deal.NextActionDue.Before(now)
			action.Reasons = append(action.Reasons, "the scheduled next action is due"+boolSuffix(action.Overdue, " and overdue"))
			urgency = 100
		case lastSent[opportunity.ID].ID != "" && !replied[opportunity.ID] && lastSentSince(lastSent[opportunity.ID], now):
			action.Kind = ActionFollowUpSilent
			action.Action = "Decide whether to send a follow-up or close the loop: no reply is recorded."
			action.Reasons = append(action.Reasons, "the last message has had no reply for 7+ days")
			urgency = 60
		case len(opportunity.Evidence) == 0 && opportunity.Stage != StageIdentified:
			action.Kind = ActionCloseResearchGap
			action.Action = "Add a cited claim or a public source before claiming fit for this organization."
			action.Reasons = append(action.Reasons, "the record still has no cited evidence")
			urgency = 40
		case opportunity.Category == CategoryInvestor && !proposalOpportunities[opportunity.ID] && len(opportunity.Evidence) > 0:
			action.Kind = ActionPrepInvestorDeck
			action.Action = "Prepare an investor proposal from the recorded evidence and the raise profile."
			action.Reasons = append(action.Reasons, "investor record with cited evidence and no proposal yet")
			urgency = 30
		default:
			action.Kind = ActionReviewOpportunity
			action.Action = "Review the record and decide whether to qualify, park or archive it."
			urgency = 20
		}
		action.Breakdown.Urgency = int(math.Round(float64(weights.Urgency) * float64(urgency) / 100))

		possible := fitPossible + weights.Urgency + weights.Value + weights.Momentum
		earned := action.Breakdown.Fit + action.Breakdown.Urgency + action.Breakdown.Value + action.Breakdown.Momentum
		if possible > 0 {
			action.Priority = int(math.Round(100 * float64(earned) / float64(possible)))
		}
		report.Actions = append(report.Actions, action)
	}

	sort.SliceStable(report.Actions, func(i, j int) bool {
		if report.Actions[i].Priority != report.Actions[j].Priority {
			return report.Actions[i].Priority > report.Actions[j].Priority
		}
		return report.Actions[i].Organization < report.Actions[j].Organization
	})
	if len(report.Actions) > limit {
		report.Actions = report.Actions[:limit]
	}
	return report, nil
}

func stageMomentum(stage Stage) int {
	switch stage {
	case StageIdentified:
		return 20
	case StageQualified:
		return 40
	case StageContacted:
		return 60
	case StageEngaged:
		return 80
	case StagePartnered:
		return 100
	default:
		return 0
	}
}

func lastSentSince(draft Draft, now time.Time) bool {
	return draft.SentAt != nil && now.Sub(*draft.SentAt) >= defaultReplyWindow
}

func boolSuffix(condition bool, suffix string) string {
	if condition {
		return suffix
	}
	return ""
}

// PrepareActionInput asks the module to prepare the draft for one suggestion.
type PrepareActionInput struct {
	OpportunityID      string `json:"opportunity_id"`
	SenderName         string `json:"sender_name"`
	SenderRole         string `json:"sender_role,omitempty"`
	SenderOrganization string `json:"sender_organization,omitempty"`
	Actor              string `json:"actor,omitempty"`
}

// PrepareNextAction prepares the draft behind one queued action. The result is
// always PENDING_APPROVAL: preparing is allowed, sending is not.
func (s *Service) PrepareNextAction(ctx context.Context, in PrepareActionInput) (Draft, error) {
	opportunityID := strings.TrimSpace(in.OpportunityID)
	if opportunityID == "" {
		return Draft{}, fmt.Errorf("%w: opportunity_id is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(in.SenderName) == "" {
		return Draft{}, fmt.Errorf("%w: sender_name is required so the recipient knows who wrote to them", ErrInvalidRequest)
	}
	report, err := s.NextActions(ActionInput{Limit: 50})
	if err != nil {
		return Draft{}, err
	}
	var action *NextAction
	for index := range report.Actions {
		if report.Actions[index].OpportunityID == opportunityID {
			action = &report.Actions[index]
			break
		}
	}
	if action == nil {
		return Draft{}, fmt.Errorf("%w: opportunity %q has no queued action", ErrNotFound, opportunityID)
	}
	switch action.Kind {
	case ActionSendApprovedDraft, ActionApproveDraft:
		return Draft{}, fmt.Errorf("%w: a draft already exists for this action (%s); approve, edit or discard it instead of preparing another", ErrInvalidRequest, action.DraftID)
	case ActionRecordRevenue, ActionAdvanceNegotiation:
		return Draft{}, fmt.Errorf("%w: this action is a record update, not a message; use the negotiation endpoint", ErrInvalidRequest)
	case ActionCloseResearchGap:
		return Draft{}, fmt.Errorf("%w: add a cited claim before drafting; a message without evidence would assert an unsupported fit", ErrInsufficientData)
	}

	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Draft{}, err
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
		return Draft{}, fmt.Errorf("%w: opportunity %q", ErrNotFound, opportunityID)
	}
	contactID := ""
	for _, contact := range opportunity.Contacts {
		if strings.TrimSpace(contact.Email) != "" {
			contactID = contact.ID
			break
		}
	}
	if contactID == "" {
		return Draft{}, fmt.Errorf("%w: %s has no contact with an email address; add one from a public source first", ErrInsufficientData, opportunity.Organization)
	}
	approach := ApproachFollowUp
	if action.Kind == ActionPrepInvestorDeck {
		approach = ApproachInvestment
	}
	draft, err := s.CreateDraft(ctx, DraftInput{
		OpportunityID:      opportunityID,
		ContactID:          contactID,
		Approach:           approach,
		Tone:               ToneProfessional,
		SenderName:         in.SenderName,
		SenderRole:         in.SenderRole,
		SenderOrganization: in.SenderOrganization,
		Context:            "Prepared from the next-best-action queue: " + action.Action,
	})
	if err != nil {
		return Draft{}, err
	}
	now := s.now()
	_ = s.store.Update(func(st *state) error {
		appendAudit(st, now, firstNonEmpty(strings.TrimSpace(in.Actor), "operator"), "action.prepared", draft.ID,
			fmt.Sprintf("%s prepared for %s from action %s; approval still required", "draft", opportunity.Organization, action.Kind))
		return nil
	})
	return draft, nil
}
