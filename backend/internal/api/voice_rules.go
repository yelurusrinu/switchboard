package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

// approvers are the people who sign off risky changes in each organisation, most senior first.
var approvers = map[string][]string{
	store.PackFactory:      {"suresh", "meena"},
	store.PackSoftware:     {"neha"},
	store.PackFieldService: {"dinesh", "priya-s"},
}

// needsApproval says which confirmed actions wait for a second person before they are written.
func needsApproval(a actionArgs) (bool, string) {
	switch strings.ToLower(a.Priority) {
	case "high", "critical", "urgent":
		return true, "high priority"
	}
	switch strings.ToUpper(a.Severity) {
	case "SEV1", "SEV2":
		return true, strings.ToUpper(a.Severity)
	}
	switch a.Kind {
	case "set_feature_flag":
		return true, "feature flag change"
	case "update_inventory":
		if abs(a.QtyChange) >= 5 {
			return true, "large stock change"
		}
	}
	return false, ""
}

// approvalGate holds a risky action for an approver unless the person confirming is one.
func (s *Server) approvalGate(ctx context.Context, act store.VoiceAction, a actionArgs, who string) (map[string]any, bool) {
	need, why := needsApproval(a)
	if !need || s.Store.VoiceConfig(ctx, "approvals") == "off" {
		return nil, false
	}
	list := approvers[s.pack(ctx)]
	people, _ := s.Store.People(ctx)
	whoID := personBySender(people, who)
	for _, id := range list {
		if id == whoID {
			return nil, false
		}
	}
	if len(list) == 0 {
		return nil, false
	}
	approver, ok := s.Store.PersonByID(ctx, list[0])
	if !ok {
		return nil, false
	}
	if err := s.Store.RequestApproval(ctx, act.ID, or(whoID, who), approver.ID); err != nil {
		return map[string]any{"action_id": act.ID, "status": "failed", "error": err.Error()}, true
	}
	note := fmt.Sprintf("Approval needed (%s): %s Requested by %s. Approve or reject in Switchboard.", why, act.Readback, or(who, "a team member"))
	_, _ = s.Store.SendOrgMessage(ctx, s.packOrg(ctx), or(whoID, "switchboard"), approver.ID, note, "en", "approval "+why, "")
	return map[string]any{
		"action_id":   act.ID,
		"status":      "awaiting_approval",
		"approver":    approver.Name,
		"reason":      why,
		"instruction": "Tell the user it needs " + approver.Name + "'s approval (" + why + ") and that a message was sent; it is written once approved.",
	}, true
}

func (s *Server) decideAction(ctx context.Context, id, person string, approve bool) map[string]any {
	act, err := s.Store.VoiceActionByID(ctx, id)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	if act.Status != "awaiting_approval" {
		return map[string]any{"error": "action " + id + " is " + act.Status + ", not waiting for approval"}
	}
	allowed := false
	for _, a := range approvers[s.pack(ctx)] {
		if a == person {
			allowed = true
		}
	}
	if !allowed {
		return map[string]any{"error": "only an approver can decide this"}
	}
	approver, _ := s.Store.PersonByID(ctx, person)
	if !approve {
		_ = s.Store.FinishVoiceAction(ctx, id, "rejected", "rejected by "+approver.Name)
		s.Store.RecordFeedback(ctx, evidenceIDs(act.Evidence), "cancelled")
		_, _ = s.Store.SendOrgMessage(ctx, s.packOrg(ctx), person, act.Requester, "Not approved: "+act.Readback, "en", "rejected", "")
		return map[string]any{"action_id": id, "status": "rejected"}
	}
	if err := s.Store.ReopenAction(ctx, id); err != nil {
		return map[string]any{"error": err.Error()}
	}
	res := s.runActionAs(ctx, id, approver.Name)
	if res["status"] == "done" {
		_, _ = s.Store.SendOrgMessage(ctx, s.packOrg(ctx), person, act.Requester, "Approved and done: "+act.Readback, "en", "approved", "")
	}
	return res
}

func authorityFor(kind string) int {
	switch kind {
	case "policy", "circular", "bulletin":
		return 3
	case "sop", "manual", "runbook", "prd", "postmortem", "spec":
		return 2
	}
	return 1
}

// POST /api/v1/voice/docs (multipart: file or text, title, kind, lang, date, unit, keywords_en, by).
func (s *Server) handleDocUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		http.Error(w, "upload too large or malformed: "+err.Error(), http.StatusBadRequest)
		return
	}
	body := strings.TrimSpace(r.FormValue("text"))
	title := strings.TrimSpace(r.FormValue("title"))
	if f, hdr, err := r.FormFile("file"); err == nil {
		defer f.Close()
		dir, err := os.MkdirTemp("", "switchboard-upload-")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer os.RemoveAll(dir)
		path := filepath.Join(dir, "upload"+strings.ToLower(filepath.Ext(hdr.Filename)))
		out, err := os.Create(path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = io.Copy(out, f)
		out.Close()
		body = strings.TrimSpace(readDoc(path))
		if body == "" {
			http.Error(w, "could not read text from "+hdr.Filename+": use PDF, Word, Markdown or plain text", http.StatusBadRequest)
			return
		}
		if title == "" {
			title = strings.TrimSuffix(hdr.Filename, filepath.Ext(hdr.Filename))
		}
	}
	if body == "" || title == "" {
		http.Error(w, "a title and a file or text are required", http.StatusBadRequest)
		return
	}
	kind := or(strings.ToLower(r.FormValue("kind")), "note")
	updated := nowDate(r.FormValue("date"))
	by := strings.TrimSpace(r.FormValue("by"))
	source := "Uploaded"
	if by != "" {
		source += " by " + by
	}
	doc := store.FieldDoc{Org: s.packOrg(ctx), Kind: kind, Title: title, Lang: or(r.FormValue("lang"), detectLang(body)), Authority: authorityFor(kind), Source: source, UpdatedAt: updated, Body: body}
	d, err := s.Store.AddDoc(ctx, doc, strings.TrimSpace(title+" "+r.FormValue("keywords_en")), r.FormValue("unit"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	d.Body = clipString(d.Body, 300)
	s.writeJSON(w, http.StatusOK, d)
}

func nowDate(v string) string {
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(v)); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	docs, err := s.Store.AllDocs(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fb := s.Store.FeedbackMap(r.Context())
	out := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		out = append(out, map[string]any{"doc": d, "boost": store.FeedbackBoost(fb[d.ID])})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"docs": out})
}

func (s *Server) handleDocDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteUploadedDoc(r.Context(), r.PathValue("id")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"deleted": r.PathValue("id")})
}
