package api

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

type orgPerson struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Role   string            `json:"role"`
	Lang   string            `json:"lang"`
	Focus  string            `json:"focus"`
	Turns  int               `json:"turns"`
	Topics []store.StatCount `json:"topics"`
}

type orgDoc struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	Lang      string `json:"lang"`
	Source    string `json:"source"`
	UpdatedAt string `json:"updatedAt"`
}

type orgRollup struct {
	People int `json:"people"`
	Assets int `json:"assets"`
	Open   int `json:"open"`
	Alerts int `json:"alerts"`
}

type orgNode struct {
	ID        string                `json:"id"`
	Parent    string                `json:"parent,omitempty"`
	Name      string                `json:"name"`
	Kind      string                `json:"kind"`
	About     string                `json:"about,omitempty"`
	Lead      *orgPerson            `json:"lead,omitempty"`
	People    []orgPerson           `json:"people"`
	Assets    []store.FieldAsset    `json:"assets"`
	Stock     []store.FieldStock    `json:"stock"`
	Customers []store.FieldCustomer `json:"customers"`
	Docs      []orgDoc              `json:"docs"`
	Open      []store.FieldRecord   `json:"open"`
	History   []store.FieldRecord   `json:"history"`
	Recurring []store.Recurrence    `json:"recurring"`
	Systems   []string              `json:"systems"`
	Alerts    []string              `json:"alerts"`
	Rollup    orgRollup             `json:"rollup"`
}

func (s *Server) buildOrgTree(ctx context.Context) ([]orgNode, error) {
	packID := s.pack(ctx)
	units := store.OrgUnits(packID)
	st, err := s.Store.FieldStateAll(ctx)
	if err != nil {
		return nil, err
	}
	docs, err := s.Store.FieldDocs(ctx)
	if err != nil {
		return nil, err
	}
	var recurring []store.Recurrence
	if p, ok := store.PackByID(packID); ok {
		recurring = s.Store.RecurringProblems(ctx, p.Watch, st)
	}
	people := map[string]orgPerson{}
	if list, err := s.Store.People(ctx); err == nil {
		for _, p := range list {
			op := orgPerson{ID: p.ID, Name: p.Name, Role: p.Role, Lang: p.Lang, Focus: p.Focus}
			if pr, ok := s.Store.Profile(ctx, p.ID); ok {
				op.Turns, op.Topics = pr.Turns, pr.Topics
			}
			people[p.ID] = op
		}
	}
	assets := map[string]store.FieldAsset{}
	for _, a := range st.Assets {
		assets[a.ID] = a
	}
	stock := map[string]store.FieldStock{}
	for _, i := range st.Inventory {
		stock[i.SKU] = i
	}
	customers := map[string]store.FieldCustomer{}
	for _, c := range st.Customers {
		customers[c.ID] = c
	}
	uploads := map[string][]orgDoc{}
	if all, err := s.Store.AllDocs(ctx); err == nil {
		for _, d := range all {
			if d.Unit != "" {
				uploads[d.Unit] = append(uploads[d.Unit], orgDoc{ID: d.ID, Title: d.Title, Kind: d.Kind, Lang: d.Lang, Source: d.Source, UpdatedAt: d.UpdatedAt})
			}
		}
	}
	docByID := map[string]store.TextSource{}
	for _, d := range docs {
		docByID[d.ID] = d
	}
	records := append(append(append([]store.FieldRecord{}, st.WorkOrders...), st.Tickets...), st.Faults...)
	sort.Slice(records, func(i, j int) bool { return records[i].CreatedAt > records[j].CreatedAt })

	nodes := make([]orgNode, 0, len(units))
	ownRecords := map[string]map[string]bool{}
	for _, u := range units {
		n := orgNode{ID: u.ID, Parent: u.Parent, Name: u.Name, Kind: u.Kind, About: u.About, Systems: u.Systems,
			People: []orgPerson{}, Assets: []store.FieldAsset{}, Stock: []store.FieldStock{}, Customers: []store.FieldCustomer{},
			Docs: []orgDoc{}, Open: []store.FieldRecord{}, History: []store.FieldRecord{}, Recurring: []store.Recurrence{}, Alerts: []string{}}
		if p, ok := people[u.Lead]; ok {
			n.Lead = &p
		}
		for _, id := range u.People {
			if p, ok := people[id]; ok {
				n.People = append(n.People, p)
			}
		}
		terms := append([]string{}, u.Match...)
		for _, id := range u.Assets {
			terms = append(terms, id)
			if a, ok := assets[id]; ok {
				n.Assets = append(n.Assets, a)
				if a.Status == "degraded" || a.Status == "down" {
					n.Alerts = append(n.Alerts, a.Name+" is "+a.Status)
				}
			}
		}
		for _, sku := range u.Stock {
			terms = append(terms, sku)
			if i, ok := stock[sku]; ok {
				n.Stock = append(n.Stock, i)
				if i.ReorderAt > 0 && i.Qty <= i.ReorderAt {
					n.Alerts = append(n.Alerts, "Low stock: "+i.Name)
				}
			}
		}
		for _, id := range u.Customers {
			terms = append(terms, id)
			if c, ok := customers[id]; ok {
				n.Customers = append(n.Customers, c)
			}
		}
		for _, id := range u.Docs {
			if d, ok := docByID[id]; ok {
				n.Docs = append(n.Docs, orgDoc{ID: d.ID, Title: d.Title, Kind: d.Kind, Lang: d.Lang, Source: d.Source, UpdatedAt: d.UpdatedAt})
			}
		}
		n.Docs = append(n.Docs, uploads[u.ID]...)
		if len(u.Assets) > 0 {
			for _, d := range docs {
				if (d.Kind == "captured" || d.Kind == "learned") && mentionsAny(d.Title+" "+d.Body, u.Assets) {
					n.Docs = append(n.Docs, orgDoc{ID: d.ID, Title: d.Title, Kind: d.Kind, Lang: d.Lang, Source: d.Source, UpdatedAt: d.UpdatedAt})
				}
			}
		}
		mine := map[string]bool{}
		for _, r := range records {
			if !mentionsAny(r.ID+" "+r.AssetID+" "+r.Code+" "+r.Title+" "+r.Notes, terms) {
				continue
			}
			mine[r.ID] = true
			if isClosed(r.Status) {
				if len(n.History) < 5 {
					n.History = append(n.History, r)
				}
			} else {
				n.Open = append(n.Open, r)
			}
		}
		ownRecords[u.ID] = mine
		for _, rc := range recurring {
			if mentionsAny(rc.Key, terms) {
				n.Recurring = append(n.Recurring, rc)
				n.Alerts = append(n.Alerts, "Recurring: "+rc.Note)
			}
		}
		nodes = append(nodes, n)
	}

	children := map[string][]int{}
	for i, n := range nodes {
		children[n.Parent] = append(children[n.Parent], i)
	}
	var walk func(i int) (map[string]bool, map[string]bool, map[string]bool, map[string]bool)
	walk = func(i int) (map[string]bool, map[string]bool, map[string]bool, map[string]bool) {
		n := &nodes[i]
		ppl, ast, open, alerts := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, p := range n.People {
			ppl[p.ID] = true
		}
		if n.Lead != nil {
			ppl[n.Lead.ID] = true
		}
		for _, a := range n.Assets {
			ast[a.ID] = true
		}
		for _, r := range n.Open {
			open[r.ID] = true
		}
		for _, a := range n.Alerts {
			alerts[a] = true
		}
		for _, c := range children[n.ID] {
			cp, ca, co, cl := walk(c)
			merge(ppl, cp)
			merge(ast, ca)
			merge(open, co)
			merge(alerts, cl)
		}
		n.Rollup = orgRollup{People: len(ppl), Assets: len(ast), Open: len(open), Alerts: len(alerts)}
		return ppl, ast, open, alerts
	}
	for _, i := range children[""] {
		walk(i)
	}
	return nodes, nil
}

func mentionsAny(text string, terms []string) bool {
	t := strings.ToLower(text)
	for _, k := range terms {
		if k != "" && strings.Contains(t, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

func merge(dst, src map[string]bool) {
	for k := range src {
		dst[k] = true
	}
}

func isClosed(status string) bool {
	switch strings.ToLower(status) {
	case "done", "closed", "resolved":
		return true
	}
	return false
}

func (s *Server) handleOrgTree(w http.ResponseWriter, r *http.Request) {
	s.seedField(r.Context())
	nodes, err := s.buildOrgTree(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"pack": s.pack(r.Context()), "units": nodes})
}
