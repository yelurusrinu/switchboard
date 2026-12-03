package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
	"github.com/bhargava/equal-work-manager/backend/internal/voice"
)

func (s *Server) seedField(ctx context.Context) {
	if err := s.Store.SeedFieldDemo(ctx); err != nil {
		s.Log.Warn("seed field demo failed", "error", err)
	}
}

func (s *Server) geminiKey(ctx context.Context) string {
	if k := strings.TrimSpace(os.Getenv("GEMINI_API_KEY")); k != "" {
		return k
	}
	return strings.TrimSpace(s.Store.VoiceConfig(ctx, "gemini_api_key"))
}

func liveModel() string {
	if voice.VertexFromEnv() != nil {
		return voice.VertexModel()
	}
	if m := strings.TrimSpace(os.Getenv("GEMINI_LIVE_MODEL")); m != "" {
		return m
	}
	return "gemini-3.8-live"
}

func (s *Server) handleVoiceConfig(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	key := s.geminiKey(r.Context())
	masked := ""
	if len(key) > 8 {
		masked = key[:4] + "…" + key[len(key)-4:]
	}
	vertex := voice.VertexFromEnv()
	if vertex != nil {
		masked = "Vertex AI · " + vertex.Project + " · " + vertex.Location
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"hasKey":       key != "" || vertex != nil,
		"keyHint":      masked,
		"fromEnv":      os.Getenv("GEMINI_API_KEY") != "" || vertex != nil,
		"vertex":       vertex != nil,
		"model":        liveModel(),
		"voice":        s.Store.VoiceConfig(r.Context(), "voice"),
		"pack":         s.Store.VoicePack(r.Context()),
		"packs":        packList(),
		"approvals":    s.Store.VoiceConfig(r.Context(), "approvals") != "off",
		"maskPersonal": s.Store.VoiceConfig(r.Context(), "mask_personal") != "off",
	})
}

func (s *Server) handleVoiceConfigSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		APIKey       *string `json:"apiKey"`
		Voice        *string `json:"voice"`
		Pack         *string `json:"pack"`
		Approvals    *bool   `json:"approvals"`
		MaskPersonal *bool   `json:"maskPersonal"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if body.APIKey != nil {
		if err := s.Store.SetVoiceConfig(r.Context(), "gemini_api_key", strings.TrimSpace(*body.APIKey)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if body.Voice != nil {
		_ = s.Store.SetVoiceConfig(r.Context(), "voice", strings.TrimSpace(*body.Voice))
	}
	onOff := map[bool]string{true: "on", false: "off"}
	if body.Approvals != nil {
		_ = s.Store.SetVoiceConfig(r.Context(), "approvals", onOff[*body.Approvals])
	}
	if body.MaskPersonal != nil {
		_ = s.Store.SetVoiceConfig(r.Context(), "mask_personal", onOff[*body.MaskPersonal])
	}
	if body.Pack != nil {
		if err := s.Store.SetVoicePack(r.Context(), *body.Pack); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	s.handleVoiceConfig(w, r)
}

func (s *Server) handleFieldState(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	st, err := s.Store.FieldStateAll(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	st.Pack = s.Store.VoicePack(r.Context())
	s.writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleVoiceMetrics(w http.ResponseWriter, r *http.Request) {
	m, err := s.Store.VoiceMetricsSummary(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleFieldActionVerb(w http.ResponseWriter, r *http.Request) {
	id, verb := r.PathValue("id"), r.PathValue("verb")
	var res map[string]any
	switch verb {
	case "confirm":
		res = s.runAction(r.Context(), id)
	case "cancel":
		res = s.cancelAction(r.Context(), id)
	case "approve", "reject":
		res = s.decideAction(r.Context(), id, r.URL.Query().Get("person"), verb == "approve")
	default:
		http.Error(w, "unknown verb", http.StatusNotFound)
		return
	}
	s.writeJSON(w, http.StatusOK, res)
}

// ---- Knowledge search ----

type hit struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	Title     string  `json:"title"`
	Lang      string  `json:"lang"`
	Source    string  `json:"source"`
	Date      string  `json:"date"`
	Authority int     `json:"authority"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
}

func tokenize(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r > 127)
	})
	var out []string
	for _, w := range f {
		w = strings.Trim(w, ".-")
		if len([]rune(w)) >= 2 && !stopword[w] {
			out = append(out, w)
		}
	}
	return out
}

var stopword = map[string]bool{"the": true, "is": true, "a": true, "an": true, "of": true, "to": true, "for": true, "in": true, "on": true, "and": true, "or": true, "what": true, "how": true, "do": true, "i": true, "me": true, "my": true, "it": true, "be": true, "with": true, "at": true, "this": true, "that": true, "kya": true, "hai": true, "ka": true, "ki": true, "ke": true}

func snippet(body string, q []string, n int) string {
	lower := strings.ToLower(body)
	best := 0
	for _, t := range q {
		if i := strings.Index(lower, t); i >= 0 {
			best = i
			break
		}
	}
	start := best - n/3
	if start < 0 {
		start = 0
	}
	r := []rune(body)
	bi := len([]rune(body[:min(start, len(body))]))
	end := min(bi+n, len(r))
	out := strings.TrimSpace(string(r[bi:end]))
	if end < len(r) {
		out += "…"
	}
	return out
}

func (s *Server) searchKnowledge(ctx context.Context, query, original string) []hit {
	seen := map[string]bool{}
	var q []string
	for _, w := range tokenize(query + " " + original) {
		if !seen[w] {
			seen[w] = true
			q = append(q, w)
		}
	}
	if len(q) == 0 {
		return nil
	}
	var sources []store.TextSource
	if docs, err := s.Store.FieldDocs(ctx); err == nil {
		sources = append(sources, docs...)
	}
	if work, err := s.Store.WorkTexts(ctx, 300); err == nil {
		sources = append(sources, work...)
	}
	sources = append(sources, s.Store.RecordTexts(ctx)...)
	sources = append(sources, s.Store.MessageTexts(ctx)...)
	feedback := s.Store.FeedbackMap(ctx)
	for _, p := range knowledge.Search(query, 4) {
		sources = append(sources, store.TextSource{ID: "file:" + p.File, Kind: "document", Title: p.Title, Body: p.Text, Authority: 2, Source: p.File})
	}
	now := time.Now()
	var hits []hit
	for _, src := range sources {
		doc := strings.ToLower(src.Title + " " + src.Body + " " + src.IndexEN)
		words := map[string]int{}
		for _, w := range tokenize(doc) {
			words[w]++
		}
		freq := 0.0
		matched := 0
		for _, t := range q {
			// Short tokens (e4, v2, ac) match whole words only: as substrings they hit "exceptions" and "webhook_retry_v2".
			c := words[t]
			if len([]rune(t)) > 3 {
				c = strings.Count(doc, t)
			}
			if c > 0 {
				freq += math.Log1p(float64(c))
				matched++
			}
		}
		if matched == 0 || float64(matched) < math.Max(1, float64(len(q))*0.25) {
			continue
		}
		// Topic match decides; authority and recency mostly break ties. With heavier multipliers the golden set ranked a
		// recent policy that matched 2 of 6 words above the PRD that matched 3 (TestVoiceGoldenQuestions...).
		score := 20*float64(matched)/float64(len(q)) + 0.5*freq
		score *= 1 + 0.15*float64(src.Authority)
		score *= store.FeedbackBoost(feedback[src.ID])
		if ts, err := time.Parse(time.RFC3339, src.UpdatedAt); err == nil {
			days := now.Sub(ts).Hours() / 24
			score *= 1 + 0.3*math.Exp(-days/365)
		}
		hits = append(hits, hit{ID: src.ID, Kind: src.Kind, Title: src.Title, Lang: orLang(src.Lang), Source: src.Source, Date: dateOnly(src.UpdatedAt), Authority: src.Authority, Snippet: snippet(src.Body, q, 420), Score: math.Round(score*100) / 100})
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > 5 {
		hits = hits[:5]
	}
	return hits
}

func orLang(l string) string {
	if l == "" {
		return "en"
	}
	return l
}

func dateOnly(ts string) string {
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

// ---- Actions ----

type actionArgs struct {
	Kind        string   `json:"kind"`
	Org         string   `json:"org"`
	Title       string   `json:"title"`
	AssetID     string   `json:"asset_id"`
	Service     string   `json:"service"`
	Priority    string   `json:"priority"`
	Notes       string   `json:"notes"`
	SKU         string   `json:"sku"`
	QtyChange   int      `json:"qty_change"`
	Flag        string   `json:"flag"`
	Percent     *int     `json:"rollout_percent"`
	CustomerID  string   `json:"customer_id"`
	Code        string   `json:"code"`
	Severity    string   `json:"severity"`
	Lang        string   `json:"lang"`
	Keywords    string   `json:"keywords_en"`
	EvidenceIDs []string `json:"evidence_ids"`
	To          string   `json:"to"`
}

func (a actionArgs) target() string { return or(a.Service, a.AssetID) }

func (a actionArgs) org() string {
	if a.Org != "" {
		return a.Org
	}
	return ""
}

func readback(a actionArgs) (string, error) {
	switch a.Kind {
	case "create_work_order":
		return fmt.Sprintf("Create a %s-priority work order for %s: %s.", or(a.Priority, "medium"), or(a.target(), "the asset"), a.Title), nil
	case "raise_ticket":
		return fmt.Sprintf("Raise a %s-priority ticket: %s.", or(a.Priority, "medium"), a.Title), nil
	case "log_fault":
		return fmt.Sprintf("Log a %s fault on %s%s: %s.", or(a.Priority, "medium"), or(a.target(), "the asset"), codeText(a.Code), a.Title), nil
	case "update_inventory":
		if a.SKU == "" || a.QtyChange == 0 {
			return "", errors.New("update_inventory needs sku and a non-zero qty_change")
		}
		verb := "Take"
		if a.QtyChange > 0 {
			verb = "Add"
		}
		return fmt.Sprintf("%s %d of %s %s stock.", verb, abs(a.QtyChange), a.SKU, map[bool]string{true: "to", false: "from"}[a.QtyChange > 0]), nil
	case "update_crm":
		if a.CustomerID == "" {
			return "", errors.New("update_crm needs customer_id")
		}
		return fmt.Sprintf("Add a note to %s: \"%s\".", a.CustomerID, a.Notes), nil
	case "open_incident":
		return fmt.Sprintf("Open a %s incident on %s: %s.", or(a.Severity, "SEV2"), or(a.target(), "the service"), a.Title), nil
	case "create_issue":
		return fmt.Sprintf("Create a %s-priority Jira issue: %s.", or(a.Priority, "medium"), a.Title), nil
	case "page_oncall":
		return fmt.Sprintf("Page the on-call for %s: %s.", or(a.target(), "the service"), a.Title), nil
	case "set_feature_flag":
		if a.Flag == "" || a.Percent == nil {
			return "", errors.New("set_feature_flag needs flag and rollout_percent")
		}
		if *a.Percent == 0 {
			return fmt.Sprintf("Turn feature flag %s off (0%%).", a.Flag), nil
		}
		return fmt.Sprintf("Set feature flag %s to %d%%.", a.Flag, *a.Percent), nil
	case "capture_knowledge":
		if strings.TrimSpace(a.Notes) == "" {
			return "", errors.New("capture_knowledge needs notes: the tip itself")
		}
		return fmt.Sprintf("Save this tip to the team knowledge base: %s.", or(a.Title, a.Notes)), nil
	case "send_message":
		if strings.TrimSpace(a.Notes) == "" {
			return "", errors.New("send_message needs notes: the message text, in the sender's words")
		}
		return fmt.Sprintf("Send a message to %s: \"%s\".", or(a.To, "the team"), a.Notes), nil
	case "hand_off_to_agent":
		if strings.TrimSpace(a.Title) == "" {
			return "", errors.New("hand_off_to_agent needs a title")
		}
		return fmt.Sprintf("Hand this to a Switchboard agent as a task: %s.", a.Title), nil
	}
	return "", fmt.Errorf("unknown action kind %q", a.Kind)
}

func codeText(c string) string {
	if c == "" {
		return ""
	}
	return " (code " + c + ")"
}

func or(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (s *Server) proposeAction(ctx context.Context, raw json.RawMessage) map[string]any {
	var a actionArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return map[string]any{"error": "bad arguments: " + err.Error()}
	}
	rb, err := readback(a)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	ev, _ := json.Marshal(a.EvidenceIDs)
	act, err := s.Store.CreateVoiceAction(ctx, a.Kind, raw, rb, ev)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{
		"action_id":   act.ID,
		"readback":    rb,
		"status":      "pending",
		"instruction": "Read this back to the user in their language, briefly, and ask them to confirm. Only call confirm_action after a clear yes.",
	}
}

func (s *Server) runAction(ctx context.Context, id string) map[string]any {
	return s.runActionAs(ctx, id, "")
}

func evidenceIDs(ev json.RawMessage) []string {
	var ids []string
	_ = json.Unmarshal(ev, &ids)
	return ids
}

func (s *Server) runActionAs(ctx context.Context, id, who string) map[string]any {
	act, err := s.Store.VoiceActionByID(ctx, id)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	if act.Status != "pending" {
		return map[string]any{"error": "action " + id + " is already " + act.Status}
	}
	var a actionArgs
	_ = json.Unmarshal(act.Args, &a)
	if held, ok := s.approvalGate(ctx, act, a, who); ok {
		return held
	}
	ev := string(act.Evidence)
	var result any
	org := or(a.org(), s.packOrg(ctx))
	switch a.Kind {
	case "create_work_order":
		result, err = s.Store.CreateWorkOrder(ctx, org, a.target(), a.Title, a.Priority, a.Notes, ev)
	case "open_incident":
		result, err = s.Store.CreateWorkOrder(ctx, org, a.target(), a.Title, or(a.Severity, "SEV2"), a.Notes, ev)
	case "raise_ticket", "create_issue":
		result, err = s.Store.CreateTicket(ctx, org, a.Title, a.Priority, a.Notes, ev)
	case "log_fault":
		result, err = s.Store.LogFault(ctx, org, a.target(), a.Code, a.Title, a.Priority)
	case "page_oncall":
		result, err = s.Store.LogFault(ctx, org, a.target(), a.Severity, a.Title, or(a.Priority, "high"))
	case "update_inventory":
		result, err = s.Store.AdjustStock(ctx, a.SKU, a.QtyChange)
	case "set_feature_flag":
		result, err = s.Store.SetFlag(ctx, a.Flag, *a.Percent)
	case "update_crm":
		result, err = s.Store.UpdateCustomer(ctx, a.CustomerID, a.Notes, time.Now().Format("2006-01-02"))
	case "capture_knowledge":
		result, err = s.Store.CaptureKnowledge(ctx, org, or(a.Title, clipString(a.Notes, 80)), a.Lang, a.Notes, a.Title+" "+a.Keywords, "Captured by voice")
	case "send_message":
		result, err = s.sendFromVoice(ctx, org, who, a)
	case "hand_off_to_agent":
		detail := a.Notes
		if len(a.EvidenceIDs) > 0 {
			detail += "\n\nSources: " + strings.Join(a.EvidenceIDs, ", ")
		}
		result, err = s.Store.AddTask(ctx, "voice:handoff", "Voice", a.Title, detail, "local-trust")
	default:
		err = fmt.Errorf("unknown action kind %q", a.Kind)
	}
	if err != nil {
		_ = s.Store.FinishVoiceAction(ctx, id, "failed", err.Error())
		return map[string]any{"action_id": id, "status": "failed", "error": err.Error()}
	}
	b, _ := json.Marshal(result)
	_ = s.Store.FinishVoiceAction(ctx, id, "done", string(b))
	s.Store.RecordFeedback(ctx, evidenceIDs(act.Evidence), "confirmed")
	if a.Kind != "capture_knowledge" && a.Kind != "send_message" {
		act.Readback = strings.TrimSuffix(act.Readback, ".") + " (" + recordID(string(b)) + ")."
		_, _ = s.Store.LearnFromAction(ctx, org, who, act, a.Notes)
	}
	return map[string]any{"action_id": id, "status": "done", "record": result}
}

func (s *Server) cancelAction(ctx context.Context, id string) map[string]any {
	act, err := s.Store.VoiceActionByID(ctx, id)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	if act.Status != "pending" {
		return map[string]any{"error": "action " + id + " is already " + act.Status}
	}
	_ = s.Store.FinishVoiceAction(ctx, id, "cancelled", "")
	s.Store.RecordFeedback(ctx, evidenceIDs(act.Evidence), "cancelled")
	return map[string]any{"action_id": id, "status": "cancelled"}
}

// ---- Tools ----

// ---- Socket ----

type voiceBridge struct {
	s      *Server
	client *websocket.Conn
	wmu    sync.Mutex

	mu         sync.Mutex
	live       *voice.Session
	handle     string
	closed     bool
	lastUserAt time.Time
	turnStart  time.Time
	firstAudio time.Duration
	toolMs     int
	tools      []string
	lang       string
	inTok      int
	outTok     int
	id         string
	noisy      bool
	person     store.Person
	userID     string
	lean       bool
	rich       bool
	spoke      bool
	youBuf     strings.Builder
	agentBuf   strings.Builder
}

func (b *voiceBridge) emit(ctx context.Context, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	b.wmu.Lock()
	defer b.wmu.Unlock()
	_ = b.client.Write(ctx, websocket.MessageText, data)
}

func (b *voiceBridge) audio(ctx context.Context, pcm []byte) {
	b.wmu.Lock()
	defer b.wmu.Unlock()
	_ = b.client.Write(ctx, websocket.MessageBinary, pcm)
}

func (b *voiceBridge) session() *voice.Session {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.live
}

func (s *Server) handleVoiceSocket(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: originPatterns(s.AllowedOrigins)})
	if err != nil {
		s.Log.Warn("voice socket upgrade failed", "error", err)
		return
	}
	conn.SetReadLimit(8 << 20)
	ctx, cancel := context.WithCancel(withCallerAuth(r.Context(), "Bearer "+bearerTokenFrom(r)))
	defer cancel()
	b := &voiceBridge{s: s, client: conn, id: uuid.NewString()[:8], noisy: r.URL.Query().Get("noisy") == "1"}
	b.person, _ = s.Store.PersonByID(r.Context(), r.URL.Query().Get("person"))
	if u := userFrom(r.Context()); u != nil {
		b.userID = u.ID
	}
	defer func() {
		b.mu.Lock()
		b.closed = true
		if b.live != nil {
			b.live.Close()
		}
		b.mu.Unlock()
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	b.emit(ctx, map[string]any{"type": "status", "state": "connecting", "model": liveModel()})
	if err := b.connect(ctx); err != nil {
		b.emit(ctx, map[string]any{"type": "status", "state": "error", "message": err.Error()})
		return
	}

	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		live := b.session()
		if live == nil {
			continue
		}
		if typ == websocket.MessageBinary {
			_ = live.SendAudio(ctx, data)
			continue
		}
		var msg struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Data string `json:"data"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "text":
			b.markUser()
			b.mu.Lock()
			b.youBuf.WriteString(msg.Text)
			b.mu.Unlock()
			_ = live.SendText(ctx, msg.Text)
		case "image":
			if raw, err := decodeB64(msg.Data); err == nil {
				_ = live.SendImage(ctx, raw)
				b.emit(ctx, map[string]any{"type": "image_sent", "bytes": len(raw)})
			}
		case "confirm", "cancel":
			var res map[string]any
			if msg.Type == "confirm" {
				res = s.runActionAs(ctx, msg.ID, b.person.Name)
			} else {
				res = s.cancelAction(ctx, msg.ID)
			}
			b.emitAction(ctx, msg.ID)
			note, _ := json.Marshal(res)
			_ = live.SendText(ctx, fmt.Sprintf("[The user tapped %s on the screen for action %s. Result: %s. Tell them briefly.]", msg.Type, msg.ID, note))
		case "end":
			_ = live.EndAudio(ctx)
		}
	}
}

func (b *voiceBridge) connect(ctx context.Context) error {
	s := b.s
	b.mu.Lock()
	handle, lean := b.handle, b.lean
	b.mu.Unlock()
	system := voiceSystemPrompt(s.pack(ctx)) + s.contextBlock(ctx, b.person)
	functions := voiceFunctions(s.pack(ctx))
	rich := false
	if !lean && s.voiceInboxEnabled(ctx) {
		system += voiceInboxPrompt
		functions = append(functions, voiceInboxFunctions()...)
		rich = true
	}
	if !lean && s.voiceFullAccess(ctx) {
		system += voiceActPrompt
		functions = append(functions, s.voiceAppFunctions()...)
		rich = true
	}
	live, err := b.dialReady(ctx, system, functions, handle)
	if err != nil && rich {
		s.Log.Warn("voice live setup with inbox/app tools failed; retrying with pack tools only", "session", b.id, "tools", len(functions), "error", err)
		b.mu.Lock()
		b.lean = true
		b.mu.Unlock()
		rich = false
		live, err = b.dialReady(ctx, voiceSystemPrompt(s.pack(ctx))+s.contextBlock(ctx, b.person), voiceFunctions(s.pack(ctx)), "")
	}
	if err != nil {
		s.Log.Warn("voice live setup failed", "session", b.id, "error", err)
		return err
	}
	b.mu.Lock()
	old := b.live
	b.live = live
	b.rich, b.spoke = rich, false
	b.mu.Unlock()
	if old != nil {
		old.Close()
	}
	b.emit(ctx, map[string]any{"type": "status", "state": "ready", "model": liveModel()})
	go b.readLive(ctx, live)
	return nil
}

// dialReady dials and waits for setupComplete, so a setup the server rejects is seen here.
func (b *voiceBridge) dialReady(ctx context.Context, system string, functions []voice.FunctionDecl, handle string) (*voice.Session, error) {
	s := b.s
	live, err := voice.Dial(ctx, voice.Config{
		APIKey:       s.geminiKey(ctx),
		Vertex:       voice.VertexFromEnv(),
		Model:        liveModel(),
		Voice:        s.Store.VoiceConfig(ctx, "voice"),
		System:       system,
		Functions:    functions,
		ResumeHandle: handle,
		Noisy:        b.noisy,
	})
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	m, err := live.Read(rctx)
	if err != nil {
		live.Close()
		return nil, err
	}
	if m.SetupComplete == nil {
		live.Close()
		return nil, errors.New("Gemini Live sent no setupComplete")
	}
	return live, nil
}

func (b *voiceBridge) markUser() {
	b.mu.Lock()
	b.lastUserAt = time.Now()
	if b.turnStart.IsZero() {
		b.turnStart = b.lastUserAt
	}
	b.mu.Unlock()
}

func (b *voiceBridge) readLive(ctx context.Context, live *voice.Session) {
	for {
		m, err := live.Read(ctx)
		if err != nil {
			b.mu.Lock()
			current, closed := b.live == live, b.closed
			fallback := current && !closed && b.rich && !b.spoke && !b.lean
			if fallback {
				b.lean = true
				b.handle = ""
			}
			b.mu.Unlock()
			if current && !closed && ctx.Err() == nil {
				b.s.Log.Warn("voice live closed", "session", b.id, "error", err, "richTools", b.rich)
			}
			if fallback && ctx.Err() == nil {
				b.s.Log.Warn("voice live closed before the agent spoke with inbox/app tools; reconnecting with pack tools only", "session", b.id)
				b.emit(ctx, map[string]any{"type": "status", "state": "reconnecting"})
				if cerr := b.connect(ctx); cerr == nil {
					return
				}
			}
			if current && !closed && ctx.Err() == nil {
				b.emit(ctx, map[string]any{"type": "status", "state": "error", "message": friendlyLiveError(err)})
			}
			return
		}
		switch {
		case m.SetupComplete != nil:
		case m.ToolCall != nil:
			go b.runTools(ctx, live, m.ToolCall.FunctionCalls)
		case m.ToolCallCancellation != nil:
			b.emit(ctx, map[string]any{"type": "tool_cancelled", "ids": m.ToolCallCancellation.IDs})
		case m.SessionResumptionUpdate != nil:
			if m.SessionResumptionUpdate.Resumable && m.SessionResumptionUpdate.NewHandle != "" {
				b.mu.Lock()
				b.handle = m.SessionResumptionUpdate.NewHandle
				b.mu.Unlock()
			}
		case m.GoAway != nil:
			b.s.Log.Warn("voice live goAway", "session", b.id, "timeLeft", m.GoAway.TimeLeft)
			b.emit(ctx, map[string]any{"type": "status", "state": "reconnecting"})
			go func() {
				if err := b.connect(ctx); err != nil {
					b.emit(ctx, map[string]any{"type": "status", "state": "error", "message": err.Error()})
				}
			}()
		}
		if m.UsageMetadata != nil {
			b.mu.Lock()
			b.inTok += m.UsageMetadata.PromptTokenCount
			b.outTok += m.UsageMetadata.ResponseTokenCount
			b.mu.Unlock()
		}
		sc := m.ServerContent
		if sc == nil {
			continue
		}
		if sc.InputTranscription != nil && sc.InputTranscription.Text != "" {
			b.markUser()
			b.mu.Lock()
			if sc.InputTranscription.LanguageCode != "" {
				b.lang = sc.InputTranscription.LanguageCode
			}
			b.mu.Unlock()
			b.mu.Lock()
			b.youBuf.WriteString(sc.InputTranscription.Text)
			b.mu.Unlock()
			b.emit(ctx, map[string]any{"type": "you", "text": sc.InputTranscription.Text, "lang": sc.InputTranscription.LanguageCode})
		}
		if pcm := m.Audio(); len(pcm) > 0 {
			b.mu.Lock()
			if b.firstAudio == 0 && !b.lastUserAt.IsZero() {
				b.firstAudio = time.Since(b.lastUserAt)
				fa := b.firstAudio
				b.mu.Unlock()
				b.emit(ctx, map[string]any{"type": "first_audio", "ms": fa.Milliseconds()})
			} else {
				b.mu.Unlock()
			}
			b.mu.Lock()
			b.spoke = true
			b.mu.Unlock()
			b.audio(ctx, pcm)
		}
		if sc.OutputTranscription != nil && sc.OutputTranscription.Text != "" {
			b.mu.Lock()
			b.agentBuf.WriteString(sc.OutputTranscription.Text)
			b.mu.Unlock()
			b.emit(ctx, map[string]any{"type": "agent", "text": sc.OutputTranscription.Text})
		}
		if sc.Interrupted {
			b.emit(ctx, map[string]any{"type": "interrupted"})
		}
		if sc.TurnComplete {
			b.finishTurn(ctx)
		}
	}
}

func (b *voiceBridge) finishTurn(ctx context.Context) {
	b.mu.Lock()
	t := store.VoiceTurn{FirstAudioMs: int(b.firstAudio.Milliseconds()), ToolMs: b.toolMs, Tools: strings.Join(b.tools, ","), InTokens: b.inTok, OutTokens: b.outTok, Lang: b.lang}
	you, agent := b.youBuf.String(), b.agentBuf.String()
	b.youBuf.Reset()
	b.agentBuf.Reset()
	b.firstAudio, b.toolMs, b.tools, b.inTok, b.outTok = 0, 0, nil, 0, 0
	b.lastUserAt, b.turnStart = time.Time{}, time.Time{}
	b.mu.Unlock()
	logAs := b.person.ID
	if logAs == "" {
		logAs = b.userID
	}
	_ = b.s.Store.LogVoiceAs(ctx, b.id, logAs, "user", you, t.Lang)
	_ = b.s.Store.LogVoiceAs(ctx, b.id, logAs, "agent", agent, "")
	b.s.learnPerson(ctx, b.person.ID, you, t.Lang)
	if t.FirstAudioMs == 0 && t.Tools == "" {
		b.emit(ctx, map[string]any{"type": "turn"})
		return
	}
	_ = b.s.Store.RecordVoiceTurn(ctx, t)
	b.emit(ctx, map[string]any{"type": "turn", "firstAudioMs": t.FirstAudioMs, "toolMs": t.ToolMs, "tools": t.Tools, "inTokens": t.InTokens, "outTokens": t.OutTokens})
}

func (b *voiceBridge) emitAction(ctx context.Context, id string) {
	if act, err := b.s.Store.VoiceActionByID(ctx, id); err == nil {
		b.emit(ctx, map[string]any{"type": "action", "action": act})
	}
}

func (b *voiceBridge) runTools(ctx context.Context, live *voice.Session, calls []voice.FunctionCall) {
	var responses []voice.FunctionResponse
	for _, fc := range calls {
		start := time.Now()
		b.emit(ctx, map[string]any{"type": "tool", "phase": "start", "id": fc.ID, "name": fc.Name, "args": fc.Args})
		result := b.runTool(ctx, fc)
		ms := time.Since(start).Milliseconds()
		b.mu.Lock()
		b.toolMs += int(ms)
		b.tools = append(b.tools, fc.Name)
		b.mu.Unlock()
		b.emit(ctx, map[string]any{"type": "tool", "phase": "done", "id": fc.ID, "name": fc.Name, "args": fc.Args, "result": result, "ms": ms})
		result["scheduling"] = "WHEN_IDLE"
		responses = append(responses, voice.FunctionResponse{ID: fc.ID, Name: fc.Name, Response: result})
	}
	if err := live.SendToolResponses(ctx, responses); err != nil {
		b.s.Log.Warn("voice tool response failed", "session", b.id, "error", err)
	}
}

func (b *voiceBridge) runTool(ctx context.Context, fc voice.FunctionCall) map[string]any {
	var args map[string]any
	_ = json.Unmarshal(fc.Args, &args)
	str := func(k string) string { v, _ := args[k].(string); return v }
	b.s.learnPerson(ctx, b.person.ID, string(fc.Args), "")
	if voiceInboxToolNames[fc.Name] {
		return b.s.voiceInboxTool(ctx, fc.Name, args)
	}
	if b.s.voiceHandlesAppTool(ctx, fc.Name) {
		return b.s.voiceAppTool(ctx, fc.Name, args)
	}
	switch fc.Name {
	case "search_knowledge":
		hits := b.s.searchKnowledge(ctx, str("query"), str("original"))
		if len(hits) > 0 {
			b.s.Store.RecordFeedback(ctx, []string{hits[0].ID}, "used")
		}
		if len(hits) == 0 {
			return map[string]any{"results": []hit{}, "note": "Nothing relevant found. Say you don't know."}
		}
		return map[string]any{"results": hits}
	case "check_service":
		services, err := b.s.Store.FindServices(ctx, str("name"))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		flags, _ := b.s.Store.FindStock(ctx, str("name"))
		if len(services) == 0 && len(flags) == 0 {
			return map[string]any{"note": "No service or flag by that name."}
		}
		return map[string]any{"services": services, "flags": flags}
	case "check_stock":
		items, err := b.s.Store.FindStock(ctx, str("item"))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		assets, _ := b.s.Store.FindServices(ctx, str("item"))
		return map[string]any{"items": items, "assets": assets}
	case "find_customer":
		cs, err := b.s.Store.FindCustomers(ctx, str("query"))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return map[string]any{"customers": cs}
	case "whats_going_on":
		brief, err := b.s.Store.Briefing(ctx)
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return map[string]any{"briefing": brief, "for": b.person.Name, "focus": b.person.Focus}
	case "find_expert":
		var people []hit
		for _, h := range b.s.searchKnowledge(ctx, str("topic")+" expert who knows", "") {
			if h.Kind == "people" || h.Kind == "captured" {
				people = append(people, h)
			}
		}
		goTo := b.s.goToPeople(ctx, str("topic"))
		if len(people) == 0 && len(goTo) == 0 {
			return map[string]any{"people": []hit{}, "note": "No one is listed for this topic."}
		}
		return map[string]any{"people": people, "answers_most_in_messages": goTo}
	case "shift_report":
		md, err := b.s.shiftReport(ctx, time.Now().UTC().Format("2006-01-02"))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		b.emit(ctx, map[string]any{"type": "report", "markdown": md})
		return map[string]any{"report": md, "note": "It is on the user's screen with Copy and Download buttons."}
	case "propose_action":
		res := b.s.proposeAction(ctx, fc.Args)
		if id, ok := res["action_id"].(string); ok {
			b.emitAction(ctx, id)
		}
		return res
	case "confirm_action":
		id := str("action_id")
		res := b.s.runActionAs(ctx, id, b.person.Name)
		b.emitAction(ctx, id)
		return res
	case "cancel_action":
		id := str("action_id")
		res := b.s.cancelAction(ctx, id)
		b.emitAction(ctx, id)
		return res
	}
	return map[string]any{"error": "unknown tool " + fc.Name}
}

func friendlyLiveError(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "API key") || strings.Contains(msg, "1007") || strings.Contains(msg, "PERMISSION"):
		return "Gemini refused the connection: check the API key. (" + msg + ")"
	case strings.Contains(msg, "1008") || strings.Contains(msg, "not found") || strings.Contains(msg, "model"):
		return "Gemini refused the session: the model or setup was not accepted. (" + msg + ")"
	}
	return "The Gemini connection closed: " + msg
}

func decodeB64(s string) ([]byte, error) {
	if i := strings.Index(s, ","); i >= 0 && strings.HasPrefix(s, "data:") {
		s = s[i+1:]
	}
	return base64.StdEncoding.DecodeString(s)
}
