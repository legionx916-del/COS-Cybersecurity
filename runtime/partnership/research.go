package partnership

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Research methods are recorded verbatim so a reader can tell whether a claim
// came from an AI-assisted reading of public sources or only from the operator.
const (
	MethodAIAssisted   = "ai-assisted+public-sources"
	MethodOperatorOnly = "operator-supplied"
)

// ResearchContactInput is a person the operator supplies. A source is required:
// the pipeline will not carry a contact that nobody can attribute.
type ResearchContactInput struct {
	Name   string `json:"name"`
	Role   string `json:"role,omitempty"`
	Email  string `json:"email,omitempty"`
	Source string `json:"source"`
}

// ResearchInput describes one organization to analyze.
type ResearchInput struct {
	Organization string                 `json:"organization"`
	Website      string                 `json:"website,omitempty"`
	Industry     string                 `json:"industry,omitempty"`
	Category     Category               `json:"category,omitempty"`
	Notes        string                 `json:"notes,omitempty"`
	Sources      []string               `json:"sources,omitempty"`
	Contacts     []ResearchContactInput `json:"contacts,omitempty"`
}

// ResearchResult is a proposal, not a saved record. The operator reviews it and
// only AcceptResearch writes anything to the pipeline.
type ResearchResult struct {
	Organization    string          `json:"organization"`
	Website         string          `json:"website,omitempty"`
	Analysis        Opportunity     `json:"analysis"`
	Method          string          `json:"method"`
	Backend         string          `json:"backend,omitempty"`
	Sources         []FetchedSource `json:"sources,omitempty"`
	Warnings        []string        `json:"warnings,omitempty"`
	DroppedContacts []string        `json:"dropped_contacts,omitempty"`
	AIFailed        bool            `json:"ai_failed"`
	GeneratedAt     time.Time       `json:"generated_at"`
}

type aiResearchPayload struct {
	Summary            string     `json:"summary"`
	Industry           string     `json:"industry"`
	Compatibility      int        `json:"compatibility"`
	CompatibilityBasis string     `json:"compatibility_basis"`
	MutualBenefits     []string   `json:"mutual_benefits"`
	CommercialValue    string     `json:"commercial_value"`
	Confidence         string     `json:"confidence"`
	Evidence           []Evidence `json:"evidence"`
	// Contacts is parsed only to detect and reject model-invented people.
	Contacts []ResearchContactInput `json:"contacts"`
}

// Research analyzes one organization. It fetches only the sources the operator
// names, and every claim the AI returns must cite one of them.
func (s *Service) Research(ctx context.Context, in ResearchInput) (ResearchResult, error) {
	in.Organization = strings.TrimSpace(in.Organization)
	if in.Organization == "" {
		return ResearchResult{}, fmt.Errorf("%w: organization is required", ErrInvalidRequest)
	}
	if len(in.Organization) > 200 {
		return ResearchResult{}, fmt.Errorf("%w: organization exceeds 200 characters", ErrInvalidRequest)
	}
	category := in.Category
	if category == "" {
		category = CategoryStrategicPartnership
	}
	if !category.Valid() {
		return ResearchResult{}, fmt.Errorf("%w: unknown outreach category %q", ErrInvalidRequest, category)
	}
	if len(in.Sources) > 4 {
		return ResearchResult{}, fmt.Errorf("%w: at most 4 public sources can be reviewed per organization", ErrInvalidRequest)
	}

	result := ResearchResult{
		Organization: in.Organization,
		Website:      strings.TrimSpace(in.Website),
		Method:       MethodOperatorOnly,
		GeneratedAt:  s.now(),
	}

	var sourceText []string
	allowed := map[string]bool{}
	for _, raw := range in.Sources {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		source, err := s.fetcher.Fetch(ctx, raw)
		if err != nil {
			result.Warnings = append(result.Warnings, "source not read: "+raw+" ("+err.Error()+")")
			continue
		}
		result.Sources = append(result.Sources, source)
		allowed[source.URL] = true
		if source.Excerpt != "" {
			excerpt := source.Excerpt
			if len(excerpt) > 1500 {
				excerpt = excerpt[:1500]
			}
			sourceText = append(sourceText, source.URL+"\n"+source.Title+"\n"+excerpt)
		}
	}

	contacts, dropped, contactWarnings := normalizeResearchContacts(in.Contacts)
	result.DroppedContacts = dropped
	result.Warnings = append(result.Warnings, contactWarnings...)

	analysis := Opportunity{
		Organization:   in.Organization,
		Website:        strings.TrimSpace(in.Website),
		Industry:       strings.TrimSpace(in.Industry),
		Category:       category,
		Stage:          StageIdentified,
		Confidence:     "unverified",
		ResearchMethod: MethodOperatorOnly,
		Notes:          strings.TrimSpace(in.Notes),
		Contacts:       contacts,
	}
	if len(contacts) == 0 {
		result.Warnings = append(result.Warnings, "no attributable contact was supplied; outreach cannot be drafted for this organization")
	}

	if s.reasoner != nil {
		payload, backend, aiWarnings, err := s.runAIResearch(ctx, in, category, sourceText, allowed)
		if err != nil {
			result.AIFailed = true
			result.Warnings = append(result.Warnings, "AI research unavailable: "+RedactText(err.Error()))
		} else {
			analysis = mergeResearch(analysis, payload)
			analysis.ResearchMethod = MethodAIAssisted
			result.Method = MethodAIAssisted
			result.Backend = backend
			result.Warnings = append(result.Warnings, aiWarnings...)
		}
	}

	if len(analysis.MutualBenefits) == 0 {
		result.Warnings = append(result.Warnings, "no mutual benefit is documented yet; drafts will avoid commercial claims")
	}
	analysis.Warnings = append([]string(nil), result.Warnings...)
	analysis.CreatedAt = result.GeneratedAt
	analysis.UpdatedAt = result.GeneratedAt
	result.Analysis = analysis
	return result, nil
}

func normalizeResearchContacts(inputs []ResearchContactInput) ([]Contact, []string, []string) {
	contacts := make([]Contact, 0, len(inputs))
	dropped := []string{}
	warnings := []string{}
	seen := map[string]bool{}
	for _, in := range inputs {
		name := strings.TrimSpace(in.Name)
		role := strings.TrimSpace(in.Role)
		email := normalizeEmail(in.Email)
		source := strings.TrimSpace(in.Source)
		label := name
		if label == "" {
			label = email
		}
		if name == "" && email == "" {
			warnings = append(warnings, "a contact entry had neither a name nor an email and was ignored")
			continue
		}
		if source == "" {
			dropped = append(dropped, label+" (no source)")
			continue
		}
		if email != "" && !validEmail(email) {
			dropped = append(dropped, label+" (invalid email)")
			continue
		}
		key := email
		if key == "" {
			key = strings.ToLower(name) + "|" + strings.ToLower(role)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		contacts = append(contacts, Contact{
			Name:     name,
			Role:     role,
			Email:    email,
			Source:   source,
			Verified: true,
			Consent:  ConsentUnknown,
		})
	}
	return contacts, dropped, warnings
}

func (s *Service) runAIResearch(ctx context.Context, in ResearchInput, category Category, sources []string, allowed map[string]bool) (aiResearchPayload, string, []string, error) {
	prompt := buildResearchPrompt(in, category, sources)
	answer, err := s.reasoner.Complete(ctx, prompt)
	if err != nil {
		return aiResearchPayload{}, s.reasoner.Name(), nil, err
	}
	raw, ok := extractJSON(answer)
	if !ok {
		return aiResearchPayload{}, s.reasoner.Name(), nil, fmt.Errorf("model answer contained no JSON object")
	}
	var payload aiResearchPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return aiResearchPayload{}, s.reasoner.Name(), nil, fmt.Errorf("model answer was not the requested JSON: %v", err)
	}

	warnings := []string{}
	if len(payload.Contacts) > 0 {
		warnings = append(warnings, fmt.Sprintf("the model proposed %d contact(s); they were discarded because contacts must come from a public source supplied by the operator", len(payload.Contacts)))
	}
	evidence := make([]Evidence, 0, len(payload.Evidence))
	for _, item := range payload.Evidence {
		claim := strings.TrimSpace(item.Claim)
		source := strings.TrimSpace(item.Source)
		if claim == "" {
			continue
		}
		if source == "" {
			warnings = append(warnings, "an unsourced claim was discarded: "+truncate(claim, 120))
			continue
		}
		if source != "operator-provided" && !allowed[source] {
			warnings = append(warnings, "a claim cited a source that was not reviewed and was discarded: "+truncate(claim, 120))
			continue
		}
		now := s.now()
		evidence = append(evidence, Evidence{Claim: claim, Source: source, RetrievedAt: &now})
		if len(evidence) >= 20 {
			break
		}
	}
	payload.Evidence = evidence
	if payload.Compatibility < 0 {
		payload.Compatibility = 0
	}
	if payload.Compatibility > 100 {
		payload.Compatibility = 100
	}
	return payload, s.reasoner.Name(), warnings, nil
}

func buildResearchPrompt(in ResearchInput, category Category, sources []string) string {
	var b strings.Builder
	b.WriteString("You are the ISI partnership analyst. Analyze exactly one organization using ONLY the facts below.\n")
	b.WriteString("Never invent contacts, email addresses, funding, customers, partners, revenue or metrics. Do not guess an email address.\n\n")
	b.WriteString("Organization: " + in.Organization + "\n")
	if in.Website != "" {
		b.WriteString("Website: " + in.Website + "\n")
	}
	if in.Industry != "" {
		b.WriteString("Industry (operator supplied): " + in.Industry + "\n")
	}
	b.WriteString("Outreach category: " + string(category) + "\n")
	if in.Notes != "" {
		b.WriteString("Operator notes: " + truncate(in.Notes, 1500) + "\n")
	}
	if len(sources) == 0 {
		b.WriteString("Public sources: none supplied. Use only the operator-supplied facts above.\n")
	} else {
		b.WriteString("Public source extracts (each begins with its URL):\n")
		for _, source := range sources {
			b.WriteString("---\n" + source + "\n")
		}
	}
	b.WriteString("\nReturn strict JSON only with these keys:\n")
	b.WriteString(`{"summary":"<=400 chars","industry":"","compatibility":0,"compatibility_basis":"","mutual_benefits":[""],"commercial_value":"<=240 chars","confidence":"low|medium|high","evidence":[{"claim":"","source":""}]}`)
	b.WriteString("\nRules: each evidence source must be one of the source URLs above or \"operator-provided\". ")
	b.WriteString("Omit anything not supported. Do not return contacts or email addresses. ")
	b.WriteString("compatibility is an integer 0-100 and compatibility_basis must explain the score. ")
	b.WriteString("At most 5 mutual_benefits, each a reasoned possibility rather than an asserted fact. Output JSON only.")
	return b.String()
}

func mergeResearch(base Opportunity, payload aiResearchPayload) Opportunity {
	if summary := strings.TrimSpace(payload.Summary); summary != "" {
		base.Summary = truncate(summary, 2000)
	}
	if industry := strings.TrimSpace(payload.Industry); industry != "" {
		if base.Industry == "" {
			base.Industry = truncate(industry, 120)
		}
	}
	base.Compatibility = payload.Compatibility
	base.CompatibilityBasis = truncate(strings.TrimSpace(payload.CompatibilityBasis), 300)
	for _, benefit := range payload.MutualBenefits {
		benefit = strings.TrimSpace(benefit)
		if benefit == "" {
			continue
		}
		base.MutualBenefits = append(base.MutualBenefits, truncate(benefit, 300))
		if len(base.MutualBenefits) >= 5 {
			break
		}
	}
	base.CommercialValue = truncate(strings.TrimSpace(payload.CommercialValue), 500)
	base.Evidence = payload.Evidence
	base.Confidence = normalizeConfidence(payload.Confidence, len(payload.Evidence))
	if len(payload.Evidence) == 0 && base.CompatibilityBasis == "" {
		base.CompatibilityBasis = "no cited evidence; the score is an unverified assessment"
	}
	return base
}

func normalizeConfidence(value string, evidenceCount int) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "high":
		value = "high"
	case "medium":
		value = "medium"
	case "low":
		value = "low"
	default:
		value = "unverified"
	}
	if evidenceCount == 0 && value != "unverified" {
		value = "low"
	}
	return value
}

// AcceptResearch writes a reviewed proposal into the pipeline. It re-sanitises
// everything, so a client cannot inject an unsourced contact or an inflated
// confidence by editing the JSON in between.
func (s *Service) AcceptResearch(result ResearchResult, actor string) (Opportunity, bool, error) {
	organization := strings.TrimSpace(result.Organization)
	if organization == "" {
		organization = strings.TrimSpace(result.Analysis.Organization)
	}
	if organization == "" {
		return Opportunity{}, false, fmt.Errorf("%w: organization is required", ErrInvalidRequest)
	}
	category := result.Analysis.Category
	if category == "" {
		category = CategoryStrategicPartnership
	}
	if !category.Valid() {
		return Opportunity{}, false, fmt.Errorf("%w: unknown outreach category %q", ErrInvalidRequest, category)
	}

	now := s.now()
	accepted := Opportunity{
		Organization:       truncate(organization, 200),
		Website:            sanitizeWebsite(result.Analysis.Website),
		Industry:           truncate(strings.TrimSpace(result.Analysis.Industry), 120),
		Category:           category,
		Stage:              StageIdentified,
		Summary:            truncate(strings.TrimSpace(result.Analysis.Summary), 2000),
		Compatibility:      clampScore(result.Analysis.Compatibility),
		CompatibilityBasis: truncate(strings.TrimSpace(result.Analysis.CompatibilityBasis), 300),
		CommercialValue:    truncate(strings.TrimSpace(result.Analysis.CommercialValue), 500),
		Confidence:         normalizeConfidence(result.Analysis.Confidence, len(result.Analysis.Evidence)),
		ResearchMethod:     MethodOperatorOnly,
		Notes:              truncate(strings.TrimSpace(result.Analysis.Notes), 2000),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if result.Method == MethodAIAssisted && strings.TrimSpace(result.Backend) != "" {
		accepted.ResearchMethod = MethodAIAssisted
	}
	accepted.MutualBenefits = sanitizeList(result.Analysis.MutualBenefits, 8, 300)
	accepted.Evidence = sanitizeEvidence(result.Analysis.Evidence, now)
	accepted.Warnings = sanitizeList(result.Analysis.Warnings, 20, 400)
	for _, source := range result.Sources {
		accepted.Warnings = append(accepted.Warnings, "reviewed source: "+source.URL)
	}
	if len(accepted.Warnings) > 30 {
		accepted.Warnings = accepted.Warnings[:30]
	}

	contacts := make([]Contact, 0, len(result.Analysis.Contacts))
	for _, contact := range result.Analysis.Contacts {
		name := strings.TrimSpace(contact.Name)
		email := normalizeEmail(contact.Email)
		source := strings.TrimSpace(contact.Source)
		if source == "" || (name == "" && email == "") {
			continue
		}
		if email != "" && !validEmail(email) {
			continue
		}
		if len(contacts) >= 20 {
			break
		}
		contacts = append(contacts, Contact{
			Name:      truncate(name, 160),
			Role:      truncate(strings.TrimSpace(contact.Role), 160),
			Email:     email,
			Source:    truncate(source, 500),
			Verified:  true,
			Consent:   ConsentUnknown,
			CreatedAt: now,
		})
	}
	accepted.Contacts = contacts

	var (
		created  = false
		existing Opportunity
	)
	err := s.store.Update(func(st *state) error {
		for index := range st.Opportunities {
			if strings.EqualFold(st.Opportunities[index].Organization, accepted.Organization) {
				existing = cloneOpportunity(st.Opportunities[index])
				return nil
			}
		}
		accepted.ID = newID("opp")
		for index := range accepted.Contacts {
			accepted.Contacts[index].ID = newID("con")
			accepted.Contacts[index].OpportunityID = accepted.ID
		}
		st.Opportunities = append(st.Opportunities, cloneOpportunity(accepted))
		appendAudit(st, now, actor, "opportunity.accepted", accepted.ID,
			fmt.Sprintf("%s (%s) accepted from %s research", accepted.Organization, accepted.Category, accepted.ResearchMethod))
		created = true
		return nil
	})
	if err != nil {
		return Opportunity{}, false, err
	}
	if !created {
		return existing, false, nil
	}
	return cloneOpportunity(accepted), true, nil
}

func sanitizeWebsite(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	return truncate(value, 500)
}

func sanitizeEvidence(items []Evidence, now time.Time) []Evidence {
	out := make([]Evidence, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		claim := strings.TrimSpace(item.Claim)
		source := strings.TrimSpace(item.Source)
		if claim == "" || source == "" {
			continue
		}
		key := strings.ToLower(claim) + "|" + strings.ToLower(source)
		if seen[key] {
			continue
		}
		seen[key] = true
		retrieved := now
		if item.RetrievedAt != nil {
			retrieved = *item.RetrievedAt
		}
		out = append(out, Evidence{Claim: truncate(claim, 500), Source: truncate(source, 500), RetrievedAt: &retrieved})
		if len(out) >= 20 {
			break
		}
	}
	return out
}

func sanitizeList(items []string, max int, maxLen int) []string {
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key := strings.ToLower(item)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, truncate(item, maxLen))
		if len(out) >= max {
			break
		}
	}
	return out
}

func clampScore(value int) int {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return strings.TrimSpace(value[:max]) + "…"
}

func cloneOpportunity(in Opportunity) Opportunity {
	out := in
	out.Contacts = append([]Contact(nil), in.Contacts...)
	out.MutualBenefits = append([]string(nil), in.MutualBenefits...)
	out.Evidence = append([]Evidence(nil), in.Evidence...)
	out.Warnings = append([]string(nil), in.Warnings...)
	return out
}
