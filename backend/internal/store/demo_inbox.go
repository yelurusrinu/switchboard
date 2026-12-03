package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const demoIDPrefix = "demo-"

var demoConns = []string{"slack", "outlook", "teams", "whatsapp", "freshdesk"}

var demoAccounts = map[string]string{
	"slack": "demo-workspace", "outlook": "demo.user@example.com", "teams": "demo.user@example.com",
	"whatsapp": "Demo number", "freshdesk": "demo-support",
}

type demoItem struct {
	conn, title, summary, full, priority, channel, folder string
	person                                                int
	minsAgo                                               int
	read                                                  bool
}

type demoTopic struct {
	sys, thing, cust, ref, team string
}

var demoTopics = map[string]demoTopic{
	PackSoftware:     {"payments-api", "checkout_v2", "Zenith Health", "ENG-1490", "Payments"},
	PackFactory:      {"P-3 pump", "Line 2 conveyor", "Northwind Packaging", "WO-0972", "Maintenance"},
	PackFieldService: {"CX18 unit", "SNS-T1 sensor", "the Adyar customer", "WO-2214", "Field Ops"},
}

func demoItems(t demoTopic) []demoItem {
	f := func(s string) string {
		return strings.NewReplacer("{sys}", t.sys, "{thing}", t.thing, "{cust}", t.cust, "{ref}", t.ref, "{team}", t.team).Replace(s)
	}
	raw := []demoItem{
		{"slack", "#ops-alerts: {sys} error rate above threshold", "{sys} is above its error budget since 09:40. Can someone own this?", "{sys} is above its error budget since 09:40.\n\nCan someone own this and post an update here? {cust} has asked twice.", "high", "ops-alerts", "Channels", 0, 12, false},
		{"slack", "DM: can you review the {ref} summary?", "Draft is ready, needs your review before it goes to {cust}.", "Draft summary for {ref} is ready.\n\nNeeds your review before it goes to {cust} this afternoon.", "high", "", "Direct messages", 1, 35, false},
		{"slack", "#{team}: handover notes for tonight", "Please add anything open on {thing} to the handover doc.", "Please add anything still open on {thing} to the handover doc before 18:00.", "medium", "team", "Channels", 2, 90, false},
		{"slack", "@you in #planning: {thing} schedule", "Can you confirm the date for {thing}? Two teams are waiting.", "Can you confirm the date for {thing}? Two teams are waiting on this to plan their week.", "medium", "planning", "Mentions", 1, 150, false},
		{"slack", "#general: office closed Monday", "Reminder that the office is closed Monday for the holiday.", "Reminder that the office is closed Monday for the public holiday.", "low", "general", "Channels", 2, 300, true},
		{"slack", "DM: thanks for yesterday", "Thanks for jumping in on {ref}, it helped a lot.", "Thanks for jumping in on {ref} yesterday, it helped a lot.", "low", "", "Direct messages", 0, 600, true},
		{"outlook", "Re: {cust} renewal and open items", "{cust} wants a call this week about {ref} before they renew.", "Hello,\n\n{cust} would like a call this week about {ref} before they confirm the renewal. Could you share two time slots?\n\nThanks", "high", "", "Inbox", 1, 20, false},
		{"outlook", "Approval needed: change request for {sys}", "A change request for {sys} is waiting for your approval.", "A change request for {sys} is waiting for your approval. Risk: medium. Window: tomorrow 22:00.", "high", "", "Inbox", 2, 55, false},
		{"outlook", "Weekly status: {team}", "Status for the week: two items blocked, one at risk.", "Status for the week: two items blocked, one at risk ({thing}). Details attached in the tracker.", "medium", "", "Inbox", 0, 180, false},
		{"outlook", "Invitation: {team} review, Thursday 11:00", "You are invited to the {team} review.", "You are invited to the {team} review on Thursday at 11:00. Agenda: {ref}, {thing}, next quarter plan.", "medium", "", "Inbox", 1, 240, false},
		{"outlook", "Could you send the updated plan?", "Asking for the updated plan for {thing}, needed by Friday.", "Could you send the updated plan for {thing}? Needed by Friday for the steering meeting.", "medium", "", "Inbox", 2, 420, false},
		{"outlook", "FYI: policy update", "Updated travel and expense policy is live on the intranet.", "FYI: the updated travel and expense policy is live on the intranet. No action needed.", "low", "", "Inbox", 0, 900, true},
		{"teams", "Chat: {ref} is blocked", "I am blocked on {ref}, need a decision from you.", "I am blocked on {ref} and need a decision from you on the approach before I continue.", "high", "", "Chats", 1, 8, false},
		{"teams", "Chat: quick question on {thing}", "Which option do we go with for {thing}?", "Quick question: which option do we go with for {thing}? Happy to take it on a call.", "medium", "", "Chats", 2, 70, false},
		{"teams", "{team} standup moved to 10:30", "Standup moved by 30 minutes today.", "Standup is moved to 10:30 today because of a clash.", "low", "{team}", "Channels", 0, 160, true},
		{"teams", "Chat: notes from the {cust} call", "Notes from the call are in the shared folder, please check the action items.", "Notes from the {cust} call are in the shared folder. Please check the action items assigned to you.", "medium", "", "Chats", 1, 280, false},
		{"teams", "Chat: congrats on the release", "Nice work on the release this week!", "Nice work on the release this week, the team appreciated it.", "low", "", "Chats", 2, 700, true},
		{"whatsapp", "{p1}", "Are you free for a quick call? {sys} again.", "Are you free for a quick call? {sys} is acting up again and I need your view.", "high", "{p1}", "Chats", 0, 15, false},
		{"whatsapp", "{p2}", "Can you send the {ref} update before 5?", "Can you send the {ref} update before 5? {cust} is asking.", "medium", "{p2}", "Chats", 1, 48, false},
		{"whatsapp", "{team} group", "Shift change at 14:00, please confirm you saw this.", "Shift change at 14:00, please confirm you saw this message.", "medium", "{team} group", "Chats", 2, 130, false},
		{"whatsapp", "{p3}", "Photo of {thing} attached, looks fine now.", "Photo of {thing} attached. Looks fine now, thanks for the help.", "low", "{p3}", "Chats", 0, 360, true},
		{"whatsapp", "{p2}", "Thanks, got it.", "Thanks, got it.", "low", "{p2}", "Chats", 1, 800, true},
		{"freshdesk", "[#4101] {cust}: {sys} not responding", "Customer reports {sys} is not responding. Priority urgent.", "Customer reports {sys} is not responding since this morning.\nStatus: Open. Priority: Urgent. SLA due in 2 hours.", "high", "", "Open", 0, 25, false},
		{"freshdesk", "[#4098] Refund request for {ref}", "Customer asks for an update on {ref}, second follow-up.", "Customer asks for an update on {ref}. This is their second follow-up.\nStatus: Pending. Priority: High.", "high", "", "Open", 1, 85, false},
		{"freshdesk", "[#4093] How do I configure {thing}?", "Customer needs configuration help for {thing}.", "Customer needs configuration help for {thing}. Suggested article attached.\nStatus: Open. Priority: Medium.", "medium", "", "Open", 2, 210, false},
		{"freshdesk", "[#4090] Feature request: export report", "Request to export the weekly report as CSV.", "Request to export the weekly report as CSV.\nStatus: Open. Priority: Low.", "low", "", "Open", 0, 520, true},
		{"freshdesk", "[#4087] {cust}: invoice copy needed", "Customer needs a copy of last month's invoice.", "Customer needs a copy of last month's invoice.\nStatus: Pending. Priority: Medium.", "medium", "", "Open", 1, 680, false},
		{"freshdesk", "[#4080] Resolved: login issue", "Ticket marked resolved by the customer, no action needed.", "Ticket marked resolved by the customer. No action needed.", "low", "", "Resolved", 2, 1200, true},
	}
	for i := range raw {
		it := &raw[i]
		it.title, it.summary, it.full, it.channel = f(it.title), f(it.summary), f(it.full), f(it.channel)
	}
	return raw
}

func IsDemoConn(cfg map[string]string) bool { return cfg["demo"] == "1" }

// SeedDemoInbox is idempotent: stable ids, existing rows keep status and read state, only their time is refreshed.
// A source that already has a real (non-demo) connection is left alone.
func (s *Store) SeedDemoInbox(ctx context.Context) error {
	packID := s.VoicePack(ctx)
	topic, ok := demoTopics[packID]
	if !ok {
		packID, topic = PackSoftware, demoTopics[PackSoftware]
	}
	people := []string{"Rohan Mehta", "Neha Sharma", "Priya Nair"}
	if pack, ok := PackByID(packID); ok {
		people = people[:0]
		for _, p := range pack.People {
			if n, ok := p[2].(string); ok {
				people = append(people, n)
			}
		}
		for len(people) < 3 {
			people = append(people, people[0])
		}
	}
	existing, err := s.InboxIntegrations(ctx)
	if err != nil {
		return err
	}
	real, stale := map[string]bool{}, false
	for _, in := range existing {
		if !IsDemoConn(in.Config) {
			real[in.Source] = true
		} else if in.Config["pack"] != packID {
			stale = true
		}
	}
	if stale {
		if _, err := s.PurgeDemoInbox(ctx); err != nil {
			return err
		}
	}
	rep := strings.NewReplacer("{p1}", people[0], "{p2}", people[1], "{p3}", people[2])
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	counts := map[string]int{}
	for _, c := range demoConns {
		if real[c] {
			continue
		}
		cfg, _ := json.Marshal(map[string]string{"demo": "1", "pack": packID})
		if _, err := s.db.ExecContext(ctx, `INSERT INTO inbox_integrations (source, account, config, status, error, connected_at, last_sync_at, last_sync_count)
			VALUES (?, ?, ?, 'connected', '', ?, ?, 0)
			ON CONFLICT(source) DO UPDATE SET last_sync_at = excluded.last_sync_at WHERE config LIKE '%"demo":"1"%'`,
			c, demoAccounts[c], string(cfg), stamp, stamp); err != nil {
			return err
		}
	}
	for _, it := range demoItems(topic) {
		if real[it.conn] {
			continue
		}
		counts[it.conn]++
		id := fmt.Sprintf("%s%s-%d", demoIDPrefix, it.conn, counts[it.conn])
		source := ConnKind(it.conn)
		sender := people[it.person%len(people)]
		title, summary, full, channel := rep.Replace(it.title), rep.Replace(it.summary), rep.Replace(it.full), rep.Replace(it.channel)
		when := now.Add(-time.Duration(it.minsAgo) * time.Minute).Format(time.RFC3339Nano)
		if _, err := s.db.ExecContext(ctx, `INSERT INTO inbox_items (id, source, title, summary, sender, channel, folder, priority, grp,
				status, read, external_id, external_url, full_content, source_time, created_at, updated_at, has_draft, conn)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', 'pending', ?, ?, '', ?, ?, ?, ?, 0, ?)
			ON CONFLICT(id) DO UPDATE SET source_time = excluded.source_time, updated_at = excluded.updated_at`,
			id, source, seal(title), seal(summary), sender, channel, it.folder, it.priority, boolInt(it.read),
			id, seal(full), when, stamp, stamp, it.conn); err != nil {
			return err
		}
	}
	for c, n := range counts {
		if _, err := s.db.ExecContext(ctx, `UPDATE inbox_integrations SET last_sync_count = ? WHERE source = ? AND config LIKE '%"demo":"1"%'`, n, c); err != nil {
			return err
		}
	}
	return nil
}

// PurgeDemoInbox removes every demo item and demo connection; real rows are untouched.
func (s *Store) PurgeDemoInbox(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM inbox_items WHERE id LIKE 'demo-%' AND conn IN (SELECT source FROM inbox_integrations WHERE config LIKE '%"demo":"1"%')`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	_, err = s.db.ExecContext(ctx, `DELETE FROM inbox_integrations WHERE config LIKE '%"demo":"1"%'`)
	return int(n), err
}
