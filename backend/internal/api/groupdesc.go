package api

import (
	"context"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

/**
 * A group's written description as a way to file mail.
 *
 * Preferences -> Groups has a line per group and sub-group saying what belongs there ("candidates HDFC HR chases
 * about their pre-offer kit"). Until now that only advised the model. Now it also FILES: for a mail that no filter
 * of yours has filed, the descriptions are put to the same matcher routines use, and the answer is ONE group or none.
 *
 * Order of authority: you moved it > a filter of yours > a group description > the model's own guess.
 *
 * Cost, the same shape as routines:
 *   - the group is decided ONCE per mail and kept (group_desc_matches), however often the mail is looked at;
 *   - no call when there is no description at all;
 *   - Jev (cheap, about 0.3 s) when its key is there, Claude otherwise; at most descMatchPerPass mails a pass;
 *   - unsure means NONE, and a mail with no match goes on to the model's filing as before;
 *   - a mail a description files is not sent to the model to be filed.
 * Only mail on accounts where AI is allowed is ever looked at.
 */

const descMatchPerPass = 30

// groupDescriber is the matcher for group descriptions. A field so tests can say what it decided.
var groupDescriber = func(ctx context.Context, m mailText, cands []described) (string, string, error) {
	return matchDescribed(ctx, m, cands, "group")
}

// groupKey is one candidate's id: the group and sub-group joined, since a group has no id of its own.
func groupKey(space, issue string) string { return space + "\x1f" + issue }

func splitGroupKey(k string) (space, issue string) {
	a, b, _ := strings.Cut(k, "\x1f")
	return a, b
}

// groupDescriptions lists every group that has a written description, as candidates for the matcher.
func (s *Server) groupDescriptions(ctx context.Context) []described {
	notes, _ := s.Store.GroupNotes(ctx)
	var out []described
	for _, n := range notes {
		if n.Kind != store.NoteDefinition || strings.TrimSpace(n.Body) == "" || n.Space == "" {
			continue
		}
		where := n.Space
		if n.Issue != "" {
			where += " > " + n.Issue
		}
		out = append(out, described{ID: groupKey(n.Space, n.Issue), For: n.Body + " (group: " + where + ")"})
	}
	return out
}

// applyGroupDescriptions files, by description, the mails that nothing of yours has filed yet. It returns how
// many it filed. A mail already filed by you, a filter or a description is left alone; a mail the model filed
// before is only re-read when withExisting.
func (s *Server) applyGroupDescriptions(ctx context.Context, items []*store.InboxItem, withExisting bool) (int, error) {
	cands := s.groupDescriptions(ctx)
	if len(cands) == 0 {
		return 0, nil
	}
	filed, _ := s.Store.InboxSpacesAll(ctx)
	asked, n := 0, 0
	for _, it := range items {
		cur := filed[it.ID]
		if cur != nil && (cur.ByPerson || cur.RuleID != "" || (!withExisting && !cur.ByDesc && cur.Space != "")) {
			continue
		}
		if !s.aiAllowed(ctx, it) {
			continue
		}
		d, ok := s.Store.GroupDescMatchFor(ctx, it.ID)
		if !ok {
			if asked >= descMatchPerPass {
				continue
			}
			asked++
			body := it.FullContent
			if body == "" {
				body = it.Summary
			}
			id, why, err := groupDescriber(ctx, mailText{ID: it.ID, Sender: it.Sender, Subject: it.Title, Body: body}, cands)
			if err != nil {
				s.Log.Warn("group description matching failed", "item", it.ID, "error", err)
				continue
			}
			d = store.GroupDescMatch{ItemID: it.ID, Reason: why}
			d.Space, d.Issue = splitGroupKey(id)
			if id == "" {
				d.Space, d.Issue = "", ""
			}
			if err := s.Store.PutGroupDescMatch(ctx, d); err != nil {
				continue
			}
		}
		if d.Space == "" {
			continue
		}
		if cur != nil && cur.Space == d.Space && cur.Issue == d.Issue {
			continue
		}
		if ok, err := s.Store.PutDescFiling(ctx, it.ID, d.Space, d.Issue); err != nil {
			return n, err
		} else if ok {
			n++
		}
	}
	return n, nil
}
