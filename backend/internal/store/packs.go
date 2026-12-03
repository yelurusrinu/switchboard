package store

import (
	"context"
	"fmt"
)

// A Pack is the demo organisation the voice agent serves: its documents and the records in its mock systems.
type Pack struct {
	ID         string
	Name       string
	Docs       [][]any
	Assets     [][]any
	Stock      [][]any
	Customers  [][]any
	Tickets    [][]any
	WorkOrders [][]any
	People     [][]any
	Messages   [][]any
	Watch      []string
}

const (
	PackSoftware     = "software"
	PackFactory      = "factory"
	PackFieldService = "field_service"
)

func Packs() []Pack { return []Pack{softwarePack, factoryPack, fieldServicePack} }

func PackByID(id string) (Pack, bool) {
	for _, p := range Packs() {
		if p.ID == id {
			return p, true
		}
	}
	return Pack{}, false
}

func (s *Store) VoicePack(ctx context.Context) string { return s.VoiceConfig(ctx, "org_pack") }

// SetVoicePack switches the organisation and reloads its demo data; tips people captured are kept.
func (s *Store) SetVoicePack(ctx context.Context, id string) error {
	if _, ok := PackByID(id); !ok {
		return fmt.Errorf("unknown organisation type %q", id)
	}
	if err := s.SetVoiceConfig(ctx, "org_pack", id); err != nil {
		return err
	}
	return s.SeedFieldDemo(ctx)
}

const seedRevision = "4"

// SeedFieldDemo loads the chosen pack once; it does nothing until a pack is chosen.
func (s *Store) SeedFieldDemo(ctx context.Context) error {
	pack, ok := PackByID(s.VoicePack(ctx))
	if !ok {
		return nil
	}
	stamp := pack.ID + ":" + seedRevision
	if s.VoiceConfig(ctx, "seed_version") == stamp {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM field_docs WHERE kind != 'captured' AND id NOT LIKE 'UP-%' AND id NOT LIKE 'LRN-%'`, `DELETE FROM field_assets`, `DELETE FROM field_inventory`, `DELETE FROM field_work_orders`, `DELETE FROM field_tickets`, `DELETE FROM field_faults`, `DELETE FROM field_customers`, `DELETE FROM voice_people`, `DELETE FROM org_messages`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	now := nowStamp()
	insert := func(q string, rows [][]any, addNow bool) error {
		for _, r := range rows {
			if addNow {
				r = append(append([]any{}, r...), now)
			}
			if _, err := tx.ExecContext(ctx, q, r...); err != nil {
				return err
			}
		}
		return nil
	}
	steps := []struct {
		q      string
		rows   [][]any
		addNow bool
	}{
		{`INSERT INTO field_docs (id, org, kind, title, lang, authority, source, updated_at, body, index_en) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, pack.Docs, false},
		{`INSERT INTO field_assets (id, org, name, location, status, notes) VALUES (?, ?, ?, ?, ?, ?)`, pack.Assets, false},
		{`INSERT INTO field_inventory (sku, org, name, location, qty, unit, reorder_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, pack.Stock, true},
		{`INSERT INTO field_customers (id, org, name, phone, city, product, warranty_until, last_visit, notes, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, pack.Customers, true},
		{`INSERT INTO field_tickets (id, org, title, priority, status, notes, evidence, created_at) VALUES (?, ?, ?, ?, ?, ?, '[]', ?)`, pack.Tickets, false},
		{`INSERT INTO field_work_orders (id, org, asset_id, title, priority, status, notes, evidence, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, '[]', ?)`, pack.WorkOrders, false},
		{`INSERT INTO voice_people (id, org, name, role, lang, focus, about) VALUES (?, ?, ?, ?, ?, ?, ?)`, pack.People, false},
		{`INSERT INTO org_messages (id, org, from_person, to_person, channel, text, lang, index_en, reply_to, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, pack.Messages, false},
	}
	for _, st := range steps {
		if err := insert(st.q, st.rows, st.addNow); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO voice_config (key, value) VALUES ('seed_version', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, stamp); err != nil {
		return err
	}
	return tx.Commit()
}

var softwarePack = Pack{
	ID: PackSoftware, Name: "Software company",
	Docs: [][]any{
		{"DOC-RB-PAY", "eng", "runbook", "Runbook: payments-api 5xx / error-rate alert", "en", 2, "SRE runbooks (2025)", "2025-03-10T00:00:00Z",
			"If payments-api error rate is above 2% for 10 minutes, declare SEV2 and page payments-primary. First check the DB pool: pg_pool_waiting above 20 means pool exhaustion. If a deploy went out in the last hour, roll back with: deployctl rollback payments-api --to previous. If checkout_v2 is on, turn it off first; it adds about 30% more DB calls.", "payments api 5xx error rate alert 2% sev2 page on-call db pool exhaustion pg_pool_waiting rollback deployctl checkout_v2 flag off"},
		{"DOC-SEV-POLICY", "eng", "policy", "इंसिडेंट नीति 2026: पेमेंट्स के लिए SEV स्तर", "hi", 3, "Engineering leadership (Oct 2026)", "2026-10-06T00:00:00Z",
			"नई नीति: पेमेंट्स सेवा पर error rate 5 मिनट तक 1% से ऊपर रहे तो तुरंत SEV1 घोषित करें, incident commander नियुक्त करें और #inc-payments चैनल खोलें। यह पुरानी runbook की 2% / SEV2 सीमा को बदलती है। हर 30 मिनट पर स्टेटस अपडेट देना ज़रूरी है।", "incident policy 2026 payments error rate 1% 5 minutes declare sev1 incident commander inc-payments channel supersedes runbook 2% sev2 status update 30 minutes"},
		{"DOC-FREEZE", "eng", "policy", "Change freeze: checkout and payments, 20 Nov – 5 Dec 2026", "en", 3, "Release management (Nov 2026)", "2026-11-18T00:00:00Z",
			"No deploys to payments-api or checkout-web from 20 Nov to 5 Dec 2026 (sale season). Exceptions: SEV1/SEV2 hotfixes with an incident id and engineering manager approval (Neha Sharma for payments). Feature flags may be turned OFF at any time during the freeze; turning flags ON or raising rollout is not allowed.", "change freeze deploy payments checkout november december sale hotfix exception sev1 sev2 incident id manager approval neha feature flag off allowed on not allowed rollout"},
		{"DOC-PM-0231", "eng", "postmortem", "Postmortem INC-0231: payments 5xx after release 4.12", "en", 2, "Postmortems (Aug 2026)", "2026-08-16T00:00:00Z",
			"Impact: 38 minutes of elevated 5xx (peak 4.1%) on payments-api. Root cause: release 4.12 added a query per checkout; DB connection pool (50) was exhausted. Mitigation: rollback, then pool raised to 120 and an alert on pg_pool_waiting added (ENG-1422). Lesson: turn off checkout_v2 early, it multiplies DB calls.", "postmortem inc-0231 payments 5xx release 4.12 db connection pool exhausted rollback pool 120 alert pg_pool_waiting eng-1422 checkout_v2 off early"},
		{"DOC-SLACK-PAY", "eng", "chat", "#payments-oncall: 502s (Aug)", "hi-en", 1, "Slack", "2026-08-14T08:05:00Z",
			"Rohan: payments pe 502 aa rahe hain, error rate 3% dikha raha hai. Neha: pehle checkout_v2 flag off karo, last time bhi wahi tha. Arjun: pool waits 60 pe hai, rollback kar do. Rohan: rollback done, ab 0.3% pe hai.", "payments 502 error rate 3% checkout_v2 flag off pool waits rollback fixed slack"},
		{"DOC-WHO", "eng", "people", "Who owns what: payments and platform", "en", 1, "Engineering directory", "2026-09-01T00:00:00Z",
			"Neha Sharma, engineering manager payments, approves freeze exceptions. Arjun Iyer, SRE lead, databases and connection pools. Rohan Mehta, payments on-call this week. Priya Nair, support lead, enterprise escalations.", "expert owner who knows payments manager neha sharma sre database pool arjun iyer on-call rohan mehta support escalation priya nair"},
		{"DOC-PRD-31", "eng", "prd", "PRD-31: Checkout v2", "en", 2, "Product docs (Sep 2026)", "2026-09-12T00:00:00Z",
			"Goal: cut checkout drop-off by 15%. Behind flag checkout_v2. Rollout: 10% → 50% → 100%, each step after 3 days with error rate under 0.5%. Owner: Ananya (PM). Known risk: extra DB call per order on payments-api.", "prd checkout v2 drop-off flag checkout_v2 rollout 10 50 100 error rate 0.5% owner ananya pm risk db call payments"},
		{"DOC-SUPPORT-CHAT", "support", "chat", "#support-escalations: refund webhooks (Tamil)", "ta-en", 1, "Slack", "2026-11-23T12:10:00Z",
			"Karthik: Zenith Health-ku refund webhook late-aa varudhu, customer romba kovama irukkanga. Priya: notifications-worker queue stuck-aa irukku, ENG-1490 track pannunga. Arjun: webhook_retry_v2 on panna fix aagum, aana freeze mudinja apram dhaan.", "zenith health refund webhook delayed customer angry notifications-worker queue stuck eng-1490 webhook_retry_v2 fix after freeze"},
	},
	Assets: [][]any{
		{"payments-api", "eng", "Payments API", "v4.18.2 · prod · ap-south-1", "degraded", "Team payments · on-call payments-primary (Rohan Mehta) · error rate 1.6% (5 min) · pg_pool_waiting 34"},
		{"auth-service", "eng", "Auth service", "v2.9.0 · prod", "healthy", "Team identity · on-call identity-primary (Sana Qureshi)"},
		{"notifications-worker", "eng", "Notifications worker", "v1.33.1 · prod", "healthy", "Team platform · webhook queue depth 120 · on-call platform-primary (Arjun Iyer)"},
		{"checkout-web", "eng", "Checkout web", "v7.2.0 · prod", "healthy", "Team checkout · uses flag checkout_v2"},
	},
	Stock: [][]any{
		{"checkout_v2", "eng", "New checkout flow (PRD-31)", "checkout-web, payments-api", 50, "%", 0},
		{"fast_refunds", "eng", "Instant refunds to UPI", "payments-api", 100, "%", 0},
		{"new_login_ui", "eng", "Redesigned login", "auth-service", 10, "%", 0},
		{"webhook_retry_v2", "eng", "Exponential webhook retries", "notifications-worker", 0, "%", 0},
	},
	Customers: [][]any{
		{"ACC-101", "support", "Acme Retail", "Meera Pillai (VP Eng)", "Enterprise · ARR $240k", "Payments, Checkout", "2027-01-31", "2026-11-20", "QBR done; asked about checkout_v2 timeline"},
		{"ACC-207", "support", "Zenith Health", "Vikram Rao (CTO)", "Growth · ARR $60k", "Payments, Webhooks", "2026-12-15", "2026-11-24", "Open escalation: refund webhooks delayed (ENG-1490)"},
	},
	Tickets: [][]any{
		{"ENG-1422", "eng", "Raise payments DB pool size and alert on pool waits", "high", "done", "Pool 50 → 120, alert pg_pool_waiting > 20. From INC-0231 postmortem.", "2026-08-19T10:00:00Z"},
		{"ENG-1490", "eng", "Refund webhooks delayed for some merchants", "high", "open", "Zenith Health affected. Suspect notifications-worker retry backoff.", "2026-11-22T08:30:00Z"},
	},
	WorkOrders: [][]any{
		{"INC-0231", "eng", "payments-api", "Payments 5xx after release 4.12", "SEV2", "resolved", "Root cause: DB connection pool exhaustion. Rolled back, then fixed in ENG-1422.", "2026-08-14T09:20:00Z"},
		{"INC-0198", "eng", "payments-api", "Payments 5xx spike after release 4.9", "SEV2", "resolved", "DB pool waits above 50; checkout_v2 at 10% at the time. Rolled back release 4.9.", "2026-06-03T14:10:00Z"},
		{"INC-0244", "eng", "notifications-worker", "Webhook queue backlog", "SEV3", "resolved", "Queue depth 4k after a Redis failover; worker restarted.", "2026-10-09T06:40:00Z"},
	},
	People: [][]any{
		{"rohan", "eng", "Rohan Mehta", "On-call SRE, payments", "hi-en", "payments-api, checkout_v2, incidents", "Primary on-call this week; prefers short Hinglish answers."},
		{"neha", "eng", "Neha Sharma", "Engineering manager, payments", "en", "payments-api, change freeze, approvals", "Approves freeze exceptions; wants risk and customer impact first."},
		{"priya", "support", "Priya Nair", "Support lead, enterprise", "ta-en", "accounts, escalations, webhooks", "Handles Zenith Health and Acme escalations; often in Tanglish."},
		{"ananya", "eng", "Ananya Rao", "Product manager, checkout", "en", "checkout_v2, PRD-31, rollout", "Owns checkout v2 rollout decisions."},
	},
	Messages: [][]any{
		{"MSG-S01", "eng", "ananya", "neha", "direct", "Can we take checkout_v2 to 100% before the sale?", "en", "checkout_v2 rollout 100% before sale", "", "2026-11-19T09:30:00Z"},
		{"MSG-S02", "eng", "neha", "ananya", "direct", "No. The freeze starts tomorrow and the error rate is above 0.5%. Hold at 50%.", "en", "no freeze error rate above 0.5% hold checkout_v2 at 50%", "MSG-S01", "2026-11-19T09:52:00Z"},
		{"MSG-S03", "support", "priya", "rohan", "direct", "Rohan, Zenith refund webhook innum late-aa irukku. ENG-1490 update enna?", "ta-en", "zenith refund webhook still late eng-1490 update", "", "2026-11-23T06:45:00Z"},
		{"MSG-S04", "eng", "rohan", "priya", "direct", "Arjun dekh raha hai, webhook_retry_v2 freeze ke baad on karenge.", "hi-en", "arjun looking webhook_retry_v2 turn on after freeze", "MSG-S03", "2026-11-23T07:20:00Z"},
		{"MSG-S05", "eng", "rohan", "neha", "direct", "Neha, payments pe error rate 1.4% hai aur freeze chal raha hai. Hotfix ke liye approval chahiye?", "hi-en", "payments error rate 1.4% freeze hotfix approval", "", "2026-11-23T20:40:00Z"},
		{"MSG-S06", "eng", "neha", "rohan", "direct", "Only with an incident id. Turn checkout_v2 off first, that is allowed in the freeze.", "en", "hotfix needs incident id turn checkout_v2 off allowed in freeze", "MSG-S05", "2026-11-23T20:52:00Z"},
		{"MSG-S07", "eng", "rohan", "neha", "direct", "Ok, flag off kar diya, error rate 0.6% pe aa gaya.", "hi-en", "checkout_v2 flag off error rate down to 0.6%", "MSG-S06", "2026-11-23T20:58:00Z"},
		{"MSG-S08", "support", "priya", "neha", "direct", "Acme asked again about the checkout_v2 timeline. What can I tell them?", "en", "acme asking checkout_v2 timeline", "", "2026-11-25T04:30:00Z"},
		{"MSG-S09", "eng", "neha", "priya", "direct", "After 5 Dec, once the freeze ends. Ananya owns the date.", "en", "checkout_v2 after 5 december freeze ends ananya owns date", "MSG-S08", "2026-11-25T05:15:00Z"},
		{"MSG-S10", "eng", "rohan", "", "team", "Payments degraded again, pool waits 34. Watching it, ping karo agar 5xx badhe.", "hi-en", "payments-api degraded pool waits 34 watching ping if 5xx rises", "", "2026-11-25T20:20:00Z"},
		{"MSG-S11", "eng", "ananya", "rohan", "direct", "Is checkout_v2 the reason for the pool waits again?", "en", "checkout_v2 cause of pool waits", "", "2026-11-26T05:10:00Z"},
		{"MSG-S12", "eng", "rohan", "ananya", "direct", "Haan likely, har order pe ek extra DB call hai. Freeze ke baad query batch karte hain.", "hi-en", "yes extra db call per order batch query after freeze", "MSG-S11", "2026-11-26T05:40:00Z"},
	},
	Watch: []string{"payments-api", "notifications-worker", "webhook", "checkout_v2", "auth-service"},
}

var factoryPack = Pack{
	ID: PackFactory, Name: "Factory / plant",
	Docs: [][]any{
		{"DOC-P3-MAN", "plant", "manual", "Pump P-3 operating manual, section 7: bearings and vibration", "en", 2, "Vendor manual (2023)", "2023-05-10T00:00:00Z",
			"Normal bearing temperature is below 70 °C. If bearing temperature exceeds 80 °C, or vibration exceeds 4.5 mm/s, stop the pump and inspect the bearing. Replace bearing 6205-2RS if noise or play is found. After replacement, check coupling alignment (max 0.05 mm offset). Re-grease every 2000 running hours.", "pump p-3 bearing temperature 80 vibration 4.5 stop inspect replace 6205 alignment grease"},
		{"DOC-SAFE-CIRC", "plant", "circular", "सुरक्षा परिपत्र 14/2026: पंप बेयरिंग तापमान सीमा", "hi", 3, "Plant Safety Office (Oct 2026)", "2026-10-03T00:00:00Z",
			"सभी पंपों के लिए नई सीमा: यदि बेयरिंग का तापमान 75 °C से ऊपर जाए तो पंप तुरंत बंद करें और शिफ्ट इंचार्ज को सूचित करें। यह परिपत्र पुराने मैनुअल की 80 °C सीमा को बदलता है। बंद करने से पहले लॉकआउट-टैगआउट (LOTO) ज़रूरी है।", "safety circular 2026 pump bearing temperature limit 75 C stop immediately inform shift in-charge supersedes manual 80 lockout tagout LOTO"},
		{"DOC-LOTO", "plant", "sop", "SOP-12 Lockout / tagout before maintenance", "en", 3, "Plant SOP library", "2025-01-20T00:00:00Z",
			"Before any maintenance: inform the shift in-charge, isolate the motor at MCC panel, apply your personal lock and tag, try to start to verify zero energy, then work. Remove lock only after the job is complete and guards are back.", "lockout tagout loto isolate mcc lock tag zero energy maintenance safety"},
		{"DOC-P3-CHAT", "plant", "chat", "#line2-maintenance: P-3 noise (August)", "hi-en", 1, "Team chat", "2026-08-14T08:05:00Z",
			"Ravi: P-3 mein bahut awaaz aa rahi hai, vibration 6.8 dikha raha hai. Suresh: bearing 6205 change karo, last time bhi wahi tha. Coupling alignment bhi check karna. Ravi: done, ab 2.1 pe hai.", "pump p-3 noise vibration 6.8 bearing 6205 replaced coupling alignment fixed 2.1"},
		{"DOC-C2-TA", "plant", "chat", "#packing-hall: C-2 gearbox (Tamil)", "ta-en", 1, "Team chat", "2026-10-21T10:00:00Z",
			"Murugan: C-2 gearbox-la oil leak aagudhu. Selvi: breather cap adaippu irukkum, clean pannunga, appuram oil level check pannunga. OIL-68 dhaan use pannanum.", "conveyor c-2 gearbox oil leak breather cap blocked clean oil level oil-68"},
		{"DOC-WHO-BEARING", "plant", "people", "Who knows pumps: rotating equipment", "en", 1, "People directory", "2026-07-01T00:00:00Z",
			"Suresh Patil, senior technician, rotating equipment and pump alignment, ext 2231, day shift. Meena Rao, reliability engineer, vibration analysis, ext 2240.", "expert who knows pump bearing alignment vibration suresh patil meena rao"},
	},
	Assets: [][]any{
		{"P-3", "plant", "Pump P-3 (cooling water)", "Line 2, Bay 4", "running", "KSB Etanorm 65-200, bearing 6205-2RS"},
		{"C-2", "plant", "Conveyor C-2", "Packing hall", "running", "Gearbox oil change due"},
		{"M-7", "plant", "Motor M-7 (15 kW)", "Line 1", "running", ""},
	},
	Stock: [][]any{
		{"BRG-6205", "plant", "Bearing 6205-2RS", "Store B, Rack 3", 4, "pcs", 2},
		{"SEAL-M65", "plant", "Mechanical seal 65 mm", "Store B, Rack 1", 1, "pcs", 1},
		{"BELT-B52", "plant", "V-belt B52", "Store A, Rack 2", 6, "pcs", 2},
		{"OIL-68", "plant", "Gear oil ISO VG 68", "Store A, Oil room", 40, "litre", 20},
	},
	Tickets: [][]any{
		{"TKT-0987", "plant", "P-3 high vibration and noise", "high", "closed", "Bearing 6205 replaced, coupling realigned (0.05 mm). Vibration back to 2.1 mm/s.", "2026-08-14T09:20:00Z"},
		{"TKT-0961", "plant", "C-2 gearbox oil leak", "medium", "closed", "Breather cap blocked; cleaned and topped up OIL-68.", "2026-10-21T10:30:00Z"},
	},
	WorkOrders: [][]any{
		{"WO-0950", "plant", "P-3", "P-3 bearing noise, re-grease", "medium", "done", "Bearing re-greased; noise reduced but not gone.", "2026-06-10T07:00:00Z"},
		{"WO-0972", "plant", "P-3", "P-3 bearing temperature 77 °C", "high", "done", "Bearing 6205 replaced early; alignment off by 0.12 mm.", "2026-10-28T05:45:00Z"},
	},
	People: [][]any{
		{"ravi", "plant", "Ravi Kumar", "Maintenance technician, Line 2", "hi-en", "P-3, pumps, bearings", "Night shift; Hinglish."},
		{"suresh", "plant", "Suresh Patil", "Senior technician, rotating equipment", "hi", "P-3, alignment, M-7", "The pump expert; Hindi."},
		{"murugan", "plant", "Murugan S", "Technician, packing hall", "ta-en", "C-2, conveyors, gearboxes", "Day shift; Tanglish."},
		{"meena", "plant", "Meena Rao", "Reliability engineer", "en", "vibration, recurring failures", "Wants trends and root causes."},
	},
	Messages: [][]any{
		{"MSG-F01", "plant", "murugan", "suresh", "direct", "Anna, C-2 gearbox-la oil leak aagudhu. Breather cap check pannatuma?", "ta-en", "c-2 gearbox oil leak check breather cap", "", "2026-10-21T04:32:00Z"},
		{"MSG-F02", "plant", "suresh", "murugan", "direct", "Haan, breather saaf karo aur OIL-68 top up karo.", "hi-en", "clean breather top up oil-68", "MSG-F01", "2026-10-21T04:50:00Z"},
		{"MSG-F03", "plant", "ravi", "suresh", "direct", "Suresh bhai, P-3 ka bearing phir garam ho raha hai, 77 dikha raha hai. Kya karun?", "hi-en", "p-3 bearing hot again 77 what to do", "", "2026-10-28T18:10:00Z"},
		{"MSG-F04", "plant", "suresh", "ravi", "direct", "पहले LOTO लगाओ, फिर 6205 बदलो। alignment ज़रूर चेक करना।", "hi", "apply loto first replace 6205 bearing check alignment", "MSG-F03", "2026-10-28T18:22:00Z"},
		{"MSG-F05", "plant", "ravi", "suresh", "direct", "Bearing change ho gaya. Alignment 0.12 off tha, theek kar diya.", "hi-en", "bearing replaced alignment 0.12 off fixed", "MSG-F04", "2026-10-28T19:00:00Z"},
		{"MSG-F06", "plant", "meena", "suresh", "direct", "Saw WO-0972. That is another P-3 bearing this year. Can we check the coupling and the base plate? I suspect soft foot.", "en", "p-3 repeat bearing failure check coupling base plate soft foot root cause", "", "2026-10-29T03:40:00Z"},
		{"MSG-F07", "plant", "suresh", "meena", "direct", "Haan madam, agle shutdown mein base plate check karte hain.", "hi-en", "check base plate next shutdown", "MSG-F06", "2026-10-29T04:35:00Z"},
		{"MSG-F08", "plant", "ravi", "meena", "direct", "Madam, P-3 vibration 4.1 aa raha hai, abhi limit ke andar hai na?", "hi-en", "p-3 vibration 4.1 within limit", "", "2026-11-20T16:45:00Z"},
		{"MSG-F09", "plant", "meena", "ravi", "direct", "Yes, under 4.5 mm/s. Log it every shift so we can see the trend.", "en", "vibration under 4.5 log every shift trend", "MSG-F08", "2026-11-21T03:10:00Z"},
		{"MSG-F10", "plant", "ravi", "", "team", "Line 2 team: P-3 ke paas floor geela hai, dhyan rakhna.", "hi-en", "line 2 floor wet near p-3 be careful safety", "", "2026-11-25T17:35:00Z"},
		{"MSG-F11", "plant", "murugan", "meena", "direct", "Madam, C-2 belt slip aagudhu. BELT-B52 maathalaama?", "ta-en", "c-2 belt slipping replace belt-b52", "", "2026-11-26T05:30:00Z"},
		{"MSG-F12", "plant", "meena", "murugan", "direct", "Yes, replace both belts together. Two are in Store A.", "en", "replace both belts together store a", "MSG-F11", "2026-11-26T06:00:00Z"},
	},
	Watch: []string{"P-3", "C-2", "M-7", "bearing", "gearbox"},
}

var fieldServicePack = Pack{
	ID: PackFieldService, Name: "Field service",
	Docs: [][]any{
		{"DOC-E4-BULL", "service", "bulletin", "Service bulletin SB-22: CX12/CX18 error E4", "en", 3, "Product service bulletin (2026)", "2026-04-18T00:00:00Z",
			"E4 means the indoor coil temperature sensor (T1) reads out of range. Check the sensor connector first. If resistance at 25 °C is not about 10 kΩ, replace sensor T1 (part SNS-T1). Do not top up refrigerant for E4; gas pressure is usually normal. Under warranty, replacement is free; log the visit in CRM.", "ac error e4 sensor t1 coil temperature replace sns-t1 do not top up gas warranty crm cx12 cx18"},
		{"DOC-E4-CHAT", "service", "chat", "#chennai-techs: E4 tips", "ta-en", 1, "Team chat", "2026-09-02T12:10:00Z",
			"Karthik: CX18-la E4 vandhuchu, gas fill pannadhu waste. T1 sensor maathunen, sari aayiduchu. Priya: connector loose-aa irundha clean panni podu, adhuve podhum sometimes.", "ac e4 error gas refill waste replaced t1 sensor fixed connector loose clean cx18"},
		{"DOC-WARRANTY", "service", "policy", "वारंटी नीति 2026: गैस टॉप-अप", "hi", 3, "Service head office (Oct 2026)", "2026-10-10T00:00:00Z",
			"नई नीति: वारंटी में गैस टॉप-अप तभी मुफ़्त है जब लीक मिला हो और ठीक किया गया हो। बिना लीक के टॉप-अप पर ₹1,800 चार्ज लें। यह 2025 की 'हर विज़िट पर मुफ़्त टॉप-अप' नीति को बदलती है।", "warranty policy 2026 gas top-up free only if leak found and fixed otherwise charge 1800 supersedes 2025 free top-up every visit"},
		{"DOC-WARRANTY-OLD", "service", "policy", "Warranty FAQ 2025", "en", 2, "Service head office (2025)", "2025-02-01T00:00:00Z",
			"Gas top-up is free on every visit while the unit is under warranty.", "warranty gas top-up free every visit 2025"},
		{"DOC-WHO-SERVICE", "service", "people", "Who to call: Chennai service", "en", 1, "People directory", "2026-06-01T00:00:00Z",
			"Priya Nair, senior technician, inverter boards and sensors. Dinesh, depot manager, parts and van stock, +91 98400 55001.", "expert who knows inverter board sensor priya nair depot parts stock dinesh"},
	},
	Stock: [][]any{
		{"CAP-35", "service", "Run capacitor 35 uF", "Van 12", 3, "pcs", 2},
		{"GAS-R32", "service", "R32 refrigerant can", "Van 12", 2, "can", 1},
		{"SNS-T1", "service", "Indoor temperature sensor T1", "Chennai depot", 0, "pcs", 2},
		{"PCB-CX18", "service", "Indoor PCB CX18", "Chennai depot", 1, "pcs", 1},
	},
	Customers: [][]any{
		{"CUST-204", "service", "Lakshmi Narayanan", "+91 98400 11204", "Chennai, Adyar", "Split AC 1.5T inverter, model CX18", "2027-03-31", "2026-06-12", "Gas top-up in June"},
		{"CUST-311", "service", "Arun Kumar", "+91 98410 22311", "Chennai, Velachery", "Split AC 1T, model CX12", "2025-12-31", "2026-02-02", ""},
	},
	Tickets: [][]any{
		{"TKT-0991", "service", "CX18 shows E4 after gas top-up", "medium", "closed", "E4 cleared by replacing indoor sensor T1; gas pressure was fine.", "2026-09-02T11:00:00Z"},
		{"TKT-0975", "service", "CX12 E4 error, Velachery", "medium", "closed", "Cleaned loose T1 connector; E4 cleared.", "2026-07-11T09:00:00Z"},
		{"TKT-1003", "service", "CX18 E4 again at Adyar", "high", "open", "Customer CUST-204 reports E4 again; SNS-T1 out of stock at depot.", "2026-11-25T16:20:00Z"},
	},
	People: [][]any{
		{"karthik", "service", "Karthik R", "Field technician, Chennai south", "ta-en", "CX18, CX12, E4, Adyar, Velachery", "Van 12; Tanglish."},
		{"dinesh", "service", "Dinesh", "Depot manager", "en", "parts, SNS-T1, van stock", "Owns depot stock and reorders."},
		{"priya-s", "service", "Priya Nair", "Senior technician, boards and sensors", "hi-en", "PCB, sensors, warranty", "Escalation point for hard faults."},
	},
	Messages: [][]any{
		{"MSG-V01", "service", "karthik", "priya-s", "direct", "Akka, CX18 E4 vandhuchu. Gas fill pannalaama?", "ta-en", "cx18 e4 error gas fill", "", "2026-09-02T07:00:00Z"},
		{"MSG-V02", "service", "priya-s", "karthik", "direct", "Nahi, gas mat bharo. T1 sensor ya connector check karo.", "hi-en", "do not fill gas check t1 sensor connector", "MSG-V01", "2026-09-02T07:15:00Z"},
		{"MSG-V03", "service", "dinesh", "karthik", "direct", "New warranty rule: gas top-up is chargeable unless you find a leak. Collect Rs 1,800.", "en", "warranty gas top-up chargeable unless leak 1800", "", "2026-10-12T03:30:00Z"},
		{"MSG-V04", "service", "karthik", "dinesh", "direct", "Sari sir, customer-kitta solren.", "ta-en", "ok will tell customer", "MSG-V03", "2026-10-12T04:00:00Z"},
		{"MSG-V05", "service", "karthik", "dinesh", "direct", "Dinesh sir, SNS-T1 stock illa. Adyar customer-ku E4 thirumbi vandhuchu. Eppo varum?", "ta-en", "sns-t1 out of stock adyar e4 again when will it arrive", "", "2026-11-25T11:00:00Z"},
		{"MSG-V06", "service", "dinesh", "karthik", "direct", "Ordered 10, arriving Friday. I will keep 2 for your van.", "en", "ordered 10 sns-t1 arriving friday keep 2 for van", "MSG-V05", "2026-11-25T11:20:00Z"},
		{"MSG-V07", "service", "karthik", "priya-s", "direct", "Akka, CX18 PCB-la burn mark irukku, maathanuma?", "ta-en", "cx18 pcb burn mark replace", "", "2026-11-27T12:40:00Z"},
		{"MSG-V08", "service", "priya-s", "karthik", "direct", "Haan, PCB-CX18 badlo, ek depot mein hai. Pehle photo bhejo.", "hi-en", "replace pcb-cx18 one at depot send photo first", "MSG-V07", "2026-11-27T13:00:00Z"},
	},
	Watch: []string{"E4", "CX18", "CX12", "SNS-T1", "gas"},
}
