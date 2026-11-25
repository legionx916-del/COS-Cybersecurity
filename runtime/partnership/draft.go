package partnership

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DraftInput describes one requested message.
type DraftInput struct {
	OpportunityID      string     `json:"opportunity_id"`
	ContactID          string     `json:"contact_id"`
	Approach           Approach   `json:"approach,omitempty"`
	Tone               Tone       `json:"tone,omitempty"`
	SenderName         string     `json:"sender_name"`
	SenderRole         string     `json:"sender_role,omitempty"`
	SenderOrganization string     `json:"sender_organization,omitempty"`
	Context            string     `json:"context,omitempty"`
	FollowUpOf         string     `json:"follow_up_of,omitempty"`
	ScheduledFor       *time.Time `json:"scheduled_for,omitempty"`
}

// CreateDraft renders a message from the documented opportunity facts, then
// optionally asks the connected AI to tighten the wording. The draft always
// starts in PENDING_APPROVAL; only a human can approve it.
func (s *Service) CreateDraft(ctx context.Context, in DraftInput) (Draft, error) {
	in.OpportunityID = strings.TrimSpace(in.OpportunityID)
	in.ContactID = strings.TrimSpace(in.ContactID)
	if in.OpportunityID == "" || in.ContactID == "" {
		return Draft{}, fmt.Errorf("%w: opportunity_id and contact_id are required", ErrInvalidRequest)
	}
	if strings.TrimSpace(in.SenderName) == "" {
		return Draft{}, fmt.Errorf("%w: sender_name is required so the recipient knows who wrote to them", ErrInvalidRequest)
	}
	if in.Approach == "" {
		in.Approach = ApproachIntroduction
	}
	if !in.Approach.Valid() {
		return Draft{}, fmt.Errorf("%w: unknown approach %q", ErrInvalidRequest, in.Approach)
	}
	if in.Tone == "" {
		in.Tone = ToneProfessional
	}
	if !in.Tone.Valid() {
		return Draft{}, fmt.Errorf("%w: unknown tone %q", ErrInvalidRequest, in.Tone)
	}
	if strings.TrimSpace(in.SenderRole) == "" {
		in.SenderRole = "Partnerships"
	}
	if strings.TrimSpace(in.SenderOrganization) == "" {
		in.SenderOrganization = "ISI"
	}
	in.SenderName = truncate(strings.TrimSpace(in.SenderName), 120)
	in.SenderRole = truncate(strings.TrimSpace(in.SenderRole), 120)
	in.SenderOrganization = truncate(strings.TrimSpace(in.SenderOrganization), 160)

	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Draft{}, err
	}
	opp, contact, err := findOpportunity(snapshot, in.OpportunityID, in.ContactID)
	if err != nil {
		return Draft{}, err
	}
	if contact.Email == "" {
		return Draft{}, fmt.Errorf("%w: contact %q has no email address; add one from a public source before drafting", ErrInvalidRequest, contact.Name)
	}
	if suppressedBy(snapshot, contact.Email, opp.Website) {
		return Draft{}, fmt.Errorf("%w: %s is on the do-not-contact list", ErrSuppressed, contact.Email)
	}

	subject, body := renderDraft(opp, contact, in)
	generatedBy := "template:" + string(in.Approach)
	warnings := []string{}

	if s.reasoner != nil {
		refinedSubject, refinedBody, backend, refineErr := s.refineDraft(ctx, opp, contact, in, subject, body)
		if refineErr != nil {
			warnings = append(warnings, "AI refinement unavailable: "+RedactText(refineErr.Error()))
		} else {
			subject, body = refinedSubject, refinedBody
			generatedBy = "ai:" + backend
		}
	}
	body = ensureUnsubscribe(body, complianceFooter(in))
	if len(subject) > 200 {
		subject = truncate(subject, 200)
	}
	if len(body) > s.limits.MaxDraftLength {
		return Draft{}, fmt.Errorf("%w: draft exceeds %d characters", ErrInvalidRequest, s.limits.MaxDraftLength)
	}

	now := s.now()
	draft := Draft{
		ID:             newID("drf"),
		OpportunityID:  opp.ID,
		ContactID:      contact.ID,
		RecipientName:  contact.Name,
		RecipientEmail: normalizeEmail(contact.Email),
		Approach:       in.Approach,
		Tone:           in.Tone,
		Subject:        subject,
		Body:           body,
		Status:         DraftPending,
		GeneratedBy:    generatedBy,
		RequiresHuman:  true,
		CreatedAt:      now,
		UpdatedAt:      now,
		Warnings:       warnings,
		FollowUpOf:     strings.TrimSpace(in.FollowUpOf),
		ScheduledFor:   in.ScheduledFor,
	}

	err = s.store.Update(func(st *state) error {
		// Re-validate against the current records so a concurrent suppression or
		// deletion cannot be bypassed between the snapshot and the write.
		current, currentContact, lookupErr := findOpportunity(st, in.OpportunityID, in.ContactID)
		if lookupErr != nil {
			return lookupErr
		}
		if suppressedBy(st, currentContact.Email, current.Website) {
			return fmt.Errorf("%w: %s is on the do-not-contact list", ErrSuppressed, currentContact.Email)
		}
		st.Drafts = append(st.Drafts, draft)
		appendAudit(st, now, in.SenderName, "draft.generated", draft.ID,
			fmt.Sprintf("%s draft for %s at %s via %s", draft.Approach, draft.RecipientEmail, current.Organization, draft.GeneratedBy))
		return nil
	})
	if err != nil {
		return Draft{}, err
	}
	return draft, nil
}

// UpdateDraft records an operator edit. Editing invalidates any previous
// approval, so the new text must be approved again before it can be sent.
func (s *Service) UpdateDraft(id, subject, body, actor string) (Draft, error) {
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	if subject == "" || body == "" {
		return Draft{}, fmt.Errorf("%w: subject and body are required", ErrInvalidRequest)
	}
	if len(subject) > 200 {
		return Draft{}, fmt.Errorf("%w: subject exceeds 200 characters", ErrInvalidRequest)
	}
	if len(body) > s.limits.MaxDraftLength {
		return Draft{}, fmt.Errorf("%w: body exceeds %d characters", ErrInvalidRequest, s.limits.MaxDraftLength)
	}
	now := s.now()
	var updated Draft
	err := s.store.Update(func(st *state) error {
		index := draftIndex(st, id)
		if index < 0 {
			return fmt.Errorf("%w: draft %q", ErrNotFound, id)
		}
		draft := &st.Drafts[index]
		switch draft.Status {
		case DraftSent, DraftReplied, DraftBounced, DraftDeclined, DraftCanceled:
			return fmt.Errorf("%w: draft is already %s and cannot be edited", ErrInvalidRequest, draft.Status)
		}
		draft.Subject = subject
		draft.Body = body
		draft.Edits++
		draft.Status = DraftPending
		draft.ApprovedBy = ""
		draft.ApprovedAt = nil
		draft.UpdatedAt = now
		draft.Warnings = append(draft.Warnings, "edited after generation; approval was reset")
		updated = *draft
		appendAudit(st, now, actor, "draft.edited", draft.ID, "operator edit; approval reset")
		return nil
	})
	if err != nil {
		return Draft{}, err
	}
	return updated, nil
}

// ApproveDraft is the only path to a sendable draft. The approver's name is
// required and stored; an empty actor is rejected rather than defaulted.
func (s *Service) ApproveDraft(id, actor string) (Draft, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return Draft{}, fmt.Errorf("%w: name the person approving this message", ErrApprovalRequired)
	}
	now := s.now()
	var approved Draft
	err := s.store.Update(func(st *state) error {
		index := draftIndex(st, id)
		if index < 0 {
			return fmt.Errorf("%w: draft %q", ErrNotFound, id)
		}
		draft := &st.Drafts[index]
		if draft.Status != DraftPending {
			return fmt.Errorf("%w: draft is %s, only PENDING_APPROVAL drafts can be approved", ErrInvalidRequest, draft.Status)
		}
		if !strings.Contains(strings.ToLower(draft.Body), "unsubscribe") {
			return fmt.Errorf("%w: the draft has no unsubscribe instruction", ErrInvalidRequest)
		}
		draft.Status = DraftApproved
		draft.ApprovedBy = truncate(actor, 120)
		draft.ApprovedAt = &now
		draft.UpdatedAt = now
		approved = *draft
		appendAudit(st, now, actor, "draft.approved", draft.ID,
			"approved for sending to "+draft.RecipientEmail+" via "+firstNonEmpty(draft.Provider, "provider chosen at send time"))
		return nil
	})
	if err != nil {
		return Draft{}, err
	}
	return approved, nil
}

func renderDraft(opp Opportunity, contact Contact, in DraftInput) (string, string) {
	name := strings.TrimSpace(contact.Name)
	if name == "" {
		name = strings.Split(contact.Email, "@")[0]
	}
	industry := strings.TrimSpace(opp.Industry)
	if industry == "" {
		industry = "your sector"
	}
	sender := in.SenderName
	role := in.SenderRole
	org := in.SenderOrganization

	var subject, intro, value, ask string
	overlap := benefitSentence(opp)
	switch in.Approach {
	case ApproachPartnership:
		subject = fmt.Sprintf("Partnership idea: %s and %s", opp.Organization, org)
		intro = fmt.Sprintf("I'm %s, %s at %s. We're looking for a small number of organizations to build long-term partnerships with, and %s came up because of %s.", sender, role, org, opp.Organization, industry)
		value = overlap + " " + productLine()
		ask = "Would you be open to a short conversation about whether a partnership is worth exploring, or is there someone better placed to judge that?"
	case ApproachInvestment:
		subject = fmt.Sprintf("Introduction for %s — %s", opp.Organization, org)
		intro = fmt.Sprintf("I'm %s, %s at %s. I'm reaching out because of %s's focus on %s.", sender, role, org, opp.Organization, investorFocus(opp))
		value = productLine() + " " + overlap
		ask = "I'm not asking for a commitment here. If this fits your investment focus, would a brief introductory call make sense? If not, I'd be grateful for a pointer to the right person."
	case ApproachIntegration:
		subject = fmt.Sprintf("Integration between %s and %s", opp.Organization, org)
		intro = fmt.Sprintf("I'm %s, %s at %s. I'm writing about a possible technical integration between %s and ISI's connection layer.", sender, role, org, opp.Organization)
		value = productLine() + " " + overlap
		ask = "Would a technical conversation with the right person on your side be useful? I can share the connection model and what an integration would need from both sides."
	case ApproachBusinessDev:
		subject = fmt.Sprintf("Commercial conversation — %s and %s", opp.Organization, org)
		intro = fmt.Sprintf("I'm %s, %s at %s. I'd like to understand whether there is a commercial relationship worth building between %s and ISI.", sender, role, org, opp.Organization)
		value = overlap + " " + productLine()
		ask = "Would a 20-minute call next week be useful to compare priorities?"
	case ApproachFollowUp:
		subject = fmt.Sprintf("Following up — %s and %s", opp.Organization, org)
		intro = fmt.Sprintf("I'm %s, %s at %s, following up on my earlier note about %s.", sender, role, org, opp.Organization)
		value = "I don't want to add noise to your inbox, so I'll keep this short. " + overlap
		ask = "Is this still worth a conversation, or should I close the loop for now? Either answer is useful."
	case ApproachMeeting:
		subject = fmt.Sprintf("Meeting request — %s and %s", opp.Organization, org)
		intro = fmt.Sprintf("I'm %s, %s at %s. I'd like to request a short meeting about %s.", sender, role, org, industry)
		value = productLine() + " " + overlap
		ask = "Would a 20-minute call in the next two weeks work for you?"
	case ApproachCollaboration:
		subject = fmt.Sprintf("Collaboration proposal — %s and %s", opp.Organization, org)
		intro = fmt.Sprintf("I'm %s, %s at %s. I'd like to propose a collaboration with %s rather than a straightforward vendor relationship.", sender, role, org, opp.Organization)
		value = productLine() + " " + overlap
		ask = "Would it be useful to sketch what a joint piece of work could look like before either side commits to anything?"
	default:
		subject = fmt.Sprintf("Introduction — %s and %s", org, opp.Organization)
		intro = fmt.Sprintf("I'm %s, %s at %s. I'm writing because %s works in %s, and I think there may be a useful conversation between our teams.", sender, role, org, opp.Organization, industry)
		value = productLine() + " " + overlap
		ask = "Would a 20-minute call in the next two weeks be useful to compare notes?"
	}

	paragraphs := []string{greeting(in.Tone, name), intro, value}
	if extra := strings.TrimSpace(in.Context); extra != "" {
		paragraphs = append(paragraphs, truncate(extra, 1200))
	}
	paragraphs = append(paragraphs, ask, closing(in.Tone)+"\n"+sender+"\n"+role+", "+org)
	return subject, strings.Join(paragraphs, "\n\n")
}

func productLine() string {
	return "ISI is building one interface to many independent AI systems, with explicit connection methods and honest verification instead of simulated access."
}

func benefitSentence(opp Opportunity) string {
	if len(opp.MutualBenefits) == 0 {
		return "I'd rather learn where your priorities are than assume them."
	}
	items := opp.MutualBenefits
	if len(items) > 3 {
		items = items[:3]
	}
	cleaned := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item != "" {
			cleaned = append(cleaned, strings.TrimSuffix(item, "."))
		}
	}
	if len(cleaned) == 0 {
		return "I'd rather learn where your priorities are than assume them."
	}
	return "Where I see potential overlap: " + strings.Join(cleaned, "; ") + ". These are our assessment, not established facts."
}

func investorFocus(opp Opportunity) string {
	if strings.TrimSpace(opp.Industry) != "" {
		return opp.Industry
	}
	return "its work"
}

func categoryReason(category Category) string {
	switch category {
	case CategoryInvestor:
		return "investment focus"
	case CategoryTechnologyPartnership, CategoryAIEcosystem:
		return "technology and ecosystem work"
	case CategoryReseller:
		return "distribution"
	case CategoryEnterpriseCustomer:
		return "enterprise adoption"
	case CategoryCommunity:
		return "community work"
	default:
		return "partnership work"
	}
}

func greeting(tone Tone, name string) string {
	first := strings.Fields(name)
	if len(first) > 0 {
		name = first[0]
	}
	switch tone {
	case ToneFormal:
		return "Dear " + name + ","
	case ToneFriendly, ToneDirect:
		return "Hi " + name + ","
	default:
		return "Hello " + name + ","
	}
}

func closing(tone Tone) string {
	switch tone {
	case ToneFormal:
		return "Kind regards,"
	case ToneFriendly:
		return "Best,"
	case ToneDirect:
		return "Thanks,"
	default:
		return "Best regards,"
	}
}

func complianceFooter(in DraftInput) string {
	return "--\nSent by " + in.SenderName + " (" + in.SenderOrganization + ") after human review. " +
		"If you would prefer not to hear from us again, reply \"unsubscribe\" and we will not contact you again."
}

func ensureUnsubscribe(body, footer string) string {
	if strings.Contains(strings.ToLower(body), "unsubscribe") {
		return strings.TrimSpace(body)
	}
	return strings.TrimSpace(body) + "\n\n" + footer
}

type refinedDraft struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

func (s *Service) refineDraft(ctx context.Context, opp Opportunity, contact Contact, in DraftInput, subject, body string) (string, string, string, error) {
	facts := []string{
		"Organization: " + opp.Organization,
		"Category: " + string(opp.Category),
	}
	if opp.Industry != "" {
		facts = append(facts, "Industry: "+opp.Industry)
	}
	if len(opp.MutualBenefits) > 0 {
		facts = append(facts, "Documented overlap assessment: "+strings.Join(opp.MutualBenefits, "; "))
	}
	if opp.CommercialValue != "" {
		facts = append(facts, "Commercial assessment: "+opp.CommercialValue)
	}
	facts = append(facts, "Recipient: "+contact.Name)
	if contact.Role != "" {
		facts = append(facts, "Recipient role: "+contact.Role)
	}
	facts = append(facts, "Sender: "+in.SenderName+", "+in.SenderRole+", "+in.SenderOrganization)

	prompt := "Rewrite this outreach email so it reads naturally and is specific to the recipient. " +
		"Use a " + string(in.Tone) + " tone and at most 220 words.\n" +
		"Keep every factual claim that is already in the draft, and add none: do not invent metrics, funding, customers, partnerships, names or email addresses.\n" +
		"Do not add an unsubscribe sentence; it is appended by the system.\n" +
		"Return strict JSON only: {\"subject\":\"...\",\"body\":\"...\"}\n\n" +
		"Facts you may use:\n- " + strings.Join(facts, "\n- ") + "\n\nDraft subject: " + subject + "\nDraft body:\n" + body

	answer, err := s.reasoner.Complete(ctx, prompt)
	if err != nil {
		return "", "", "", err
	}
	raw, ok := extractJSON(answer)
	if !ok {
		return "", "", "", fmt.Errorf("model answer contained no JSON object")
	}
	var refined refinedDraft
	if err := json.Unmarshal([]byte(raw), &refined); err != nil {
		return "", "", "", fmt.Errorf("model answer was not the requested JSON: %v", err)
	}
	refined.Subject = strings.TrimSpace(refined.Subject)
	refined.Body = strings.TrimSpace(refined.Body)
	if refined.Subject == "" || len(refined.Subject) > 200 {
		return "", "", "", fmt.Errorf("model subject was empty or too long")
	}
	if len(refined.Body) < 80 || len(refined.Body) > s.limits.MaxDraftLength {
		return "", "", "", fmt.Errorf("model body was outside the accepted length")
	}
	if strings.Contains(refined.Body, "{{") || strings.Contains(refined.Body, "[Your") {
		return "", "", "", fmt.Errorf("model left an unfilled template placeholder")
	}
	return refined.Subject, refined.Body, s.reasoner.Name(), nil
}

func findOpportunity(st *state, opportunityID, contactID string) (Opportunity, Contact, error) {
	for index := range st.Opportunities {
		if st.Opportunities[index].ID != opportunityID {
			continue
		}
		opportunity := cloneOpportunity(st.Opportunities[index])
		for _, contact := range opportunity.Contacts {
			if contact.ID == contactID {
				return opportunity, contact, nil
			}
		}
		return Opportunity{}, Contact{}, fmt.Errorf("%w: contact %q on opportunity %q", ErrNotFound, contactID, opportunityID)
	}
	return Opportunity{}, Contact{}, fmt.Errorf("%w: opportunity %q", ErrNotFound, opportunityID)
}

func draftIndex(st *state, id string) int {
	for index := range st.Drafts {
		if st.Drafts[index].ID == id {
			return index
		}
	}
	return -1
}

func suppressedBy(st *state, email, website string) bool {
	email = normalizeEmail(email)
	domain := domainOfEmail(email)
	for _, entry := range st.Suppressions {
		switch entry.Kind {
		case "email":
			if normalizeEmail(entry.Value) == email {
				return true
			}
		case "domain":
			if domain != "" && normalizeEmail(entry.Value) == domain {
				return true
			}
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
