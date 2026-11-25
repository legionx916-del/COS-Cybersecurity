// Package partnership implements ISI's Partnership & Outreach Intelligence:
// opportunity research, evidence-backed analysis, draft generation, an
// approval-gated outreach pipeline and authorized email provider integrations.
//
// Design rules enforced here rather than in prose:
//   - nothing is sent without a recorded human approval;
//   - unsourced contacts and unsourced claims are dropped, never invented;
//   - every mutation that matters is written to an append-only audit trail;
//   - provider credentials live only in the encrypted store and are never
//     returned by an API response.
package partnership

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// Module error kinds. Callers map these onto HTTP status codes.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNotFound          = errors.New("not found")
	ErrApprovalRequired  = errors.New("explicit human approval required")
	ErrDuplicateOutreach = errors.New("duplicate outreach")
	ErrSuppressed        = errors.New("recipient is suppressed")
	ErrLimitReached      = errors.New("sending limit reached")
	ErrProviderMissing   = errors.New("email provider is not configured")
	ErrAuthFailed        = errors.New("provider authentication failed")
	ErrProviderFailed    = errors.New("email provider failed")
)

var emailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

// Category is the kind of relationship an opportunity represents.
type Category string

const (
	CategoryStrategicPartnership  Category = "strategic_partnership"
	CategoryTechnologyPartnership Category = "technology_partnership"
	CategoryInvestor              Category = "investor"
	CategoryBusinessDevelopment   Category = "business_development"
	CategoryAIEcosystem           Category = "ai_ecosystem"
	CategoryReseller              Category = "reseller_distributor"
	CategoryJointVenture          Category = "joint_venture"
	CategoryMentor                Category = "mentor_advisor"
	CategoryEnterpriseCustomer    Category = "enterprise_customer"
	CategoryCommunity             Category = "community_partnership"
)

// Categories lists every supported outreach category.
var Categories = []Category{
	CategoryStrategicPartnership,
	CategoryTechnologyPartnership,
	CategoryInvestor,
	CategoryBusinessDevelopment,
	CategoryAIEcosystem,
	CategoryReseller,
	CategoryJointVenture,
	CategoryMentor,
	CategoryEnterpriseCustomer,
	CategoryCommunity,
}

// Valid reports whether c is a documented category.
func (c Category) Valid() bool {
	for _, known := range Categories {
		if c == known {
			return true
		}
	}
	return false
}

// Stage is the position of an opportunity in the pipeline.
type Stage string

const (
	StageIdentified Stage = "IDENTIFIED"
	StageQualified  Stage = "QUALIFIED"
	StageContacted  Stage = "CONTACTED"
	StageEngaged    Stage = "ENGAGED"
	StagePartnered  Stage = "PARTNERED"
	StageDeclined   Stage = "DECLINED"
	StageArchived   Stage = "ARCHIVED"
)

// Stages lists the pipeline in order.
var Stages = []Stage{StageIdentified, StageQualified, StageContacted, StageEngaged, StagePartnered, StageDeclined, StageArchived}

// Valid reports whether s is a documented stage.
func (s Stage) Valid() bool {
	for _, known := range Stages {
		if s == known {
			return true
		}
	}
	return false
}

// Consent records what the contact has told us, never what we assume.
type Consent string

const (
	ConsentUnknown  Consent = "UNKNOWN"
	ConsentOptedIn  Consent = "OPTED_IN"
	ConsentOptedOut Consent = "OPTED_OUT"
)

// Approach is the intent of an outreach message.
type Approach string

const (
	ApproachIntroduction  Approach = "professional_introduction"
	ApproachPartnership   Approach = "strategic_partnership"
	ApproachInvestment    Approach = "investment_inquiry"
	ApproachIntegration   Approach = "technology_integration"
	ApproachBusinessDev   Approach = "business_development"
	ApproachFollowUp      Approach = "follow_up"
	ApproachMeeting       Approach = "meeting_request"
	ApproachCollaboration Approach = "collaboration_proposal"
)

// Approaches lists every supported outreach approach.
var Approaches = []Approach{
	ApproachIntroduction,
	ApproachPartnership,
	ApproachInvestment,
	ApproachIntegration,
	ApproachBusinessDev,
	ApproachFollowUp,
	ApproachMeeting,
	ApproachCollaboration,
}

// Valid reports whether a is a documented approach.
func (a Approach) Valid() bool {
	for _, known := range Approaches {
		if a == known {
			return true
		}
	}
	return false
}

// Tone selects the register of the message.
type Tone string

const (
	ToneProfessional Tone = "professional"
	ToneFormal       Tone = "formal"
	ToneFriendly     Tone = "friendly"
	ToneDirect       Tone = "direct"
)

// Tones lists every supported tone.
var Tones = []Tone{ToneProfessional, ToneFormal, ToneFriendly, ToneDirect}

// Valid reports whether t is a documented tone.
func (t Tone) Valid() bool {
	for _, known := range Tones {
		if t == known {
			return true
		}
	}
	return false
}

// Evidence is one claim plus the public source it came from. A claim without a
// source is not evidence and is dropped by the research pipeline.
type Evidence struct {
	Claim       string     `json:"claim"`
	Source      string     `json:"source"`
	RetrievedAt *time.Time `json:"retrieved_at,omitempty"`
}

// Contact is a person at an organization. Verified means the address or role
// came from a named public source or was supplied by the operator; it is not a
// claim that the address still works.
type Contact struct {
	ID              string     `json:"id"`
	OpportunityID   string     `json:"opportunity_id"`
	Name            string     `json:"name"`
	Role            string     `json:"role,omitempty"`
	Email           string     `json:"email,omitempty"`
	Source          string     `json:"source"`
	Verified        bool       `json:"verified"`
	Consent         Consent    `json:"consent"`
	LastContactedAt *time.Time `json:"last_contacted_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

// Opportunity is one researched organization or relationship.
type Opportunity struct {
	ID                 string     `json:"id"`
	Organization       string     `json:"organization"`
	Website            string     `json:"website,omitempty"`
	Industry           string     `json:"industry,omitempty"`
	Category           Category   `json:"category"`
	Stage              Stage      `json:"stage"`
	Summary            string     `json:"summary,omitempty"`
	Compatibility      int        `json:"compatibility"`
	CompatibilityBasis string     `json:"compatibility_basis,omitempty"`
	MutualBenefits     []string   `json:"mutual_benefits,omitempty"`
	CommercialValue    string     `json:"commercial_value,omitempty"`
	Contacts           []Contact  `json:"contacts,omitempty"`
	Evidence           []Evidence `json:"evidence,omitempty"`
	Confidence         string     `json:"confidence"`
	ResearchMethod     string     `json:"research_method"`
	Warnings           []string   `json:"warnings,omitempty"`
	Notes              string     `json:"notes,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// DraftStatus is the approval state of a message. A draft can only be sent from
// APPROVED, and only Approve can produce APPROVED.
type DraftStatus string

const (
	DraftPending  DraftStatus = "PENDING_APPROVAL"
	DraftApproved DraftStatus = "APPROVED"
	DraftSent     DraftStatus = "SENT"
	DraftReplied  DraftStatus = "REPLIED"
	DraftBounced  DraftStatus = "BOUNCED"
	DraftDeclined DraftStatus = "DECLINED"
	DraftCanceled DraftStatus = "CANCELED"
)

// Draft is a personalized outreach message and its delivery record.
type Draft struct {
	ID             string      `json:"id"`
	OpportunityID  string      `json:"opportunity_id"`
	ContactID      string      `json:"contact_id"`
	RecipientName  string      `json:"recipient_name"`
	RecipientEmail string      `json:"recipient_email"`
	Approach       Approach    `json:"approach"`
	Tone           Tone        `json:"tone"`
	Subject        string      `json:"subject"`
	Body           string      `json:"body"`
	Status         DraftStatus `json:"status"`
	GeneratedBy    string      `json:"generated_by"`
	RequiresHuman  bool        `json:"requires_human_approval"`
	ApprovedBy     string      `json:"approved_by,omitempty"`
	ApprovedAt     *time.Time  `json:"approved_at,omitempty"`
	Edits          int         `json:"edits"`
	Provider       string      `json:"provider,omitempty"`
	MessageID      string      `json:"provider_message_id,omitempty"`
	SentAt         *time.Time  `json:"sent_at,omitempty"`
	RepliedAt      *time.Time  `json:"replied_at,omitempty"`
	FollowUpOf     string      `json:"follow_up_of,omitempty"`
	ScheduledFor   *time.Time  `json:"scheduled_for,omitempty"`
	Warnings       []string    `json:"warnings,omitempty"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

// Suppression is an address or domain that must never be contacted. Entries are
// created by an explicit operator action or by a hard bounce.
type Suppression struct {
	ID        string    `json:"id"`
	Value     string    `json:"value"`
	Kind      string    `json:"kind"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// AuditEntry is one append-only record of an operator or system action.
type AuditEntry struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Actor   string    `json:"actor"`
	Action  string    `json:"action"`
	Subject string    `json:"subject"`
	Detail  string    `json:"detail,omitempty"`
}

// SendResult reports one delivery attempt.
type SendResult struct {
	Draft             Draft  `json:"draft"`
	Provider          string `json:"provider"`
	ProviderMessageID string `json:"provider_message_id,omitempty"`
	Accepted          bool   `json:"accepted"`
}

// Analytics is the campaign summary. ResponseRate is replied/sent and is zero
// when nothing has been sent, never a synthetic percentage.
type Analytics struct {
	Opportunities   int                 `json:"opportunities"`
	ByStage         map[Stage]int       `json:"by_stage"`
	ByCategory      map[Category]int    `json:"by_category"`
	Drafts          int                 `json:"drafts"`
	ByDraftStatus   map[DraftStatus]int `json:"by_draft_status"`
	PendingApproval int                 `json:"pending_approval"`
	Sent            int                 `json:"sent"`
	Replied         int                 `json:"replied"`
	Bounced         int                 `json:"bounced"`
	ResponseRate    float64             `json:"response_rate"`
	FollowUpsDue    int                 `json:"follow_ups_due"`
	Suppressed      int                 `json:"suppressed"`
	CheckedAt       time.Time           `json:"checked_at"`
}

func normalizeEmail(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func validEmail(value string) bool { return emailPattern.MatchString(strings.TrimSpace(value)) }

func domainOfEmail(value string) string {
	at := strings.LastIndex(value, "@")
	if at < 0 || at == len(value)-1 {
		return ""
	}
	return normalizeEmail(value[at+1:])
}
