package assistant

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"COS-Cybersecurity/runtime/intelligence"
)

type fakeModel struct {
	reply ModelReply
	err   error
	calls int
	last  ModelRequest
}

func (f *fakeModel) Generate(_ context.Context, req ModelRequest) (ModelReply, error) {
	f.calls++
	f.last = req
	if f.err != nil {
		return ModelReply{}, f.err
	}
	return f.reply, nil
}

func testStore(t *testing.T, workspace string) *EncryptedStore {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = 7
	}
	registry, err := NewRegistry(t.TempDir(), key)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	store, err := registry.Store(workspace)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	return store
}

func testBriefing(ready int) Briefing {
	return Briefing{
		WorkspaceID:   "wsp_test",
		WorkspaceName: "Client Alpha",
		Role:          "analyst",
		Permissions:   []string{"read", "write"},
		Facts: []Fact{
			{Label: "Weighted pipeline (USD)", Value: "USD 12,000 across 3 open deals"},
			{Label: "Overdue follow-ups", Value: "2"},
		},
		Items: []Item{
			{Kind: "next_action", Title: "Acme", Detail: "Send the approved proposal", Overdue: true},
		},
		Models: Models{Ready: ready, Total: 8, Connected: []string{"openai"}},
	}
}

func TestAskWithModelStoresBothTurns(t *testing.T) {
	store := testStore(t, "wsp_test")
	model := &fakeModel{reply: ModelReply{Text: "Three deals are open.", ProfileID: "openai", Model: "gpt-test"}}
	service := NewService(store, WithModel(model))

	result, err := service.Ask(context.Background(), AskInput{
		WorkspaceID: "wsp_test",
		Message:     "How is the pipeline?",
		Actor:       "analyst@example.com",
		Briefing:    testBriefing(1),
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if result.Mode != ModeAnswered {
		t.Fatalf("mode = %q, want answered", result.Mode)
	}
	if result.Reply.Text != "Three deals are open." || result.Reply.ProfileID != "openai" {
		t.Fatalf("unexpected reply: %+v", result.Reply)
	}
	if model.calls != 1 {
		t.Fatalf("model calls = %d, want 1", model.calls)
	}
	if !strings.Contains(model.last.System, "12,000") {
		t.Fatalf("system prompt did not carry recorded facts: %s", model.last.System)
	}
	if !strings.Contains(model.last.System, "analyst") {
		t.Fatalf("system prompt did not carry the role: %s", model.last.System)
	}

	conversations, err := service.Conversations()
	if err != nil || len(conversations) != 1 {
		t.Fatalf("conversations: %v %v", conversations, err)
	}
	if conversations[0].Turns != 2 {
		t.Fatalf("turns = %d, want 2", conversations[0].Turns)
	}
	stored, err := service.Conversation(conversations[0].ID)
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	if len(stored.Messages) != 2 || stored.Messages[0].Role != "user" || stored.Messages[1].Role != "assistant" {
		t.Fatalf("unexpected messages: %+v", stored.Messages)
	}
}

// TestAskRunsPlannedToolsAndVerifiesTheAnswer covers the engine loop: the plan
// chooses a tool, the tool evidence reaches the prompt, and the reply is checked
// against it before it is stored.
func TestAskRunsPlannedToolsAndVerifiesTheAnswer(t *testing.T) {
	store := testStore(t, "wsp_test")
	registry := intelligence.NewRegistry(intelligence.Tool{
		Name:        "workspace.pipeline",
		Description: "deals and forecast",
		Run: func(context.Context) (intelligence.Evidence, error) {
			return intelligence.Evidence{
				Summary: "one pipeline fact",
				Facts:   []intelligence.Fact{{Label: "Open deals", Value: "3"}},
			}, nil
		},
	})
	model := &fakeModel{reply: ModelReply{Text: "There are 3 open deals.", ProfileID: "openai"}}
	service := NewService(store, WithModel(model), WithTools(registry))

	result, err := service.Ask(context.Background(), AskInput{
		WorkspaceID: "wsp_test",
		Message:     "How is the pipeline?",
		Actor:       "analyst@example.com",
		Briefing:    testBriefing(1),
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if result.Reply.Plan == nil {
		t.Fatal("reply has no plan")
	}
	if result.Reply.Plan.Intent != intelligence.IntentPipeline {
		t.Fatalf("intent = %q, want pipeline", result.Reply.Plan.Intent)
	}
	if len(result.Reply.Tools) != 1 || !result.Reply.Tools[0].OK {
		t.Fatalf("tools = %+v, want one successful tool", result.Reply.Tools)
	}
	if !strings.Contains(model.last.System, "Open deals: 3") {
		t.Fatalf("tool evidence did not reach the prompt:\n%s", model.last.System)
	}
	if result.Reply.Verification == nil || result.Reply.Verification.Verdict != intelligence.VerdictVerified {
		t.Fatalf("verification = %+v, want verified", result.Reply.Verification)
	}
	stored, err := service.Conversation(result.Conversation.ID)
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	if stored.Messages[1].Plan == nil || stored.Messages[1].Verification == nil {
		t.Fatalf("execution trace was not persisted: %+v", stored.Messages[1])
	}
}

func TestAskHonoursAnExplicitPanelStrategy(t *testing.T) {
	service := NewService(testStore(t, "wsp_test"), WithModel(&fakeModel{reply: ModelReply{Text: "panel answer"}}))
	result, err := service.Ask(context.Background(), AskInput{
		WorkspaceID: "wsp_test",
		Message:     "Summarize the workspace",
		Strategy:    intelligence.StrategyPanel,
		Briefing:    testBriefing(1),
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if result.Reply.Plan == nil || result.Reply.Plan.Strategy != intelligence.StrategyPanel {
		t.Fatalf("plan = %+v, want panel", result.Reply.Plan)
	}
}

func TestNoModelReturnsRecordedBriefingAndSaysSo(t *testing.T) {
	store := testStore(t, "wsp_test")
	service := NewService(store) // no model attached

	result, err := service.Ask(context.Background(), AskInput{
		WorkspaceID: "wsp_test",
		Message:     "What needs attention?",
		Actor:       "analyst@example.com",
		Briefing:    testBriefing(0),
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if result.Mode != ModeBriefing {
		t.Fatalf("mode = %q, want briefing", result.Mode)
	}
	if !strings.Contains(result.Reply.Text, "No language model is connected") {
		t.Fatalf("briefing reply did not label itself: %s", result.Reply.Text)
	}
	if !strings.Contains(result.Reply.Text, "USD 12,000") {
		t.Fatalf("briefing reply did not quote recorded facts: %s", result.Reply.Text)
	}
	if result.Reply.ProfileID != "" {
		t.Fatalf("briefing reply claimed a model: %+v", result.Reply)
	}
}

func TestModelFailureIsRecordedNotHidden(t *testing.T) {
	store := testStore(t, "wsp_test")
	model := &fakeModel{err: errors.New("model call failed: upstream refused")}
	service := NewService(store, WithModel(model))

	result, err := service.Ask(context.Background(), AskInput{
		WorkspaceID: "wsp_test",
		Message:     "Summarize the deals",
		Briefing:    testBriefing(1),
	})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if result.Mode != ModeError {
		t.Fatalf("mode = %q, want error", result.Mode)
	}
	if result.Reply.Error == "" || !strings.Contains(result.Reply.Text, "upstream refused") {
		t.Fatalf("error reply lost the detail: %+v", result.Reply)
	}
	stored, err := service.Conversation(result.Conversation.ID)
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	if len(stored.Messages) != 2 || stored.Messages[1].Mode != ModeError {
		t.Fatalf("error turn not stored: %+v", stored.Messages)
	}
}

func TestConversationsAreIsolatedPerWorkspace(t *testing.T) {
	key := make([]byte, 32)
	registry, err := NewRegistry(t.TempDir(), key)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	alpha, err := registry.Store("wsp_alpha")
	if err != nil {
		t.Fatalf("alpha store: %v", err)
	}
	beta, err := registry.Store("wsp_beta")
	if err != nil {
		t.Fatalf("beta store: %v", err)
	}
	alphaService := NewService(alpha)
	betaService := NewService(beta)

	if _, err := alphaService.Ask(context.Background(), AskInput{WorkspaceID: "wsp_alpha", Message: "alpha only", Briefing: testBriefing(0)}); err != nil {
		t.Fatalf("alpha ask: %v", err)
	}
	alphaList, _ := alphaService.Conversations()
	betaList, _ := betaService.Conversations()
	if len(alphaList) != 1 {
		t.Fatalf("alpha conversations = %d, want 1", len(alphaList))
	}
	if len(betaList) != 0 {
		t.Fatalf("beta saw %d conversations, want 0", len(betaList))
	}
	// A conversation id from alpha is not readable from beta.
	if _, err := betaService.Conversation(alphaList[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("beta read alpha conversation: %v", err)
	}
}

func TestStoreRejectsUnsafeWorkspaceIDs(t *testing.T) {
	key := make([]byte, 32)
	registry, err := NewRegistry(t.TempDir(), key)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	for _, id := range []string{"", "../escape", "wsp/with/slash", "WSP_UPPER", "wsp.dot"} {
		if _, err := registry.Store(id); err == nil {
			t.Fatalf("workspace id %q was accepted", id)
		}
	}
}

func TestAskValidatesInput(t *testing.T) {
	service := NewService(testStore(t, "wsp_test"), WithLimits(Limits{MaxMessageChars: 10}))
	if _, err := service.Ask(context.Background(), AskInput{WorkspaceID: "wsp_test"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("empty message error = %v, want invalid request", err)
	}
	if _, err := service.Ask(context.Background(), AskInput{WorkspaceID: "wsp_test", Message: strings.Repeat("x", 11)}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("long message error = %v, want invalid request", err)
	}
	if _, err := service.Ask(context.Background(), AskInput{WorkspaceID: "wsp_test", Message: "hi", Strategy: "bogus"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("strategy error = %v, want invalid request", err)
	}
	if _, err := service.Ask(context.Background(), AskInput{WorkspaceID: "wsp_test", Message: "hi", ConversationID: "cnv_missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown conversation error = %v, want not found", err)
	}
}

func TestTranscriptIsTrimmedToTheConfiguredWindow(t *testing.T) {
	service := NewService(testStore(t, "wsp_test"), WithLimits(Limits{MaxMessagesPerConversation: 4}))
	var conversationID string
	for i := 0; i < 5; i++ {
		result, err := service.Ask(context.Background(), AskInput{
			WorkspaceID:    "wsp_test",
			ConversationID: conversationID,
			Message:        "turn",
			Briefing:       testBriefing(0),
		})
		if err != nil {
			t.Fatalf("ask %d: %v", i, err)
		}
		conversationID = result.Conversation.ID
	}
	stored, err := service.Conversation(conversationID)
	if err != nil {
		t.Fatalf("conversation: %v", err)
	}
	if len(stored.Messages) != 4 {
		t.Fatalf("messages = %d, want 4", len(stored.Messages))
	}
	if stored.Messages[len(stored.Messages)-1].Role != "assistant" {
		t.Fatalf("trimming dropped the latest reply: %+v", stored.Messages)
	}
}

func TestConversationsPersistAcrossStoreReload(t *testing.T) {
	dir := t.TempDir()
	key := make([]byte, 32)
	for i := range key {
		key[i] = 3
	}
	registry, err := NewRegistry(dir, key)
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	store, err := registry.Store("wsp_persist")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	service := NewService(store, WithModel(&fakeModel{reply: ModelReply{Text: "kept", ProfileID: "openai"}}))
	if _, err := service.Ask(context.Background(), AskInput{WorkspaceID: "wsp_persist", Message: "remember this", Briefing: testBriefing(1)}); err != nil {
		t.Fatalf("ask: %v", err)
	}

	again, err := registry.Store("wsp_persist")
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	reloaded := NewService(again)
	list, err := reloaded.Conversations()
	if err != nil || len(list) != 1 {
		t.Fatalf("reloaded conversations: %v %v", list, err)
	}
	conversation, err := reloaded.Conversation(list[0].ID)
	if err != nil {
		t.Fatalf("reloaded conversation: %v", err)
	}
	if len(conversation.Messages) != 2 || conversation.Messages[1].Text != "kept" {
		t.Fatalf("conversation did not survive reload: %+v", conversation.Messages)
	}
	if !strings.HasSuffix(again.KeyID(), "") || again.KeyID() == "legacy-master-key" {
		t.Fatalf("store did not use a wrapped data key: %s", again.KeyID())
	}
	if _, _, err := registry.Rotate("wsp_persist"); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	rotated, err := registry.Store("wsp_persist")
	if err != nil {
		t.Fatalf("reopen after rotate: %v", err)
	}
	conversations, _ := NewService(rotated).Conversations()
	if len(conversations) != 1 {
		t.Fatalf("rotation lost conversations: %d", len(conversations))
	}
	if _, _, err := registry.Rotate("wsp_never_used"); err != nil {
		t.Fatalf("rotate empty workspace: %v", err)
	}
	if _, err := filepath.Abs(dir); err != nil {
		t.Fatalf("dir: %v", err)
	}
}

func TestDeleteConversation(t *testing.T) {
	service := NewService(testStore(t, "wsp_test"))
	result, err := service.Ask(context.Background(), AskInput{WorkspaceID: "wsp_test", Message: "hello", Briefing: testBriefing(0)})
	if err != nil {
		t.Fatalf("ask: %v", err)
	}
	if err := service.Delete(result.Conversation.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := service.Conversation(result.Conversation.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted conversation still readable: %v", err)
	}
	if err := service.Delete(result.Conversation.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete error = %v, want not found", err)
	}
}
