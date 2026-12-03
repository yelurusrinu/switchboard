package api

import (
	"context"
	"net/http"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type goldenQ struct {
	Query    string `json:"query"`
	Original string `json:"original"`
	Lang     string `json:"lang"`
	Expect   string `json:"expect"`
}

// goldenSets are questions a real user would ask, each paired with the one source a correct answer must rest on.
var goldenSets = map[string][]goldenQ{
	store.PackSoftware: {
		{"payments error rate threshold declare incident severity", "payments ka error rate 1.6 hai incident declare karun", "hi-en", "DOC-SEV-POLICY"},
		{"can I deploy hotfix to payments during freeze", "freeze chal raha hai hotfix deploy kar sakta hoon", "hi-en", "DOC-FREEZE"},
		{"payments 5xx root cause connection pool release", "payments 5xx kyun aaya tha", "hi-en", "DOC-PM-0231"},
		{"checkout v2 rollout plan steps", "checkout v2 rollout eppadi", "ta-en", "DOC-PRD-31"},
		{"who approves freeze exception payments manager", "freeze exception yaar approve pannuvanga", "ta-en", "DOC-WHO"},
		{"refund webhooks delayed zenith health", "zenith health refund webhook late", "ta-en", "DOC-SUPPORT-CHAT"},
	},
	store.PackFactory: {
		{"pump bearing temperature limit stop", "bearing garam hai 78 degree band karun", "hi-en", "DOC-SAFE-CIRC"},
		{"lockout tagout before maintenance steps", "maintenance se pehle LOTO kaise", "hi-en", "DOC-LOTO"},
		{"conveyor c-2 gearbox oil leak fix", "c-2 gearbox oil leak enna pannanum", "ta-en", "DOC-C2-TA"},
		{"who knows pump alignment expert", "pump alignment kaun jaanta hai", "hi-en", "DOC-WHO-BEARING"},
		{"pump vibration bearing replace alignment manual", "vibration 4.5 se upar", "hi-en", "DOC-P3-MAN"},
	},
	store.PackFieldService: {
		{"ac error e4 sensor fix", "e4 error varudhu enna pannanum", "ta-en", "DOC-E4-BULL"},
		{"warranty gas top-up free charge", "warranty mein gas free hai kya", "hi-en", "DOC-WARRANTY"},
		{"who knows sensors inverter board expert", "sensor expert yaar", "ta-en", "DOC-WHO-SERVICE"},
		{"e4 connector loose clean tip", "connector loose-aa irundha", "ta-en", "DOC-E4-CHAT"},
	},
}

type evalResult struct {
	goldenQ
	Rank int    `json:"rank"`
	Top  string `json:"top"`
}

type evalSummary struct {
	Pack      string       `json:"pack"`
	Total     int          `json:"total"`
	Top1      int          `json:"top1"`
	Top3      int          `json:"top3"`
	CrossLang int          `json:"crossLang"`
	CrossTop1 int          `json:"crossTop1"`
	Results   []evalResult `json:"results"`
}

func (s *Server) runEval(ctx context.Context) evalSummary {
	pack := s.pack(ctx)
	sum := evalSummary{Pack: pack}
	docs, _ := s.Store.FieldDocs(ctx)
	docLang := map[string]string{}
	for _, d := range docs {
		docLang[d.ID] = orLang(d.Lang)
	}
	for _, q := range goldenSets[pack] {
		hits := s.searchKnowledge(ctx, q.Query, q.Original)
		r := evalResult{goldenQ: q}
		if len(hits) > 0 {
			r.Top = hits[0].ID
		}
		for i, h := range hits {
			if h.ID == q.Expect {
				r.Rank = i + 1
				break
			}
		}
		sum.Total++
		if r.Rank == 1 {
			sum.Top1++
		}
		if r.Rank >= 1 && r.Rank <= 3 {
			sum.Top3++
		}
		if docLang[q.Expect] != q.Lang {
			sum.CrossLang++
			if r.Rank == 1 {
				sum.CrossTop1++
			}
		}
		sum.Results = append(sum.Results, r)
	}
	return sum
}

func (s *Server) handleVoiceEval(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	s.writeJSON(w, http.StatusOK, s.runEval(r.Context()))
}
