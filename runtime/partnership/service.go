package partnership

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Limits are the safety rails around sending.
type Limits struct {
	DailySendLimit  int
	DuplicateWindow time.Duration
	MaxDraftLength  int
}

// Service is the Partnership & Outreach Intelligence module. It owns the
// records, the approval gate and the provider adapters; it has no global state.
type Service struct {
	store      Store
	providers  map[string]EmailProvider
	reasoner   Reasoner
	fetcher    *Fetcher
	now        func() time.Time
	limits     Limits
	httpClient *http.Client
}

// Option configures a Service.
type Option func(*Service)

// WithStore attaches a record store (encrypted file or memory).
func WithStore(store Store) Option { return func(s *Service) { s.store = store } }

// WithReasoner attaches the AI backend used for research and refinement.
func WithReasoner(reasoner Reasoner) Option { return func(s *Service) { s.reasoner = reasoner } }

// WithClock overrides time for deterministic tests.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithFetcher overrides the public-source fetcher.
func WithFetcher(fetcher *Fetcher) Option { return func(s *Service) { s.fetcher = fetcher } }

// WithLimits overrides the default sending limits.
func WithLimits(limits Limits) Option { return func(s *Service) { s.limits = limits } }

// WithHTTPClient sets the client used by provider adapters.
func WithHTTPClient(client *http.Client) Option { return func(s *Service) { s.httpClient = client } }

// WithProvider adds or replaces one email adapter (used by tests and by
// deployments that ship their own integration).
func WithProvider(provider EmailProvider) Option {
	return func(s *Service) {
		if s.providers == nil {
			s.providers = map[string]EmailProvider{}
		}
		s.providers[provider.Name()] = provider
	}
}

// NewService builds the module with the registered email adapters.
func NewService(opts ...Option) *Service {
	s := &Service{now: func() time.Time { return time.Now().UTC() }}
	for _, opt := range opts {
		opt(s)
	}
	if s.httpClient == nil {
		s.httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	if s.fetcher == nil {
		s.fetcher = NewFetcherWithClient(s.httpClient, false)
	}
	if s.providers == nil {
		s.providers = map[string]EmailProvider{}
	}
	for _, name := range RegisteredEmailProviders() {
		if _, exists := s.providers[name]; exists {
			continue
		}
		if provider, ok := newEmailProvider(name, s.httpClient); ok {
			s.providers[name] = provider
		}
	}
	if s.store == nil {
		s.store = NewMemStore()
	}
	if s.now == nil {
		s.now = func() time.Time { return time.Now().UTC() }
	}
	if s.limits.DailySendLimit <= 0 {
		s.limits.DailySendLimit = 20
	}
	if s.limits.DuplicateWindow <= 0 {
		s.limits.DuplicateWindow = 30 * 24 * time.Hour
	}
	if s.limits.MaxDraftLength <= 0 {
		s.limits.MaxDraftLength = 6000
	}
	return s
}

// Store exposes the record store for tests and embedding.
func (s *Service) Store() Store { return s.store }

// Limits returns the active safety rails.
func (s *Service) Limits() Limits { return s.limits }

// Opportunities lists every record, newest first.
func (s *Service) Opportunities() ([]Opportunity, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := make([]Opportunity, 0, len(snapshot.Opportunities))
	for _, opportunity := range snapshot.Opportunities {
		out = append(out, cloneOpportunity(opportunity))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Opportunity returns one record by id.
func (s *Service) Opportunity(id string) (Opportunity, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Opportunity{}, err
	}
	for _, opportunity := range snapshot.Opportunities {
		if opportunity.ID == id {
			return cloneOpportunity(opportunity), nil
		}
	}
	return Opportunity{}, fmt.Errorf("%w: opportunity %q", ErrNotFound, id)
}

// UpdateStage moves an opportunity through the pipeline.
func (s *Service) UpdateStage(id string, stage Stage, actor string) (Opportunity, error) {
	if !stage.Valid() {
		return Opportunity{}, fmt.Errorf("%w: unknown stage %q", ErrInvalidRequest, stage)
	}
	now := s.now()
	var updated Opportunity
	err := s.store.Update(func(st *state) error {
		for index := range st.Opportunities {
			if st.Opportunities[index].ID != id {
				continue
			}
			st.Opportunities[index].Stage = stage
			st.Opportunities[index].UpdatedAt = now
			updated = cloneOpportunity(st.Opportunities[index])
			appendAudit(st, now, actor, "opportunity.stage_changed", id, "stage set to "+string(stage))
			return nil
		}
		return fmt.Errorf("%w: opportunity %q", ErrNotFound, id)
	})
	if err != nil {
		return Opportunity{}, err
	}
	return updated, nil
}

// Drafts lists every draft, newest first.
func (s *Service) Drafts() ([]Draft, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]Draft(nil), snapshot.Drafts...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// SendInput selects the approved draft and the authorized mailbox.
type SendInput struct {
	DraftID  string `json:"draft_id"`
	Provider string `json:"provider,omitempty"`
	Actor    string `json:"actor,omitempty"`
}

// Send delivers an approved draft. It refuses anything that is not approved,
// suppressed, duplicated or over the daily limit.
func (s *Service) Send(ctx context.Context, in SendInput) (SendResult, error) {
	draftID := strings.TrimSpace(in.DraftID)
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return SendResult{}, err
	}
	index := draftIndex(snapshot, draftID)
	if index < 0 {
		return SendResult{}, fmt.Errorf("%w: draft %q", ErrNotFound, draftID)
	}
	draft := snapshot.Drafts[index]
	if draft.Status != DraftApproved || draft.ApprovedAt == nil || strings.TrimSpace(draft.ApprovedBy) == "" {
		s.auditRefusal(draft.ID, in.Actor, "not approved (status "+string(draft.Status)+")")
		return SendResult{Draft: draft}, fmt.Errorf("%w: draft %q is %s; a named human must approve it first", ErrApprovalRequired, draft.ID, draft.Status)
	}

	providerName := strings.ToLower(strings.TrimSpace(in.Provider))
	if providerName == "" {
		providerName = strings.ToLower(strings.TrimSpace(draft.Provider))
	}
	if providerName == "" {
		s.auditRefusal(draft.ID, in.Actor, "no email provider selected")
		return SendResult{Draft: draft}, fmt.Errorf("%w: choose gmail, outlook or smtp for this message", ErrProviderMissing)
	}
	provider, ok := s.providers[providerName]
	if !ok {
		s.auditRefusal(draft.ID, in.Actor, "no adapter for "+providerName)
		return SendResult{Draft: draft}, fmt.Errorf("%w: no adapter for %q (registered: %s)", ErrProviderMissing, providerName, strings.Join(RegisteredEmailProviders(), ", "))
	}
	account, ok := snapshot.Accounts[providerName]
	if !ok || !usableAccount(providerName, account) {
		s.auditRefusal(draft.ID, in.Actor, providerName+" has no authorized mailbox")
		return SendResult{Draft: draft}, fmt.Errorf("%w: %s has no authorized mailbox; connect one first", ErrProviderMissing, providerName)
	}
	if suppressedBy(snapshot, draft.RecipientEmail, "") {
		s.auditRefusal(draft.ID, in.Actor, "recipient is suppressed")
		return SendResult{Draft: draft}, fmt.Errorf("%w: %s is on the do-not-contact list", ErrSuppressed, draft.RecipientEmail)
	}
	if !strings.Contains(strings.ToLower(draft.Body), "unsubscribe") {
		s.auditRefusal(draft.ID, in.Actor, "message has no unsubscribe instruction")
		return SendResult{Draft: draft}, fmt.Errorf("%w: the message has no unsubscribe instruction", ErrInvalidRequest)
	}

	now := s.now()
	for _, other := range snapshot.Drafts {
		if other.ID == draft.ID || other.OpportunityID != draft.OpportunityID {
			continue
		}
		if other.RecipientEmail != draft.RecipientEmail {
			continue
		}
		if other.Status != DraftSent && other.Status != DraftReplied {
			continue
		}
		if other.SentAt == nil || now.Sub(*other.SentAt) < s.limits.DuplicateWindow {
			s.auditRefusal(draft.ID, in.Actor, "duplicate of "+other.ID)
			return SendResult{Draft: draft}, fmt.Errorf("%w: %s at this organization already received outreach (%s, %s)", ErrDuplicateOutreach, draft.RecipientEmail, other.ID, other.Status)
		}
	}

	sentToday := 0
	for _, other := range snapshot.Drafts {
		if other.Provider == providerName && other.SentAt != nil && sameUTCDay(*other.SentAt, now) {
			sentToday++
		}
	}
	if sentToday >= s.limits.DailySendLimit {
		s.auditRefusal(draft.ID, in.Actor, fmt.Sprintf("daily limit %d reached for %s", s.limits.DailySendLimit, providerName))
		return SendResult{Draft: draft}, fmt.Errorf("%w: %d messages already sent today via %s (limit %d)", ErrLimitReached, sentToday, providerName, s.limits.DailySendLimit)
	}

	receipt, sendErr := provider.Send(ctx, &account, OutgoingMessage{
		To:      draft.RecipientEmail,
		ToName:  draft.RecipientName,
		From:    account.Account,
		Subject: draft.Subject,
		Body:    draft.Body,
	})
	// A token refresh during the attempt is persisted even when sending failed.
	s.persistAccount(providerName, account)

	if sendErr != nil {
		_ = s.store.Update(func(st *state) error {
			appendAudit(st, s.now(), firstNonEmpty(in.Actor, "operator"), "draft.send_failed", draft.ID,
				fmt.Sprintf("%s failed for %s: %s", providerName, draft.RecipientEmail, RedactText(sendErr.Error())))
			return nil
		})
		return SendResult{Draft: draft, Provider: providerName}, sendErr
	}

	now = s.now()
	var updated Draft
	err = s.store.Update(func(st *state) error {
		current := draftIndex(st, draft.ID)
		if current < 0 {
			return fmt.Errorf("%w: draft %q disappeared during sending", ErrNotFound, draft.ID)
		}
		record := &st.Drafts[current]
		if record.Status != DraftApproved {
			return fmt.Errorf("%w: draft status changed to %s during sending", ErrApprovalRequired, record.Status)
		}
		record.Status = DraftSent
		record.Provider = providerName
		record.MessageID = receipt.MessageID
		record.SentAt = &now
		record.UpdatedAt = now
		updated = *record
		for index := range st.Opportunities {
			opportunity := &st.Opportunities[index]
			if opportunity.ID != record.OpportunityID {
				continue
			}
			if opportunity.Stage == StageIdentified || opportunity.Stage == StageQualified {
				opportunity.Stage = StageContacted
			}
			opportunity.UpdatedAt = now
			for contactIndex := range opportunity.Contacts {
				if opportunity.Contacts[contactIndex].ID == record.ContactID {
					opportunity.Contacts[contactIndex].LastContactedAt = &now
				}
			}
		}
		appendAudit(st, now, firstNonEmpty(in.Actor, "operator"), "draft.sent", record.ID,
			fmt.Sprintf("%s accepted %s for %s (message %s)", providerName, record.RecipientEmail, record.OpportunityID, firstNonEmpty(receipt.MessageID, "n/a")))
		return nil
	})
	if err != nil {
		return SendResult{Draft: draft, Provider: providerName}, err
	}
	return SendResult{Draft: updated, Provider: providerName, ProviderMessageID: receipt.MessageID, Accepted: receipt.Accepted}, nil
}

func (s *Service) persistAccount(providerName string, account EmailAccount) {
	account.UpdatedAt = s.now()
	_ = s.store.Update(func(st *state) error {
		st.Accounts[providerName] = account
		return nil
	})
}

// RecordResponse records what happened after a send. A hard bounce adds the
// address to the suppression list automatically.
func (s *Service) RecordResponse(id, outcome, note, actor string) (Draft, error) {
	outcome = strings.ToLower(strings.TrimSpace(outcome))
	note = truncate(strings.TrimSpace(note), 1000)
	now := s.now()
	var updated Draft
	err := s.store.Update(func(st *state) error {
		index := draftIndex(st, id)
		if index < 0 {
			return fmt.Errorf("%w: draft %q", ErrNotFound, id)
		}
		draft := &st.Drafts[index]
		switch outcome {
		case "replied":
			draft.Status = DraftReplied
			draft.RepliedAt = &now
		case "bounced":
			draft.Status = DraftBounced
			addSuppressionLocked(st, draft.RecipientEmail, "email", "hard bounce: "+firstNonEmpty(note, "delivery failed"), actor, now)
		case "declined":
			draft.Status = DraftDeclined
		case "unsubscribed":
			addSuppressionLocked(st, draft.RecipientEmail, "email", "unsubscribe request: "+firstNonEmpty(note, "recorded by operator"), actor, now)
		default:
			return fmt.Errorf("%w: outcome must be replied, bounced, declined or unsubscribed", ErrInvalidRequest)
		}
		draft.UpdatedAt = now
		if note != "" {
			draft.Warnings = append(draft.Warnings, outcome+": "+note)
		}
		updated = *draft
		for index := range st.Opportunities {
			opportunity := &st.Opportunities[index]
			if opportunity.ID != draft.OpportunityID {
				continue
			}
			switch outcome {
			case "replied":
				if opportunity.Stage == StageContacted || opportunity.Stage == StageIdentified || opportunity.Stage == StageQualified {
					opportunity.Stage = StageEngaged
				}
			case "declined":
				opportunity.Stage = StageDeclined
			}
			opportunity.UpdatedAt = now
		}
		appendAudit(st, now, actor, "draft.response_recorded", draft.ID, outcome+" for "+draft.RecipientEmail)
		return nil
	})
	if err != nil {
		return Draft{}, err
	}
	return updated, nil
}

// AddSuppression records an unsubscribe or do-not-contact instruction.
func (s *Service) AddSuppression(value, kind, reason, actor string) (Suppression, error) {
	value = normalizeEmail(value)
	kind = strings.ToLower(strings.TrimSpace(kind))
	if value == "" {
		return Suppression{}, fmt.Errorf("%w: an email address or domain is required", ErrInvalidRequest)
	}
	if kind == "" {
		if strings.Contains(value, "@") {
			kind = "email"
		} else {
			kind = "domain"
		}
	}
	if kind != "email" && kind != "domain" {
		return Suppression{}, fmt.Errorf("%w: kind must be email or domain", ErrInvalidRequest)
	}
	if kind == "email" && !validEmail(value) {
		return Suppression{}, fmt.Errorf("%w: %q is not a valid email", ErrInvalidRequest, value)
	}
	if kind == "domain" && !strings.Contains(value, ".") {
		return Suppression{}, fmt.Errorf("%w: %q is not a valid domain", ErrInvalidRequest, value)
	}
	now := s.now()
	var created Suppression
	err := s.store.Update(func(st *state) error {
		created = addSuppressionLocked(st, value, kind, truncate(firstNonEmpty(reason, "recorded by operator"), 300), actor, now)
		return nil
	})
	if err != nil {
		return Suppression{}, err
	}
	return created, nil
}

func addSuppressionLocked(st *state, value, kind, reason, actor string, at time.Time) Suppression {
	for _, existing := range st.Suppressions {
		if existing.Kind == kind && strings.EqualFold(existing.Value, value) {
			return existing
		}
	}
	entry := Suppression{
		ID:        newID("sup"),
		Value:     value,
		Kind:      kind,
		Reason:    reason,
		CreatedBy: firstNonEmpty(actor, "operator"),
		CreatedAt: at,
	}
	st.Suppressions = append(st.Suppressions, entry)
	appendAudit(st, at, firstNonEmpty(actor, "operator"), "suppression.added", entry.ID, kind+" "+value+": "+reason)
	return entry
}

// Suppressions lists the do-not-contact entries.
func (s *Service) Suppressions() ([]Suppression, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	return append([]Suppression(nil), snapshot.Suppressions...), nil
}

// ProviderStatus is the safe provider view used by the console.
type ProviderStatus struct {
	Name         string            `json:"name"`
	Capabilities EmailCapabilities `json:"capabilities"`
	Configured   bool              `json:"configured"`
	Account      *AccountStatus    `json:"account,omitempty"`
}

// Providers lists every registered adapter and whether a mailbox is connected.
func (s *Service) Providers() ([]ProviderStatus, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := make([]ProviderStatus, 0, len(s.providers))
	for name, provider := range s.providers {
		status := ProviderStatus{Name: name, Capabilities: provider.Capabilities()}
		if account, ok := snapshot.Accounts[name]; ok {
			safe := account.status(provider.Capabilities())
			safe.Configured = usableAccount(name, account)
			status.Account = &safe
			status.Configured = safe.Configured
		}
		out = append(out, status)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SetAccount stores the mailbox authorization. Only the safe status is returned.
func (s *Service) SetAccount(name string, account EmailAccount, actor string) (AccountStatus, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	provider, ok := s.providers[name]
	if !ok {
		return AccountStatus{}, fmt.Errorf("%w: no adapter for %q (registered: %s)", ErrProviderMissing, name, strings.Join(RegisteredEmailProviders(), ", "))
	}
	account.Provider = name
	account.Account = strings.TrimSpace(account.Account)
	if account.Account == "" || !validEmail(account.Account) {
		return AccountStatus{}, fmt.Errorf("%w: the mailbox address is required so messages have a valid From header", ErrInvalidRequest)
	}
	if !usableAccount(name, account) && strings.TrimSpace(account.RefreshToken) == "" {
		return AccountStatus{}, fmt.Errorf("%w: supply an OAuth access token, a refresh token or an SMTP password", ErrInvalidRequest)
	}
	if name == "smtp" && strings.TrimSpace(account.Settings["host"]) == "" {
		return AccountStatus{}, fmt.Errorf("%w: smtp settings.host is required", ErrInvalidRequest)
	}
	now := s.now()
	if account.ConnectedAt.IsZero() {
		account.ConnectedAt = now
	}
	account.UpdatedAt = now

	err := s.store.Update(func(st *state) error {
		st.Accounts[name] = account
		appendAudit(st, now, actor, "account.authorized", name,
			fmt.Sprintf("mailbox %s stored encrypted (token %t, refresh %t, password %t)", account.Account, account.AccessToken != "", account.RefreshToken != "", account.Password != ""))
		return nil
	})
	if err != nil {
		return AccountStatus{}, err
	}
	status := account.status(provider.Capabilities())
	status.Configured = usableAccount(name, account)
	return status, nil
}

// DeleteAccount removes a mailbox authorization.
func (s *Service) DeleteAccount(name, actor string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	now := s.now()
	return s.store.Update(func(st *state) error {
		if _, ok := st.Accounts[name]; !ok {
			return fmt.Errorf("%w: %s has no stored mailbox", ErrNotFound, name)
		}
		delete(st.Accounts, name)
		appendAudit(st, now, actor, "account.removed", name, "mailbox authorization deleted")
		return nil
	})
}

// VerifyProvider performs a real connection test against the provider.
func (s *Service) VerifyProvider(ctx context.Context, name string) (ProviderVerification, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	provider, ok := s.providers[name]
	if !ok {
		return ProviderVerification{}, fmt.Errorf("%w: no adapter for %q", ErrProviderMissing, name)
	}
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return ProviderVerification{}, err
	}
	account, ok := snapshot.Accounts[name]
	if !ok {
		return ProviderVerification{}, fmt.Errorf("%w: %s has no authorized mailbox", ErrProviderMissing, name)
	}
	verification, verifyErr := provider.Verify(ctx, &account)
	s.persistAccount(name, account)
	verification.CheckedAt = s.now()
	detail := verification.Detail
	if verifyErr != nil {
		detail = RedactText(verifyErr.Error())
	}
	_ = s.store.Update(func(st *state) error {
		appendAudit(st, s.now(), "operator", "provider.verified", name,
			fmt.Sprintf("reachable=%t authenticated=%t: %s", verification.Reachable, verification.Authenticated, truncate(detail, 300)))
		return nil
	})
	if verifyErr != nil {
		return verification, verifyErr
	}
	return verification, nil
}

// RecordEvent appends one operator event to the audit trail. It exists for
// administrative actions (such as key rotation) that are not record mutations.
func (s *Service) RecordEvent(actor, action, subject, detail string) error {
	now := s.now()
	return s.store.Update(func(st *state) error {
		appendAudit(st, now, firstNonEmpty(actor, "operator"), action, subject, detail)
		return nil
	})
}

// Audit returns the append-only trail, newest first.
func (s *Service) Audit() ([]AuditEntry, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return nil, err
	}
	out := append([]AuditEntry(nil), snapshot.Audit...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// Analytics summarises the pipeline without estimating anything.
func (s *Service) Analytics() (Analytics, error) {
	snapshot, err := s.store.Snapshot()
	if err != nil {
		return Analytics{}, err
	}
	now := s.now()
	report := Analytics{
		Opportunities: len(snapshot.Opportunities),
		ByStage:       map[Stage]int{},
		ByCategory:    map[Category]int{},
		Drafts:        len(snapshot.Drafts),
		ByDraftStatus: map[DraftStatus]int{},
		Suppressed:    len(snapshot.Suppressions),
		CheckedAt:     now,
	}
	for _, opportunity := range snapshot.Opportunities {
		report.ByStage[opportunity.Stage]++
		report.ByCategory[opportunity.Category]++
	}
	for _, draft := range snapshot.Drafts {
		report.ByDraftStatus[draft.Status]++
		switch draft.Status {
		case DraftPending:
			report.PendingApproval++
		case DraftSent:
			report.Sent++
		case DraftReplied:
			report.Sent++
			report.Replied++
		case DraftBounced:
			report.Sent++
			report.Bounced++
		}
		if draft.ScheduledFor != nil && !draft.ScheduledFor.After(now) &&
			(draft.Status == DraftApproved || draft.Status == DraftPending) {
			report.FollowUpsDue++
		}
	}
	if report.Sent > 0 {
		report.ResponseRate = float64(report.Replied) / float64(report.Sent)
	}
	return report, nil
}

// RedactText strips bearer-style tokens from text before an operator sees it.
var tokenPattern = regexp.MustCompile(`(?i)\b(sk|rk|pk|ghp|github_pat|xox[bp]|aiza)[-_][A-Za-z0-9_\-]{8,}`)

// RedactText is exported so handlers can apply the same rule to provider errors.
func RedactText(text string) string {
	return tokenPattern.ReplaceAllString(text, "«redacted»")
}

// auditRefusal records a blocked send, so the trail shows attempts as well as
// successful deliveries.
func (s *Service) auditRefusal(draftID, actor, reason string) {
	_ = s.store.Update(func(st *state) error {
		appendAudit(st, s.now(), firstNonEmpty(actor, "operator"), "draft.send_refused", draftID, reason)
		return nil
	})
}

func newID(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return prefix + "_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

func appendAudit(st *state, at time.Time, actor, action, subject, detail string) {
	st.Audit = append(st.Audit, AuditEntry{
		ID:      newID("aud"),
		At:      at,
		Actor:   firstNonEmpty(actor, "operator"),
		Action:  action,
		Subject: subject,
		Detail:  truncate(RedactText(strings.TrimSpace(detail)), 600),
	})
}

// usableAccount reports whether a mailbox can attempt a delivery. A loopback
// SMTP relay accepts local mail without a credential, which is exactly how the
// integration test and a local development relay are expected to work.
func usableAccount(providerName string, account EmailAccount) bool {
	if account.Configured() {
		return true
	}
	if providerName != "smtp" {
		return false
	}
	return isLoopbackHost(account.Settings["host"]) && strings.TrimSpace(account.Settings["host"]) != ""
}

func sameUTCDay(a, b time.Time) bool {
	ay, am, ad := a.UTC().Date()
	by, bm, bd := b.UTC().Date()
	return ay == by && am == bm && ad == bd
}
