package partnership

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeProvider struct {
	name string
	sent []OutgoingMessage
	fail error
}

func (f *fakeProvider) Name() string { return f.name }

func (f *fakeProvider) Capabilities() EmailCapabilities {
	return EmailCapabilities{Send: true}
}

func (f *fakeProvider) Verify(context.Context, *EmailAccount) (ProviderVerification, error) {
	return ProviderVerification{Provider: f.name, Reachable: true, Authenticated: true, Endpoint: "memory://" + f.name}, nil
}

func (f *fakeProvider) Send(_ context.Context, _ *EmailAccount, msg OutgoingMessage) (SendReceipt, error) {
	if f.fail != nil {
		return SendReceipt{}, f.fail
	}
	f.sent = append(f.sent, msg)
	return SendReceipt{Provider: f.name, MessageID: fmt.Sprintf("msg-%d", len(f.sent)), Accepted: true}, nil
}

type fakeReasoner struct {
	answer  string
	err     error
	prompts []string
}

func (f *fakeReasoner) Name() string { return "fake-ai" }

func (f *fakeReasoner) Complete(_ context.Context, prompt string) (string, error) {
	f.prompts = append(f.prompts, prompt)
	if f.err != nil {
		return "", f.err
	}
	return f.answer, nil
}

func newTestService(t *testing.T) (*Service, *fakeProvider, *time.Time) {
	t.Helper()
	provider := &fakeProvider{name: "testmail"}
	clock := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	svc := NewService(
		WithProvider(provider),
		WithClock(func() time.Time { return clock }),
		WithFetcher(NewFetcherWithClient(&http.Client{Timeout: 5 * time.Second}, true)),
	)
	if _, err := svc.SetAccount("testmail", EmailAccount{Account: "founder@isi.example", AccessToken: "test-token"}, "tester"); err != nil {
		t.Fatalf("set account: %v", err)
	}
	return svc, provider, &clock
}

func seedOpportunity(t *testing.T, svc *Service, email string) (Opportunity, Contact) {
	t.Helper()
	result := ResearchResult{
		Organization: "Acme AI",
		Website:      "https://acme.example",
		Method:       MethodOperatorOnly,
		Analysis: Opportunity{
			Organization:   "Acme AI",
			Industry:       "inference infrastructure",
			Category:       CategoryStrategicPartnership,
			MutualBenefits: []string{"Distribution through Acme's marketplace"},
			Contacts: []Contact{{
				Name:   "Dana Lee",
				Role:   "Head of Partnerships",
				Email:  email,
				Source: "https://acme.example/team",
			}},
		},
	}
	opportunity, created, err := svc.AcceptResearch(result, "tester")
	if err != nil {
		t.Fatalf("accept research: %v", err)
	}
	if !created {
		t.Fatalf("expected a new opportunity")
	}
	return opportunity, opportunity.Contacts[0]
}

func draftInput(opportunity Opportunity, contact Contact) DraftInput {
	return DraftInput{
		OpportunityID:      opportunity.ID,
		ContactID:          contact.ID,
		Approach:           ApproachPartnership,
		Tone:               ToneProfessional,
		SenderName:         "Ilya Novak",
		SenderRole:         "Founder",
		SenderOrganization: "Omnibot Buddy",
	}
}

func TestResearchRequiresAttributableContactsAndSources(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<html><head><title>Acme AI</title><meta name="description" content="Inference infrastructure"></head>`+
			`<body><script>ignore()</script><p>Acme builds inference infrastructure for AI teams.</p></body></html>`)
	}))
	defer source.Close()

	reasoner := &fakeReasoner{answer: `Here is the analysis:
{"summary":"Acme builds inference infrastructure.","industry":"AI infrastructure","compatibility":68,` +
		`"compatibility_basis":"adjacent developer tooling","mutual_benefits":["marketplace distribution"],` +
		`"commercial_value":"possible reseller relationship","confidence":"high",` +
		`"evidence":[{"claim":"builds inference infrastructure","source":"` + source.URL + `"},` +
		`{"claim":"raised a Series C","source":""}],` +
		`"contacts":[{"name":"Invented Person","email":"ceo@acme.example"}]}`}

	svc := NewService(
		WithReasoner(reasoner),
		WithFetcher(NewFetcherWithClient(source.Client(), true)),
		WithClock(func() time.Time { return time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC) }),
	)
	result, err := svc.Research(context.Background(), ResearchInput{
		Organization: "Acme AI",
		Website:      "https://acme.example",
		Industry:     "AI infrastructure",
		Category:     CategoryTechnologyPartnership,
		Sources:      []string{source.URL},
		Contacts: []ResearchContactInput{
			{Name: "Dana Lee", Role: "Partnerships", Email: "Dana@Acme.example", Source: "https://acme.example/team"},
			{Name: "Unattributed Person", Email: "someone@acme.example"},
		},
	})
	if err != nil {
		t.Fatalf("research: %v", err)
	}
	if result.Method != MethodAIAssisted {
		t.Fatalf("method = %s, want %s", result.Method, MethodAIAssisted)
	}
	if len(result.Sources) != 1 || result.Sources[0].Title != "Acme AI" {
		t.Fatalf("source not read: %+v", result.Sources)
	}
	if len(result.Analysis.Contacts) != 1 || result.Analysis.Contacts[0].Email != "dana@acme.example" {
		t.Fatalf("contacts = %+v, want only the attributed contact", result.Analysis.Contacts)
	}
	if len(result.DroppedContacts) != 1 || !strings.Contains(result.DroppedContacts[0], "no source") {
		t.Fatalf("dropped = %v", result.DroppedContacts)
	}
	if len(result.Analysis.Evidence) != 1 {
		t.Fatalf("evidence = %+v, want the sourced claim only", result.Analysis.Evidence)
	}
	joined := strings.Join(result.Warnings, "\n")
	if !strings.Contains(joined, "proposed 1 contact(s)") {
		t.Fatalf("model contacts were not reported as discarded: %s", joined)
	}
	if !strings.Contains(joined, "unsourced claim was discarded") {
		t.Fatalf("unsourced claim was not reported: %s", joined)
	}
	for _, contact := range result.Analysis.Contacts {
		if contact.Email == "ceo@acme.example" {
			t.Fatal("a model-invented contact reached the result")
		}
	}
}

func TestResearchWithoutAIBackendIsLabelledOperatorSupplied(t *testing.T) {
	svc := NewService()
	result, err := svc.Research(context.Background(), ResearchInput{
		Organization: "Acme AI",
		Contacts: []ResearchContactInput{
			{Name: "Dana Lee", Email: "dana@acme.example", Source: "user-provided"},
		},
	})
	if err != nil {
		t.Fatalf("research: %v", err)
	}
	if result.Method != MethodOperatorOnly {
		t.Fatalf("method = %s, want %s", result.Method, MethodOperatorOnly)
	}
	if result.Analysis.Confidence != "unverified" {
		t.Fatalf("confidence = %s, want unverified", result.Analysis.Confidence)
	}
	if result.Analysis.Compatibility != 0 {
		t.Fatalf("compatibility = %d, want 0 without an assessment", result.Analysis.Compatibility)
	}
}

func TestDraftRequiresApprovalBeforeSending(t *testing.T) {
	svc, provider, _ := newTestService(t)
	opportunity, contact := seedOpportunity(t, svc, "dana@acme.example")

	draft, err := svc.CreateDraft(context.Background(), draftInput(opportunity, contact))
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if draft.Status != DraftPending || !draft.RequiresHuman {
		t.Fatalf("draft status = %s requires_human=%t", draft.Status, draft.RequiresHuman)
	}
	if !strings.Contains(strings.ToLower(draft.Body), "unsubscribe") {
		t.Fatalf("draft has no unsubscribe instruction:\n%s", draft.Body)
	}
	if strings.Contains(draft.Body, "{{") {
		t.Fatal("draft contains an unfilled placeholder")
	}

	if _, err := svc.Send(context.Background(), SendInput{DraftID: draft.ID, Provider: "testmail"}); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("send before approval = %v, want ErrApprovalRequired", err)
	}
	if len(provider.sent) != 0 {
		t.Fatal("an unapproved draft reached the provider")
	}

	if _, err := svc.ApproveDraft(draft.ID, ""); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("approve without a name = %v, want ErrApprovalRequired", err)
	}
	approved, err := svc.ApproveDraft(draft.ID, "Ilya Novak")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.Status != DraftApproved || approved.ApprovedBy != "Ilya Novak" {
		t.Fatalf("approved draft = %+v", approved)
	}

	result, err := svc.Send(context.Background(), SendInput{DraftID: draft.ID, Provider: "testmail", Actor: "Ilya Novak"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if !result.Accepted || result.ProviderMessageID == "" || result.Draft.Status != DraftSent {
		t.Fatalf("send result = %+v", result)
	}
	if len(provider.sent) != 1 {
		t.Fatalf("provider received %d messages, want 1", len(provider.sent))
	}
	if provider.sent[0].From != "founder@isi.example" {
		t.Fatalf("from = %q", provider.sent[0].From)
	}

	audit, err := svc.Audit()
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	actions := map[string]bool{}
	for _, entry := range audit {
		actions[entry.Action] = true
	}
	for _, want := range []string{"opportunity.accepted", "draft.generated", "draft.approved", "draft.sent", "draft.send_refused"} {
		if !actions[want] {
			t.Fatalf("audit is missing %q: %+v", want, audit)
		}
	}
}

func TestEditingADraftResetsApproval(t *testing.T) {
	svc, provider, _ := newTestService(t)
	opportunity, contact := seedOpportunity(t, svc, "dana@acme.example")
	draft, err := svc.CreateDraft(context.Background(), draftInput(opportunity, contact))
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if _, err := svc.ApproveDraft(draft.ID, "Ilya Novak"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	edited, err := svc.UpdateDraft(draft.ID, "A different subject", "Hello Dana,\n\nThis is the edited body.\n\nReply \"unsubscribe\" to stop.", "Ilya Novak")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if edited.Status != DraftPending || edited.ApprovedBy != "" || edited.Edits != 1 {
		t.Fatalf("edited draft = %+v", edited)
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: draft.ID, Provider: "testmail"}); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("send after edit = %v, want ErrApprovalRequired", err)
	}
	if len(provider.sent) != 0 {
		t.Fatal("an edited, unapproved draft reached the provider")
	}
}

func TestDuplicateSuppressionAndDailyLimit(t *testing.T) {
	svc, provider, clock := newTestService(t)
	svc.limits.DailySendLimit = 2
	opportunity, contact := seedOpportunity(t, svc, "dana@acme.example")

	sendDraft := func() Draft {
		t.Helper()
		draft, err := svc.CreateDraft(context.Background(), draftInput(opportunity, contact))
		if err != nil {
			t.Fatalf("create draft: %v", err)
		}
		if _, err := svc.ApproveDraft(draft.ID, "Ilya Novak"); err != nil {
			t.Fatalf("approve: %v", err)
		}
		result, err := svc.Send(context.Background(), SendInput{DraftID: draft.ID, Provider: "testmail"})
		if err != nil {
			t.Fatalf("send: %v", err)
		}
		return result.Draft
	}

	sendDraft()
	duplicate, err := svc.CreateDraft(context.Background(), draftInput(opportunity, contact))
	if err != nil {
		t.Fatalf("second draft: %v", err)
	}
	if _, err := svc.ApproveDraft(duplicate.ID, "Ilya Novak"); err != nil {
		t.Fatalf("approve duplicate: %v", err)
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: duplicate.ID, Provider: "testmail"}); !errors.Is(err, ErrDuplicateOutreach) {
		t.Fatalf("duplicate send = %v, want ErrDuplicateOutreach", err)
	}
	if len(provider.sent) != 1 {
		t.Fatalf("provider received %d messages, want 1", len(provider.sent))
	}

	// A second organization lets the daily limit be exercised.
	other, _, err := svc.AcceptResearch(ResearchResult{
		Organization: "Beta Labs",
		Method:       MethodOperatorOnly,
		Analysis: Opportunity{
			Organization: "Beta Labs",
			Category:     CategoryReseller,
			Contacts:     []Contact{{Name: "Sam Ortiz", Email: "sam@beta.example", Source: "user-provided"}},
		},
	}, "tester")
	if err != nil {
		t.Fatalf("accept second opportunity: %v", err)
	}
	*clock = clock.Add(time.Hour)
	third, err := svc.CreateDraft(context.Background(), draftInput(other, other.Contacts[0]))
	if err != nil {
		t.Fatalf("third draft: %v", err)
	}
	if _, err := svc.ApproveDraft(third.ID, "Ilya Novak"); err != nil {
		t.Fatalf("approve third: %v", err)
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: third.ID, Provider: "testmail"}); err != nil {
		t.Fatalf("second send of the day: %v", err)
	}

	fourth, _, err := svc.AcceptResearch(ResearchResult{
		Organization: "Gamma Works",
		Analysis: Opportunity{
			Organization: "Gamma Works",
			Category:     CategoryEnterpriseCustomer,
			Contacts:     []Contact{{Name: "Lee Park", Email: "lee@gamma.example", Source: "user-provided"}},
		},
	}, "tester")
	if err != nil {
		t.Fatalf("accept fourth opportunity: %v", err)
	}
	limitDraft, err := svc.CreateDraft(context.Background(), draftInput(fourth, fourth.Contacts[0]))
	if err != nil {
		t.Fatalf("limit draft: %v", err)
	}
	if _, err := svc.ApproveDraft(limitDraft.ID, "Ilya Novak"); err != nil {
		t.Fatalf("approve limit draft: %v", err)
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: limitDraft.ID, Provider: "testmail"}); !errors.Is(err, ErrLimitReached) {
		t.Fatalf("third send of the day = %v, want ErrLimitReached", err)
	}
}

func TestBounceSuppressesAddressAndUnsubscribeBlocksDrafts(t *testing.T) {
	svc, _, _ := newTestService(t)
	opportunity, contact := seedOpportunity(t, svc, "dana@acme.example")
	draft, err := svc.CreateDraft(context.Background(), draftInput(opportunity, contact))
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if _, err := svc.ApproveDraft(draft.ID, "Ilya Novak"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := svc.Send(context.Background(), SendInput{DraftID: draft.ID, Provider: "testmail"}); err != nil {
		t.Fatalf("send: %v", err)
	}
	bounced, err := svc.RecordResponse(draft.ID, "bounced", "550 mailbox unavailable", "Ilya Novak")
	if err != nil {
		t.Fatalf("record bounce: %v", err)
	}
	if bounced.Status != DraftBounced {
		t.Fatalf("status = %s", bounced.Status)
	}
	suppressions, err := svc.Suppressions()
	if err != nil {
		t.Fatalf("suppressions: %v", err)
	}
	if len(suppressions) != 1 || suppressions[0].Value != "dana@acme.example" {
		t.Fatalf("suppressions = %+v", suppressions)
	}
	if _, err := svc.CreateDraft(context.Background(), draftInput(opportunity, contact)); !errors.Is(err, ErrSuppressed) {
		t.Fatalf("draft for suppressed contact = %v, want ErrSuppressed", err)
	}

	analytics, err := svc.Analytics()
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if analytics.Sent != 1 || analytics.Bounced != 1 || analytics.Suppressed != 1 {
		t.Fatalf("analytics = %+v", analytics)
	}
	if analytics.ResponseRate != 0 {
		t.Fatalf("response rate = %v, want 0", analytics.ResponseRate)
	}
}

func TestRecordsAreEncryptedAtRest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "partnership.enc.json")
	key := bytes.Repeat([]byte{7}, 32)
	store, err := NewEncryptedStore(path, key)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	svc := NewService(WithStore(store), WithProvider(&fakeProvider{name: "testmail"}))
	if _, err := svc.SetAccount("testmail", EmailAccount{Account: "owner@example.com", AccessToken: "ya29.super-secret-token"}, "tester"); err != nil {
		t.Fatalf("set account: %v", err)
	}
	seedOpportunity(t, svc, "dana@acme.example")

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	for _, secret := range []string{"dana@acme.example", "ya29.super-secret-token", "Dana Lee"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("store file contains plaintext %q", secret)
		}
	}
	if _, err := NewEncryptedStore(path, bytes.Repeat([]byte{9}, 32)); err == nil {
		t.Fatal("a wrong key opened the store")
	}

	// The safe account view never contains the token.
	providers, err := svc.Providers()
	if err != nil {
		t.Fatalf("providers: %v", err)
	}
	for _, provider := range providers {
		if provider.Account == nil {
			continue
		}
		if !provider.Account.HasAccessToken {
			t.Fatal("stored token not reported")
		}
	}
}

func TestFetcherRefusesPrivateAddresses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "private")
	}))
	defer server.Close()

	fetcher := NewFetcher()
	_, err := fetcher.Fetch(context.Background(), server.URL)
	if err == nil || !strings.Contains(err.Error(), "refusing to fetch private address") {
		t.Fatalf("fetch of a loopback source = %v, want a refusal", err)
	}
}

func TestProviderRegistryRejectsDuplicates(t *testing.T) {
	if err := RegisterEmailProvider("testmail", func(*http.Client) EmailProvider { return &fakeProvider{name: "testmail"} }); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := RegisterEmailProvider("testmail", func(*http.Client) EmailProvider { return &fakeProvider{name: "testmail"} }); err == nil {
		t.Fatal("duplicate registration was accepted")
	}
	found := false
	for _, name := range RegisteredEmailProviders() {
		if name == "gmail" || name == "outlook" || name == "smtp" {
			found = true
		}
	}
	if !found {
		t.Fatalf("built-in providers missing from %v", RegisteredEmailProviders())
	}
}
