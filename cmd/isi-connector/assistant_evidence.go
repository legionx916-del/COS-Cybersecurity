package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"COS-Cybersecurity/runtime/aiconnect"
	"COS-Cybersecurity/runtime/assistant"
	"COS-Cybersecurity/runtime/identity"
	"COS-Cybersecurity/runtime/intelligence"
	"COS-Cybersecurity/runtime/partnership"
	"COS-Cybersecurity/runtime/toolfabric"
)

// assistantReader turns one workspace's stored records into tool evidence. Every
// tool here is read-only: there is deliberately no tool that sends, approves,
// deletes, rotates a key or manages a member. That is why any role with read
// access can use the assistant safely.
type assistantReader struct {
	server    *server
	principal identity.Principal
	workspace string
	service   *partnership.Service
}

func (r assistantReader) registry() *intelligence.Registry {
	return intelligence.NewRegistry(
		intelligence.Tool{
			Name:        "workspace.briefing",
			Description: "Compact summary of the workspace: deals, pipeline by currency, follow-ups, outreach, relationships and negotiations.",
			Run:         r.briefing,
		},
		intelligence.Tool{
			Name:        "workspace.pipeline",
			Description: "Deal values and the weighted forecast by currency, with the module's own assumptions and warnings.",
			Run:         r.pipeline,
		},
		intelligence.Tool{
			Name:        "workspace.next_actions",
			Description: "The deterministic ranked next actions with their priority breakdown and reasons.",
			Run:         r.nextActions,
		},
		intelligence.Tool{
			Name:        "workspace.follow_ups",
			Description: "Overdue, due-soon and unanswered follow-ups recorded in the workspace.",
			Run:         r.followUps,
		},
		intelligence.Tool{
			Name:        "workspace.relationships",
			Description: "Organizations recorded in the pipeline with their stage and recorded fit.",
			Run:         r.relationships,
		},
		intelligence.Tool{
			Name:        "workspace.outreach",
			Description: "Drafts awaiting approval, drafts already sent, and the approval/send counts.",
			Run:         r.outreach,
		},
		intelligence.Tool{
			Name:        "workspace.negotiations",
			Description: "Negotiations and agreements with their recorded status.",
			Run:         r.negotiations,
		},
		intelligence.Tool{
			Name:        "models.health",
			Description: "Which AI connections are ready, their states and configured models.",
			Run:         r.models,
		},
		intelligence.Tool{
			Name:        "integrations.status",
			Description: "Connected integrations, their declared scopes, pending approvals and recent execution receipts.",
			Run:         r.integrations,
		},
	)
}

func (r assistantReader) briefing(context.Context) (intelligence.Evidence, error) {
	if r.service == nil {
		return intelligence.Evidence{}, fmt.Errorf("the business store is unavailable")
	}
	evidence := intelligence.Evidence{Summary: "compact workspace summary"}
	forecast, err := r.service.Forecast()
	if err != nil {
		return evidence, err
	}
	evidence.Facts = append(evidence.Facts, intelligence.Fact{
		Label: "Deals",
		Value: fmt.Sprintf("%d open, %d won, %d signed contract(s)", forecast.OpenDeals, forecast.WonDeals, forecast.ContractsSigned),
	})
	if len(forecast.Currencies) == 0 {
		evidence.Facts = append(evidence.Facts, intelligence.Fact{Label: "Pipeline", Value: "no deal values are recorded"})
	}
	for index, currency := range forecast.Currencies {
		if index >= 2 {
			break
		}
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Weighted pipeline (" + currency.Currency + ")",
			Value: fmt.Sprintf("%s open value; %s contracted; %s realized",
				formatCents(currency.OpenValueCents, currency.Currency),
				formatCents(currency.ContractedCents, currency.Currency),
				formatCents(currency.RealizedCents, currency.Currency)),
		})
	}

	if followUps, err := r.service.FollowUps(14 * 24 * time.Hour); err == nil {
		dueSoon := 0
		for _, item := range followUps.Due {
			if !item.Overdue {
				dueSoon++
			}
		}
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Follow-ups",
			Value: fmt.Sprintf("%d overdue, %d due within 14 days, %d awaiting a reply", followUps.Overdue, dueSoon, len(followUps.AwaitingReply)),
		})
	}
	if drafts, err := r.service.Drafts(); err == nil {
		pending, sent := 0, 0
		for _, draft := range drafts {
			switch draft.Status {
			case partnership.DraftPending, partnership.DraftApproved:
				pending++
			case partnership.DraftSent:
				sent++
			}
		}
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Outreach",
			Value: fmt.Sprintf("%d awaiting approval, %d sent", pending, sent),
		})
	}
	if opportunities, err := r.service.Opportunities(); err == nil {
		inMotion := 0
		for _, opportunity := range opportunities {
			if opportunity.Stage != partnership.StageIdentified {
				inMotion++
			}
		}
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Relationships",
			Value: fmt.Sprintf("%d organizations, %d in motion", len(opportunities), inMotion),
		})
	}
	if negotiations, err := r.service.Negotiations(); err == nil {
		open := 0
		for _, negotiation := range negotiations {
			if !closedNegotiation(string(negotiation.Status)) {
				open++
			}
		}
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Negotiations",
			Value: fmt.Sprintf("%d open of %d recorded", open, len(negotiations)),
		})
	}
	for index, warning := range forecast.Warnings {
		if index >= 3 {
			break
		}
		evidence.Notes = append(evidence.Notes, warning)
	}
	return evidence, nil
}

func (r assistantReader) pipeline(context.Context) (intelligence.Evidence, error) {
	if r.service == nil {
		return intelligence.Evidence{}, fmt.Errorf("the business store is unavailable")
	}
	forecast, err := r.service.Forecast()
	if err != nil {
		return intelligence.Evidence{}, err
	}
	evidence := intelligence.Evidence{
		Summary: fmt.Sprintf("%d open deals, %d won, weighted value by currency", forecast.OpenDeals, forecast.WonDeals),
		Notes:   forecast.Warnings,
	}
	evidence.Facts = append(evidence.Facts, intelligence.Fact{
		Label: "Deals",
		Value: fmt.Sprintf("%d open, %d won, %d signed contract(s)", forecast.OpenDeals, forecast.WonDeals, forecast.ContractsSigned),
	})
	for index, currency := range forecast.Currencies {
		if index >= 3 {
			break
		}
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Forecast (" + currency.Currency + ")",
			Value: fmt.Sprintf("open value %s, weighted %s, contracted %s, realized %s",
				formatCents(currency.OpenValueCents, currency.Currency),
				formatCents(currency.WeightedCents, currency.Currency),
				formatCents(currency.ContractedCents, currency.Currency),
				formatCents(currency.RealizedCents, currency.Currency)),
		})
	}
	if forecast.WeightedTotalCents != nil {
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Weighted total",
			Value: formatCents(*forecast.WeightedTotalCents, forecast.Currency),
		})
	}
	return evidence, nil
}

func (r assistantReader) nextActions(context.Context) (intelligence.Evidence, error) {
	if r.service == nil {
		return intelligence.Evidence{}, fmt.Errorf("the business store is unavailable")
	}
	report, err := r.service.NextActions(partnership.ActionInput{Limit: 6})
	if err != nil {
		return intelligence.Evidence{}, err
	}
	evidence := intelligence.Evidence{
		Summary: fmt.Sprintf("%d ranked actions", len(report.Actions)),
		Notes:   report.Warnings,
	}
	for _, action := range report.Actions {
		detail := fmt.Sprintf("%s (priority %d, %s)", action.Action, action.Priority, action.Kind)
		if len(action.Reasons) > 0 {
			detail += " — " + strings.Join(action.Reasons, "; ")
		}
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:    "next_action",
			Title:   action.Organization,
			Detail:  detail,
			Due:     action.Due,
			Overdue: action.Overdue,
		})
	}
	return evidence, nil
}

func (r assistantReader) followUps(context.Context) (intelligence.Evidence, error) {
	if r.service == nil {
		return intelligence.Evidence{}, fmt.Errorf("the business store is unavailable")
	}
	report, err := r.service.FollowUps(14 * 24 * time.Hour)
	if err != nil {
		return intelligence.Evidence{}, err
	}
	dueSoon := 0
	for _, item := range report.Due {
		if !item.Overdue {
			dueSoon++
		}
	}
	evidence := intelligence.Evidence{
		Summary: fmt.Sprintf("%d overdue, %d due soon, %d awaiting a reply", report.Overdue, dueSoon, len(report.AwaitingReply)),
		Facts: []intelligence.Fact{
			{Label: "Overdue follow-ups", Value: fmt.Sprintf("%d", report.Overdue)},
			{Label: "Awaiting a reply", Value: fmt.Sprintf("%d", len(report.AwaitingReply))},
		},
	}
	for index, item := range report.Due {
		if index >= 6 {
			break
		}
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:    "follow_up",
			Title:   item.Organization,
			Detail:  item.Action,
			Due:     item.Due,
			Overdue: item.Overdue,
		})
	}
	for index, item := range report.AwaitingReply {
		if index >= 3 {
			break
		}
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:   "awaiting_reply",
			Title:  item.Organization,
			Detail: fmt.Sprintf("%s (%d days waiting)", item.Action, item.DaysWaiting),
		})
	}
	return evidence, nil
}

func (r assistantReader) relationships(context.Context) (intelligence.Evidence, error) {
	if r.service == nil {
		return intelligence.Evidence{}, fmt.Errorf("the business store is unavailable")
	}
	opportunities, err := r.service.Opportunities()
	if err != nil {
		return intelligence.Evidence{}, err
	}
	evidence := intelligence.Evidence{Summary: fmt.Sprintf("%d recorded organizations", len(opportunities))}
	for index, opportunity := range opportunities {
		if index >= 12 {
			break
		}
		detail := "stage " + string(opportunity.Stage)
		if opportunity.Compatibility > 0 {
			detail += fmt.Sprintf(", recorded fit %d", opportunity.Compatibility)
		}
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:   "relationship",
			Title:  opportunity.Organization,
			Detail: detail,
		})
	}
	return evidence, nil
}

func (r assistantReader) outreach(context.Context) (intelligence.Evidence, error) {
	if r.service == nil {
		return intelligence.Evidence{}, fmt.Errorf("the business store is unavailable")
	}
	drafts, err := r.service.Drafts()
	if err != nil {
		return intelligence.Evidence{}, err
	}
	pending, approved, sent, replied := 0, 0, 0, 0
	evidence := intelligence.Evidence{}
	for _, draft := range drafts {
		switch draft.Status {
		case partnership.DraftPending:
			pending++
		case partnership.DraftApproved:
			approved++
		case partnership.DraftSent:
			sent++
		case partnership.DraftReplied:
			replied++
		}
	}
	evidence.Summary = fmt.Sprintf("%d drafts: %d awaiting approval, %d approved, %d sent, %d replies", len(drafts), pending, approved, sent, replied)
	evidence.Facts = []intelligence.Fact{
		{Label: "Drafts awaiting approval", Value: fmt.Sprintf("%d", pending)},
		{Label: "Drafts sent", Value: fmt.Sprintf("%d", sent)},
		{Label: "Replies recorded", Value: fmt.Sprintf("%d", replied)},
	}
	added := 0
	for _, draft := range drafts {
		if draft.Status != partnership.DraftPending || added >= 5 {
			continue
		}
		added++
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:   "draft_awaiting_approval",
			Title:  firstNonEmptyString(draft.RecipientName, draft.RecipientEmail, "draft "+draft.ID),
			Detail: firstNonEmptyString(draft.Subject, "no subject recorded"),
		})
	}
	return evidence, nil
}

func (r assistantReader) negotiations(context.Context) (intelligence.Evidence, error) {
	if r.service == nil {
		return intelligence.Evidence{}, fmt.Errorf("the business store is unavailable")
	}
	negotiations, err := r.service.Negotiations()
	if err != nil {
		return intelligence.Evidence{}, err
	}
	open := 0
	for _, negotiation := range negotiations {
		if !closedNegotiation(string(negotiation.Status)) {
			open++
		}
	}
	evidence := intelligence.Evidence{Summary: fmt.Sprintf("%d open of %d recorded", open, len(negotiations))}
	for index, negotiation := range negotiations {
		if index >= 10 {
			break
		}
		detail := strings.ReplaceAll(string(negotiation.Status), "_", " ")
		if negotiation.AgreementRef != "" {
			detail += ", ref " + negotiation.AgreementRef
		}
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:   "negotiation",
			Title:  negotiation.Organization,
			Detail: detail,
		})
	}
	return evidence, nil
}

// integrations reports the fabric's state, never its secrets. The assistant can
// describe a connector or a pending approval, but it cannot approve or execute.
func (r assistantReader) integrations(context.Context) (intelligence.Evidence, error) {
	evidence := intelligence.Evidence{Summary: "no tool fabric is configured"}
	if r.server == nil || r.server.tools == nil {
		return evidence, nil
	}
	service, err := r.server.tools.Service(r.workspace)
	if err != nil {
		return evidence, err
	}
	connectors, err := service.Connectors()
	if err != nil {
		return evidence, err
	}
	actions, err := service.Actions()
	if err != nil {
		return evidence, err
	}
	receipts, err := service.Receipts()
	if err != nil {
		return evidence, err
	}
	pending := 0
	for _, action := range actions {
		if action.Status == toolfabric.StatusPending || action.Status == toolfabric.StatusApproved {
			pending++
		}
	}
	evidence.Summary = fmt.Sprintf("%d connectors, %d awaiting approval, %d receipts", len(connectors), pending, len(receipts))
	evidence.Facts = []intelligence.Fact{
		{Label: "Connected integrations", Value: fmt.Sprintf("%d", len(connectors))},
		{Label: "Actions awaiting approval", Value: fmt.Sprintf("%d", pending)},
		{Label: "Execution receipts", Value: fmt.Sprintf("%d", len(receipts))},
	}
	for index, connector := range connectors {
		if index >= 6 {
			break
		}
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:   "integration",
			Title:  firstNonEmptyString(connector.Name, connector.ID),
			Detail: fmt.Sprintf("%s · %s · scopes %s", connector.Kind, connector.State, strings.Join(connector.Scopes, ", ")),
		})
	}
	if len(receipts) > 0 {
		latest := receipts[0]
		evidence.Facts = append(evidence.Facts, intelligence.Fact{
			Label: "Latest receipt",
			Value: fmt.Sprintf("%s %s · %s", latest.ConnectorID, latest.Action, latest.Outcome),
		})
	}
	return evidence, nil
}

func (r assistantReader) models(context.Context) (intelligence.Evidence, error) {
	if r.server == nil || r.server.engine == nil {
		return intelligence.Evidence{}, fmt.Errorf("the connection engine is unavailable")
	}
	status := r.server.modelStatus()
	evidence := intelligence.Evidence{
		Summary: fmt.Sprintf("%d of %d connections ready", status.Ready, status.Total),
		Facts: []intelligence.Fact{
			{Label: "Ready model connections", Value: fmt.Sprintf("%d of %d", status.Ready, status.Total)},
		},
	}
	report := r.server.engine.Health()
	for index, profile := range report.Profiles {
		if index >= 12 {
			break
		}
		if profile.State != aiconnect.StateConnected && profile.State != aiconnect.StateVerified && profile.State != aiconnect.StateDegraded {
			continue
		}
		evidence.Items = append(evidence.Items, intelligence.Item{
			Kind:   "model_connection",
			Title:  firstNonEmptyString(profile.Name, profile.ID),
			Detail: fmt.Sprintf("%s, protocol %s, model %s", profile.State, profile.Protocol, firstNonEmptyString(profile.Model, "not set")),
		})
	}
	if status.Ready == 0 {
		evidence.Notes = append(evidence.Notes, "no verified model connection exists; connect one under AI connections")
	}
	return evidence, nil
}

func closedNegotiation(status string) bool {
	switch strings.ToUpper(status) {
	case "SIGNED", "CLOSED", "DECLINED":
		return true
	}
	return false
}

// buildAssistantBriefing is the cheap read-only context shown beside the thread.
// It uses the same tools, so the sidebar and the prompt cannot drift.
func (s *server) buildAssistantBriefing(principal identity.Principal, workspace string, service *partnership.Service) assistant.Briefing {
	briefing := assistant.Briefing{
		WorkspaceID: workspace,
		RecordedAt:  time.Now().UTC(),
		Models:      s.modelStatus(),
	}
	role := principal.Memberships[workspace]
	briefing.Role = string(role)
	for _, permission := range role.Permissions() {
		briefing.Permissions = append(briefing.Permissions, string(permission))
	}
	if s.workspaces != nil {
		if list, err := s.workspaces.List(); err == nil {
			for _, item := range list {
				if item.ID == workspace {
					briefing.WorkspaceName = item.Name
					break
				}
			}
		}
	}
	reader := assistantReader{server: s, principal: principal, workspace: workspace, service: service}
	evidence := reader.registry().Run(context.Background(), []string{"workspace.briefing", "workspace.next_actions", "workspace.follow_ups"}, 10*time.Second)
	for _, entry := range evidence {
		if !entry.OK {
			briefing.Gaps = append(briefing.Gaps, entry.Tool+" unavailable: "+entry.Error)
			continue
		}
		if entry.Tool == "workspace.briefing" {
			briefing.Facts = append(briefing.Facts, entry.Facts...)
		}
		briefing.Items = append(briefing.Items, entry.Items...)
		briefing.Gaps = append(briefing.Gaps, entry.Notes...)
	}
	if len(briefing.Items) > 10 {
		briefing.Items = briefing.Items[:10]
	}
	if len(briefing.Gaps) > 5 {
		briefing.Gaps = briefing.Gaps[:5]
	}
	return briefing
}
