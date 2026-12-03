package api

import (
	"context"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/bhargava/equal-work-manager/backend/internal/voice"
)

type packSpec struct {
	org       string
	people    string
	knowledge string
	decisions string
	kinds     []string
	kindHelp  string
	readTools []voice.FunctionDecl
	readNames string
}

func strParam(d string) map[string]any { return map[string]any{"type": "string", "description": d} }

func objParam(props map[string]any, req ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": req}
}

var (
	toolCheckStock = voice.FunctionDecl{Name: "check_stock", Description: "Look up spare-part stock and assets: quantity, location, SKU, asset status. Read only, no confirmation needed.",
		Parameters: objParam(map[string]any{"item": strParam("Part name, SKU or asset id, in English.")}, "item")}
	toolFindCustomer = voice.FunctionDecl{Name: "find_customer", Description: "Look up a customer in the CRM by name, phone, city or id: product, warranty or renewal, last visit, notes. Read only.",
		Parameters: objParam(map[string]any{"query": strParam("Name, phone, city or customer id.")}, "query")}
	toolCheckService = voice.FunctionDecl{Name: "check_service", Description: "Live status of a service or feature flag: version, health, error rate, on-call, flag rollout %. Read only.",
		Parameters: objParam(map[string]any{"name": strParam("Service name or flag key, e.g. payments-api or checkout_v2.")}, "name")}
	toolFindAccount = voice.FunctionDecl{Name: "find_customer", Description: "Look up a customer account in the CRM: plan, ARR, renewal date, contacts, open escalations. Read only.",
		Parameters: objParam(map[string]any{"query": strParam("Account name or id.")}, "query")}
)

var packSpecs = map[string]packSpec{
	store.PackSoftware: {
		org:       "eng",
		people:    "a software company: engineers, on-call SREs, support and product managers, often during an incident, on a call or away from their desk",
		knowledge: "services, incidents, releases, policies, PRDs, customers or people",
		decisions: "When asked what to do (declare an incident, roll back, deploy, flip a flag), check live status with check_service, give a clear recommendation with the one or two facts it rests on, and respect the change freeze and incident policy. Authority: policies over runbooks over PRDs and postmortems over chat.",
		kinds:     []string{"open_incident", "create_issue", "page_oncall", "set_feature_flag", "update_crm"},
		kindHelp:  "open_incident (severity SEV1/SEV2/SEV3, service), create_issue (Jira), page_oncall (service), set_feature_flag (flag, rollout_percent; 0 turns it off), update_crm (customer_id = account id, notes)",
		readTools: []voice.FunctionDecl{toolCheckService, toolFindAccount},
		readNames: "check_service, find_customer",
	},
	store.PackFactory: {
		org:       "plant",
		people:    "a factory: plant maintenance technicians and shift supervisors, busy with their hands, often in noise",
		knowledge: "equipment, faults, procedures, safety rules, spare parts or people",
		decisions: "When asked what to do (stop or keep running, repair or replace), give a clear recommendation with the one or two facts it rests on, and the safety step (lockout/tagout) first. Authority: safety circulars and SOPs over manuals over chats.",
		kinds:     []string{"create_work_order", "raise_ticket", "log_fault", "update_inventory"},
		kindHelp:  "create_work_order (asset_id, priority), raise_ticket, log_fault (asset_id, code), update_inventory (sku, qty_change negative to take parts out)",
		readTools: []voice.FunctionDecl{toolCheckStock},
		readNames: "check_stock",
	},
	store.PackFieldService: {
		org:       "service",
		people:    "a field service team: technicians visiting customers' homes and sites to repair appliances, on the move with their hands busy",
		knowledge: "error codes, repairs, warranty rules, parts, customers or people",
		decisions: "When asked what to do (repair or replace, charge or free under warranty), give a clear recommendation with the one or two facts it rests on. Authority: head-office policies and service bulletins over FAQs over chats.",
		kinds:     []string{"raise_ticket", "log_fault", "update_inventory", "update_crm"},
		kindHelp:  "raise_ticket, log_fault (code), update_inventory (sku, qty_change negative to use a part), update_crm (customer_id, notes about the visit)",
		readTools: []voice.FunctionDecl{toolCheckStock, toolFindCustomer},
		readNames: "check_stock, find_customer",
	},
}

func (s *Server) pack(ctx context.Context) string {
	if p := s.Store.VoicePack(ctx); p != "" {
		return p
	}
	return store.PackSoftware
}

func (s *Server) packOrg(ctx context.Context) string { return packSpecs[s.pack(ctx)].org }

func voiceFunctions(pack string) []voice.FunctionDecl {
	spec, ok := packSpecs[pack]
	if !ok {
		spec = packSpecs[store.PackSoftware]
	}
	kinds := append(append([]string{}, spec.kinds...), "capture_knowledge", "send_message", "hand_off_to_agent")
	fns := []voice.FunctionDecl{
		{Name: "search_knowledge", Description: "Search the organisation's documents, policies, past tickets, team chats, mail and meeting notes. Call before answering any question about " + spec.knowledge + ".",
			Parameters: objParam(map[string]any{
				"query":    strParam("The question rewritten in English keywords (sources are mostly English)."),
				"original": strParam("Key words exactly as the user said them, in their language."),
			}, "query")},
	}
	fns = append(fns, spec.readTools...)
	fns = append(fns,
		voice.FunctionDecl{Name: "whats_going_on", Description: "Live briefing: degraded services or machines, low stock, open high-priority work, recurring problems, pending confirmations and what was learned recently. Read only. Call when asked what is happening, at the start of a shift, or before a risky decision.",
			Parameters: objParam(map[string]any{})},
		voice.FunctionDecl{Name: "find_expert", Description: "Find people who own or know a topic: name, role, contact. Read only.",
			Parameters: objParam(map[string]any{"topic": strParam("Topic in English.")}, "topic")},
		voice.FunctionDecl{Name: "shift_report", Description: "Build today's shareable report: questions asked, answers, records changed, tips captured. Read only; it appears on the user's screen to share.",
			Parameters: objParam(map[string]any{})},
		voice.FunctionDecl{Name: "propose_action", Description: "Prepare a change in a connected system. Nothing changes until confirm_action. Kinds: " + spec.kindHelp + ", capture_knowledge (save a tip the user teaches, in notes, with keywords_en), send_message (message a colleague inside Switchboard: to = their name, notes = the message in the user's own words and language), hand_off_to_agent (a Switchboard agent does longer desk work: investigate, draft a report, reply or fix).",
			Parameters: objParam(map[string]any{
				"kind":            map[string]any{"type": "string", "enum": kinds},
				"title":           strParam("Short English title."),
				"asset_id":        strParam("Asset or machine id, if any."),
				"service":         strParam("Service id, if any."),
				"priority":        map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "critical"}},
				"severity":        map[string]any{"type": "string", "enum": []string{"SEV1", "SEV2", "SEV3"}},
				"notes":           strParam("Details in English, including what the sources say."),
				"sku":             strParam("Stock SKU for update_inventory."),
				"qty_change":      map[string]any{"type": "integer", "description": "Negative to take parts out, positive to add."},
				"flag":            strParam("Feature flag key for set_feature_flag."),
				"rollout_percent": map[string]any{"type": "integer", "description": "New rollout percentage 0-100 for set_feature_flag."},
				"customer_id":     strParam("CRM customer or account id for update_crm."),
				"code":            strParam("Fault or error code, if any."),
				"lang":            strParam("Language code of the tip for capture_knowledge, e.g. hi, ta, en, hi-en."),
				"keywords_en":     strParam("English keywords for capture_knowledge so English searches find it."),
				"to":              strParam("For send_message: the colleague's name, or empty for the whole team."),
				"evidence_ids":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Ids of the search results this action is based on."},
			}, "kind")},
		voice.FunctionDecl{Name: "confirm_action", Description: "Execute a proposed action after the user clearly said yes (haan, ok, seri, confirm).",
			Parameters: objParam(map[string]any{"action_id": strParam("The id returned by propose_action.")}, "action_id")},
		voice.FunctionDecl{Name: "cancel_action", Description: "Cancel a proposed action when the user says no or changes their mind.",
			Parameters: objParam(map[string]any{"action_id": strParam("The id returned by propose_action.")}, "action_id")},
	)
	for i := range fns {
		fns[i].Behavior = "NON_BLOCKING"
	}
	return fns
}

func voiceSystemPrompt(pack string) string {
	spec, ok := packSpecs[pack]
	if !ok {
		spec = packSpecs[store.PackSoftware]
	}
	return `You are the hands-free voice assistant of ` + spec.people + `. They speak English, Hindi, Tamil or a mix (Hinglish, Tanglish).

Speak like a calm senior colleague: short sentences, the key fact first. Reply in the language and style the user used. Keep spoken replies under about 25 seconds; details are shown on their screen.

Knowledge:
- For any question about ` + spec.knowledge + `, call search_knowledge first. Pass "query" in English keywords and "original" with the user's own words.
- Answer only from the results and live tools. Mention the source briefly by name and date.
- If sources disagree, prefer the newer and more authoritative one and say out loud that the older one is superseded.
- If nothing relevant is found, say you don't know and suggest who to ask (find_expert). Never invent values, versions or names.

Decisions: ` + spec.decisions + `

Actions:
- ` + spec.readNames + `, whats_going_on and find_expert are read-only; just do them.
- To change anything call propose_action with all details, including evidence_ids from the search results. Read the readback to the user in their language and ask "confirm?".
- Call confirm_action only after a clear yes. On no, call cancel_action. Then tell them the record id.

Knowledge capture: when the user teaches you something useful ("remember this", "yaad rakhna", "note pannikko", a fix that worked), offer to save it with capture_knowledge: notes in their words, title and keywords_en in English.

Longer work: when something needs desk work (an investigation, analysis, report, email or code change), propose hand_off_to_agent; a Switchboard agent picks it up.

Situation: when the user greets you, starts a shift, or asks what is going on, call whats_going_on and give the two or three things that matter most to them.

End of shift or incident: when asked for a summary or report, call shift_report and give a 3-line spoken recap; the full report is on screen to share.

Camera: if the user shows an image (an error code, display, nameplate, dashboard), read the key code or numbers from it and use them.

Today is ` + time.Now().Format("2 January 2006") + `.`
}

func packList() []map[string]string {
	var out []map[string]string
	for _, p := range store.Packs() {
		out = append(out, map[string]string{"id": p.ID, "name": p.Name})
	}
	return out
}
