package partnership

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInsufficientData means the record does not hold enough cited or
// operator-supplied material to answer honestly. The module returns this
// instead of producing a confident-looking result from nothing.
var ErrInsufficientData = errors.New("not enough recorded data")

// MatchWeights distributes the strategic-matching score. The four components
// always add up to 100 so scores are comparable between opportunities.
type MatchWeights struct {
	Sector        int `json:"sector"`
	Capability    int `json:"capability"`
	Compatibility int `json:"compatibility"`
	Evidence      int `json:"evidence"`
}

// DefaultMatchWeights is the documented starting distribution.
func DefaultMatchWeights() MatchWeights {
	return MatchWeights{Sector: 40, Capability: 30, Compatibility: 20, Evidence: 10}
}

func (w MatchWeights) validate() error {
	for name, value := range map[string]int{
		"sector":        w.Sector,
		"capability":    w.Capability,
		"compatibility": w.Compatibility,
		"evidence":      w.Evidence,
	} {
		if value < 0 {
			return fmt.Errorf("%w: weight %q cannot be negative", ErrInvalidRequest, name)
		}
	}
	if w.Sector+w.Capability+w.Compatibility+w.Evidence != 100 {
		return fmt.Errorf("%w: match weights must add up to 100", ErrInvalidRequest)
	}
	return nil
}

// Thesis is the operator's stated mandate: which sectors, which capabilities
// and how much cited material a candidate must carry.
type Thesis struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Sectors          []string     `json:"sectors,omitempty"`
	Capabilities     []string     `json:"capabilities,omitempty"`
	MinCompatibility int          `json:"min_compatibility,omitempty"`
	RequireEvidence  bool         `json:"require_evidence"`
	Weights          MatchWeights `json:"weights"`
	UpdatedBy        string       `json:"updated_by,omitempty"`
	UpdatedAt        time.Time    `json:"updated_at"`
}

// ThesisInput is the operator's write payload.
type ThesisInput struct {
	Name             string       `json:"name"`
	Sectors          []string     `json:"sectors,omitempty"`
	Capabilities     []string     `json:"capabilities,omitempty"`
	MinCompatibility int          `json:"min_compatibility,omitempty"`
	RequireEvidence  bool         `json:"require_evidence"`
	Weights          MatchWeights `json:"weights,omitempty"`
	Actor            string       `json:"actor,omitempty"`
}

// MatchBreakdown shows how many points each component contributed.
type MatchBreakdown struct {
	Sector        int `json:"sector"`
	Capability    int `json:"capability"`
	Compatibility int `json:"compatibility"`
	Evidence      int `json:"evidence"`
}

// Match is one scored candidate. Score is only produced from recorded fields;
// Reasons names the fields that scored and Gaps names what is missing.
type Match struct {
	OpportunityID   string         `json:"opportunity_id"`
	Organization    string         `json:"organization"`
	Category        Category       `json:"category"`
	Stage           Stage          `json:"stage"`
	Score           int            `json:"score"`
	Band            string         `json:"band"`
	Breakdown       MatchBreakdown `json:"breakdown"`
	Reasons         []string       `json:"reasons,omitempty"`
	Gaps            []string       `json:"gaps,omitempty"`
	Compatibility   int            `json:"compatibility"`
	EvidenceCount   int            `json:"evidence_count"`
	Contacts        int            `json:"contacts"`
	Contactable     int            `json:"contactable_contacts"`
	NextAction      string         `json:"next_action,omitempty"`
	LastContactedAt *time.Time     `json:"last_contacted_at,omitempty"`
}

// MatchExclusion records a candidate that the thesis filtered out.
type MatchExclusion struct {
	OpportunityID string `json:"opportunity_id"`
	Organization  string `json:"organization"`
	Reason        string `json:"reason"`
}

// MatchReport is the ranked result of one matching run.
type MatchReport struct {
	Thesis    Thesis           `json:"thesis"`
	Weights   MatchWeights     `json:"weights"`
	Matches   []Match          `json:"matches"`
	Excluded  []MatchExclusion `json:"excluded,omitempty"`
	Warnings  []string         `json:"warnings,omitempty"`
	CheckedAt time.Time        `json:"checked_at"`
}

// Deal is the operator's planning record for one opportunity. Nothing here is
// estimated by the module: value, probability and dates come from the operator.
type Deal struct {
	OpportunityID string     `json:"opportunity_id"`
	ValueCents    int64      `json:"value_cents"`
	RealizedCents int64      `json:"realized_cents"`
	Currency      string     `json:"currency"`
	Probability   *int       `json:"probability,omitempty"`
	CloseDate     *time.Time `json:"close_date,omitempty"`
	Owner         string     `json:"owner,omitempty"`
	NextAction    string     `json:"next_action,omitempty"`
	NextActionDue *time.Time `json:"next_action_due,omitempty"`
	Notes         string     `json:"notes,omitempty"`
	UpdatedBy     string     `json:"updated_by,omitempty"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// DealInput replaces the whole planning record for one opportunity.
type DealInput struct {
	OpportunityID string     `json:"opportunity_id"`
	ValueCents    int64      `json:"value_cents"`
	RealizedCents int64      `json:"realized_cents"`
	Currency      string     `json:"currency,omitempty"`
	Probability   *int       `json:"probability,omitempty"`
	CloseDate     *time.Time `json:"close_date,omitempty"`
	Owner         string     `json:"owner,omitempty"`
	NextAction    string     `json:"next_action,omitempty"`
	NextActionDue *time.Time `json:"next_action_due,omitempty"`
	Notes         string     `json:"notes,omitempty"`
	Actor         string     `json:"actor,omitempty"`
}

// StageForecast is one pipeline stage's contribution.
type StageForecast struct {
	Stage               Stage `json:"stage"`
	Deals               int   `json:"deals"`
	OpenValueCents      int64 `json:"open_value_cents"`
	WeightedCents       int64 `json:"weighted_cents"`
	DefaultProbability  int   `json:"default_probability"`
	OperatorProbability int   `json:"operator_probability_deals"`
	Closed              bool  `json:"closed"`
}

// CurrencyForecast keeps mixed currencies separate instead of adding them.
// Contracted value comes from deals whose opportunity has a signed agreement;
// realized value is what the operator records as actually received.
type CurrencyForecast struct {
	Currency        string `json:"currency"`
	Deals           int    `json:"deals"`
	OpenValueCents  int64  `json:"open_value_cents"`
	WeightedCents   int64  `json:"weighted_cents"`
	WonValueCents   int64  `json:"won_value_cents"`
	ContractedCents int64  `json:"contracted_cents"`
	RealizedCents   int64  `json:"realized_cents"`
	VarianceCents   int64  `json:"variance_cents"`
}

// Forecast is a planning number built only from operator-entered values and
// documented stage probabilities. It is not a commitment.
type Forecast struct {
	AsOf                 time.Time          `json:"as_of"`
	Deals                int                `json:"deals"`
	OpenDeals            int                `json:"open_deals"`
	WonDeals             int                `json:"won_deals"`
	ByStage              []StageForecast    `json:"by_stage"`
	Currencies           []CurrencyForecast `json:"currencies"`
	WeightedTotalCents   *int64             `json:"weighted_total_cents,omitempty"`
	Currency             string             `json:"currency,omitempty"`
	ContractsSigned      int                `json:"contracts_signed"`
	ContractedTotalCents *int64             `json:"contracted_total_cents,omitempty"`
	RealizedTotalCents   *int64             `json:"realized_total_cents,omitempty"`
	MissingValue         int                `json:"deals_without_value"`
	NextActionsDue       int                `json:"next_actions_due"`
	Assumptions          []string           `json:"assumptions"`
	Warnings             []string           `json:"warnings,omitempty"`
}

// FollowUp is one relationship action that is due or overdue.
type FollowUp struct {
	OpportunityID   string      `json:"opportunity_id"`
	Organization    string      `json:"organization"`
	Stage           Stage       `json:"stage"`
	Owner           string      `json:"owner,omitempty"`
	Action          string      `json:"action"`
	Due             *time.Time  `json:"due,omitempty"`
	Overdue         bool        `json:"overdue"`
	DaysOverdue     int         `json:"days_overdue,omitempty"`
	DaysWaiting     int         `json:"days_waiting,omitempty"`
	LastEmail       string      `json:"last_email,omitempty"`
	LastOutreachAt  *time.Time  `json:"last_outreach_at,omitempty"`
	LastDraftStatus DraftStatus `json:"last_draft_status,omitempty"`
}

// FollowUpReport separates what the operator scheduled from what the module
// derived from the send record.
type FollowUpReport struct {
	AsOf          time.Time  `json:"as_of"`
	WindowHours   int        `json:"window_hours"`
	Due           []FollowUp `json:"due"`
	AwaitingReply []FollowUp `json:"awaiting_reply"`
	Overdue       int        `json:"overdue"`
}

// ProposalSection is one rendered part of a proposal.
type ProposalSection struct {
	Heading string `json:"heading"`
	Body    string `json:"body"`
}

// Proposal is a business proposal built from recorded facts plus the operator's
// own objectives. It carries the evidence it used so a reader can audit it.
type Proposal struct {
	ID            string            `json:"id"`
	OpportunityID string            `json:"opportunity_id"`
	Organization  string            `json:"organization"`
	Title         string            `json:"title"`
	Sections      []ProposalSection `json:"sections"`
	Markdown      string            `json:"markdown"`
	Evidence      []Evidence        `json:"evidence,omitempty"`
	Assumptions   []string          `json:"assumptions,omitempty"`
	Version       int               `json:"version"`
	GeneratedBy   string            `json:"generated_by"`
	CreatedBy     string            `json:"created_by"`
	CreatedAt     time.Time         `json:"created_at"`
}

// ProposalInput is the operator's brief. The module adds no facts of its own.
type ProposalInput struct {
	OpportunityID string   `json:"opportunity_id"`
	Title         string   `json:"title,omitempty"`
	Objectives    []string `json:"objectives,omitempty"`
	Scope         []string `json:"scope,omitempty"`
	Timeline      string   `json:"timeline,omitempty"`
	NextSteps     []string `json:"next_steps,omitempty"`
	Actor         string   `json:"actor,omitempty"`
}

// RaiseProfile describes the current fundraising effort in the operator's own
// words. It is used for investor-category proposals and investor drafts.
type RaiseProfile struct {
	Round             string    `json:"round"`
	Instrument        string    `json:"instrument,omitempty"`
	TargetAmountCents int64     `json:"target_amount_cents"`
	Currency          string    `json:"currency"`
	MinTicketCents    int64     `json:"min_ticket_cents,omitempty"`
	MaxTicketCents    int64     `json:"max_ticket_cents,omitempty"`
	UseOfFunds        []string  `json:"use_of_funds,omitempty"`
	Traction          []string  `json:"traction,omitempty"`
	Configured        bool      `json:"configured"`
	UpdatedBy         string    `json:"updated_by,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// RaiseProfileInput is the operator's write payload.
type RaiseProfileInput struct {
	Round             string   `json:"round"`
	Instrument        string   `json:"instrument,omitempty"`
	TargetAmountCents int64    `json:"target_amount_cents"`
	Currency          string   `json:"currency,omitempty"`
	MinTicketCents    int64    `json:"min_ticket_cents,omitempty"`
	MaxTicketCents    int64    `json:"max_ticket_cents,omitempty"`
	UseOfFunds        []string `json:"use_of_funds,omitempty"`
	Traction          []string `json:"traction,omitempty"`
	Actor             string   `json:"actor,omitempty"`
}

// CampaignStatus tracks whether a campaign has produced drafts.
type CampaignStatus string

const (
	CampaignDraft    CampaignStatus = "DRAFT"
	CampaignPlanned  CampaignStatus = "PLANNED"
	CampaignCanceled CampaignStatus = "CANCELED"
)

// Campaign is a reusable, personalized outreach plan. Planning a campaign only
// creates PENDING_APPROVAL drafts; each one still needs its own approval.
type Campaign struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	Category           Category       `json:"category,omitempty"`
	Stage              Stage          `json:"stage,omitempty"`
	Approach           Approach       `json:"approach"`
	Tone               Tone           `json:"tone"`
	SenderName         string         `json:"sender_name"`
	SenderRole         string         `json:"sender_role,omitempty"`
	SenderOrganization string         `json:"sender_organization,omitempty"`
	MaxPerPlan         int            `json:"max_per_plan"`
	Status             CampaignStatus `json:"status"`
	DraftIDs           []string       `json:"draft_ids,omitempty"`
	Notes              string         `json:"notes,omitempty"`
	CreatedBy          string         `json:"created_by,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

// CampaignInput creates one campaign.
type CampaignInput struct {
	Name               string   `json:"name"`
	Category           Category `json:"category,omitempty"`
	Stage              Stage    `json:"stage,omitempty"`
	Approach           Approach `json:"approach,omitempty"`
	Tone               Tone     `json:"tone,omitempty"`
	SenderName         string   `json:"sender_name"`
	SenderRole         string   `json:"sender_role,omitempty"`
	SenderOrganization string   `json:"sender_organization,omitempty"`
	MaxPerPlan         int      `json:"max_per_plan,omitempty"`
	Notes              string   `json:"notes,omitempty"`
	Actor              string   `json:"actor,omitempty"`
}

// CampaignSkip is one contact the plan deliberately did not write to.
type CampaignSkip struct {
	OpportunityID string `json:"opportunity_id"`
	Organization  string `json:"organization"`
	ContactID     string `json:"contact_id,omitempty"`
	Email         string `json:"email,omitempty"`
	Reason        string `json:"reason"`
}

// CampaignPlan is the outcome of one planning run.
type CampaignPlan struct {
	Campaign  Campaign       `json:"campaign"`
	Created   []Draft        `json:"created"`
	Skipped   []CampaignSkip `json:"skipped,omitempty"`
	Attempted int            `json:"attempted"`
	Warnings  []string       `json:"warnings,omitempty"`
}

// stageProbability is the documented default used when the operator has not
// overridden a deal's probability.
func stageProbability(stage Stage) int {
	switch stage {
	case StageIdentified:
		return 10
	case StageQualified:
		return 25
	case StageContacted:
		return 40
	case StageEngaged:
		return 60
	case StagePartnered:
		return 100
	default:
		return 0
	}
}

// closedStage reports whether a stage is out of the open pipeline.
func closedStage(stage Stage) bool {
	return stage == StageDeclined || stage == StageArchived || stage == StagePartnered
}

func normalizeCurrency(value string) (string, error) {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "USD", nil
	}
	if len(value) != 3 {
		return "", fmt.Errorf("%w: currency must be a three-letter code such as USD", ErrInvalidRequest)
	}
	for _, r := range value {
		if r < 'A' || r > 'Z' {
			return "", fmt.Errorf("%w: currency must be a three-letter code such as USD", ErrInvalidRequest)
		}
	}
	return value, nil
}
