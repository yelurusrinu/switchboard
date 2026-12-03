package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type graphNode struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Label     string `json:"label"`
	Sub       string `json:"sub,omitempty"`
	Status    string `json:"status,omitempty"`
	Recurring int    `json:"recurring,omitempty"`
	Lang      string `json:"lang,omitempty"`
}

type graphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Weight int    `json:"weight,omitempty"`
}

type contextGraph struct {
	Nodes []graphNode `json:"nodes"`
	Edges []graphEdge `json:"edges"`
}

type entityKey struct {
	node string
	re   *regexp.Regexp
}

func keyMatcher(k string) *regexp.Regexp {
	q := regexp.QuoteMeta(strings.ToLower(k))
	if len(k) <= 3 {
		return regexp.MustCompile(`(^|[^a-z0-9])` + q + `([^a-z0-9]|$)`)
	}
	return regexp.MustCompile(q)
}

// buildContextGraph links people, the things they work on, the sources that describe those things and the records and
// actions that changed them, so a grounded answer can be shown as a path rather than a list.
func (s *Server) buildContextGraph(ctx context.Context) (contextGraph, error) {
	var g contextGraph
	nodes := map[string]int{}
	edges := map[string]int{}
	add := func(n graphNode) {
		if _, ok := nodes[n.ID]; ok {
			return
		}
		nodes[n.ID] = len(g.Nodes)
		g.Nodes = append(g.Nodes, n)
	}
	link := func(a, b, kind string) {
		if a == b {
			return
		}
		if _, ok := nodes[a]; !ok {
			return
		}
		if _, ok := nodes[b]; !ok {
			return
		}
		k := a + "|" + b + "|" + kind
		if i, ok := edges[k]; ok {
			g.Edges[i].Weight++
			return
		}
		edges[k] = len(g.Edges)
		g.Edges = append(g.Edges, graphEdge{Source: a, Target: b, Kind: kind, Weight: 1})
	}

	st, err := s.Store.FieldStateAll(ctx)
	if err != nil {
		return g, err
	}
	pack, _ := store.PackByID(s.pack(ctx))
	brief, _ := s.Store.Briefing(ctx)
	recurring := map[string]int{}
	for _, r := range brief.Recurring {
		recurring[strings.ToLower(r.Key)] = r.Count
	}

	var keys []entityKey
	entity := func(id, typ, label, sub, status string) {
		add(graphNode{ID: id, Type: typ, Label: label, Sub: sub, Status: status, Recurring: recurring[strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(id, "asset:"), "item:"))]})
	}
	for _, a := range st.Assets {
		entity("asset:"+a.ID, "asset", a.ID, a.Name, a.Status)
		keys = append(keys, entityKey{"asset:" + a.ID, keyMatcher(a.ID)}, entityKey{"asset:" + a.ID, keyMatcher(a.Name)})
		if stem, _, ok := strings.Cut(a.ID, "-"); ok && len(stem) >= 4 {
			keys = append(keys, entityKey{"asset:" + a.ID, keyMatcher(stem)})
		}
	}
	for _, i := range st.Inventory {
		entity("item:"+i.SKU, "item", i.SKU, i.Name, "")
		keys = append(keys, entityKey{"item:" + i.SKU, keyMatcher(i.SKU)})
		for _, a := range st.Assets {
			if strings.Contains(strings.ToLower(i.Location+" "+i.Name), strings.ToLower(a.ID)) {
				link("item:"+i.SKU, "asset:"+a.ID, "part of")
			}
		}
	}
	for _, w := range pack.Watch {
		id := "topic:" + strings.ToLower(w)
		known := false
		for _, k := range keys {
			if k.re.MatchString(strings.ToLower(w)) {
				known = true
			}
		}
		if !known {
			add(graphNode{ID: id, Type: "topic", Label: w, Recurring: recurring[strings.ToLower(w)]})
			keys = append(keys, entityKey{id, keyMatcher(w)})
		}
	}
	for _, c := range st.Customers {
		add(graphNode{ID: "cust:" + c.ID, Type: "customer", Label: c.Name, Sub: c.ID + " · " + c.City})
		keys = append(keys, entityKey{"cust:" + c.ID, keyMatcher(c.ID)}, entityKey{"cust:" + c.ID, keyMatcher(c.Name)})
	}
	mentions := func(from, text, kind string) {
		low := strings.ToLower(text)
		for _, k := range keys {
			if k.re.MatchString(low) {
				link(from, k.node, kind)
			}
		}
	}

	people, _ := s.Store.People(ctx)
	for _, p := range people {
		add(graphNode{ID: "person:" + p.ID, Type: "person", Label: p.Name, Sub: p.Role, Lang: p.Lang})
		mentions("person:"+p.ID, p.Focus, "works on")
		if pr, ok := s.Store.Profile(ctx, p.ID); ok {
			for _, t := range pr.Topics {
				mentions("person:"+p.ID, t.Key, "asks about")
			}
		}
	}

	docs, _ := s.Store.FieldDocs(ctx)
	type dated struct {
		id        string
		date      string
		authority int
	}
	byEntity := map[string][]dated{}
	for _, d := range docs {
		id := "doc:" + d.ID
		add(graphNode{ID: id, Type: "doc", Label: d.Title, Sub: d.Kind + " · " + dateOnly(d.UpdatedAt) + " · " + d.Source, Lang: orLang(d.Lang)})
		text := strings.ToLower(d.Title + " " + d.Body + " " + d.IndexEN)
		for _, k := range keys {
			if k.re.MatchString(text) {
				link(id, k.node, "describes")
				byEntity[k.node] = append(byEntity[k.node], dated{id, d.UpdatedAt, d.Authority})
			}
		}
		if d.Kind == "people" {
			for _, p := range people {
				if strings.Contains(strings.ToLower(d.Body), strings.ToLower(p.Name)) {
					link(id, "person:"+p.ID, "lists expert")
				}
			}
		}
	}
	for _, list := range byEntity {
		for _, a := range list {
			for _, b := range list {
				if a.authority >= 2 && b.authority >= 2 && a.authority > b.authority && a.date > b.date {
					link(a.id, b.id, "supersedes")
				}
			}
		}
	}

	recs := append(append(append([]store.FieldRecord{}, st.WorkOrders...), st.Tickets...), st.Faults...)
	for _, r := range recs {
		id := "rec:" + r.ID
		add(graphNode{ID: id, Type: "record", Label: r.ID, Sub: r.Title, Status: r.Status})
		mentions(id, r.AssetID+" "+r.Code+" "+r.Title+" "+r.Notes, "about")
	}
	for _, r := range recs {
		for _, o := range recs {
			if o.ID != r.ID && strings.Contains(r.Notes, o.ID) {
				link("rec:"+r.ID, "rec:"+o.ID, "follows up")
			}
		}
	}

	if work, err := s.Store.WorkTexts(ctx, 200); err == nil {
		n := 0
		for _, w := range work {
			low := strings.ToLower(w.Title + " " + w.Body)
			hit := false
			for _, k := range keys {
				if k.re.MatchString(low) {
					hit = true
					break
				}
			}
			if !hit || n >= 25 {
				continue
			}
			n++
			id := "work:" + w.ID
			add(graphNode{ID: id, Type: "message", Label: w.Title, Sub: w.Kind + " · " + dateOnly(w.UpdatedAt)})
			mentions(id, w.Title+" "+w.Body, "mentions")
		}
	}

	for _, a := range st.Actions {
		if a.Status != "done" && a.Status != "pending" {
			continue
		}
		id := "act:" + a.ID
		add(graphNode{ID: id, Type: "action", Label: a.Readback, Sub: a.Kind, Status: a.Status})
		for _, ev := range evidenceIDs(a.Evidence) {
			link(id, "doc:"+ev, "based on")
			link(id, "rec:"+ev, "based on")
		}
		if rid := recordID(a.Result); rid != "done" {
			link(id, "rec:"+rid, "created")
			link(id, "item:"+rid, "changed")
		}
		var args map[string]any
		_ = json.Unmarshal(a.Args, &args)
		b, _ := json.Marshal(args)
		mentions(id, string(b), "acts on")
	}

	degree := map[string]int{}
	for _, e := range g.Edges {
		degree[e.Source]++
		degree[e.Target]++
	}
	kept := g.Nodes[:0]
	for _, n := range g.Nodes {
		if degree[n.ID] > 0 || n.Type == "person" || n.Type == "asset" {
			kept = append(kept, n)
		}
	}
	g.Nodes = kept
	sort.SliceStable(g.Nodes, func(i, j int) bool { return g.Nodes[i].Type < g.Nodes[j].Type })
	return g, nil
}

func (s *Server) handleContextGraph(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	g, err := s.buildContextGraph(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, g)
}
