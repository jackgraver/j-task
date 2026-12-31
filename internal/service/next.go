package service

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"j-task/internal/model"
)

// Started work untouched for longer than this has stalled, and no longer goes
// ahead of work that isn't started.
const startedStaysFresh = 7 * 24 * time.Hour

// DefaultHold is how long a hold lasts when no length is given.
const DefaultHold = Age(14 * 24 * time.Hour)

// nextRule is why a ticket is where it is in the order. A lower rule goes first.
type nextRule int

const (
	ruleCritical nextRule = iota
	ruleMajor
	ruleStarted
	ruleAskedFor
	ruleMinor
	ruleRest
	// The rules from here on keep a ticket out of Next.
	ruleWaiting
	ruleSomeday
	ruleClosed
)

func ruleOf(t *model.Ticket, now time.Time) nextRule {
	started := t.Status == model.StatusReview || t.Status == model.StatusInProgress
	switch {
	case !t.Status.Open():
		return ruleClosed
	case t.Status == model.StatusSomeday:
		return ruleSomeday
	case t.Held(now) || len(t.BlockedBy) > 0:
		return ruleWaiting
	case t.Harm == model.HarmCritical:
		return ruleCritical
	case t.Harm == model.HarmMajor:
		return ruleMajor
	case started && now.Sub(t.Updated) <= startedStaysFresh:
		return ruleStarted
	case t.Source == model.SourceUser:
		return ruleAskedFor
	case t.Harm == model.HarmMinor:
		return ruleMinor
	default:
		return ruleRest
	}
}

func compareNext(a, b *model.Ticket, now time.Time) int {
	return cmp.Or(
		cmp.Compare(ruleOf(a, now), ruleOf(b, now)),
		cmp.Compare(b.Unblocks, a.Unblocks),
		compareIn(statusOrder, a.Status, b.Status),
		b.Updated.Compare(a.Updated))
}

func (r nextRule) reason(t *model.Ticket) string {
	var why string
	switch r {
	case ruleStarted:
		why = "started"
	case ruleAskedFor:
		why = "you asked for it"
	case ruleRest:
		why = "no harm"
	default:
		why = string(t.Harm) + " harm"
	}
	why += ", " + string(t.Status)
	if t.Unblocks > 0 {
		why += fmt.Sprintf(", unblocks %d", t.Unblocks)
	}
	return why
}

type NextTicket struct {
	Reason string        `json:"reason"`
	Ticket *model.Ticket `json:"ticket"`
}

type NextList struct {
	Tickets []NextTicket `json:"tickets"`
	// Held and Blocked count the tickets left out.
	Held    int `json:"held"`
	Blocked int `json:"blocked"`
}

// Next lists the tickets that can be worked on now, the one to do first on top.
func (s *Service) Next(f Filter) (*NextList, error) {
	f.Sort, f.Reverse = SortNext, false
	ts, err := s.ListTickets(f)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	list := &NextList{Tickets: []NextTicket{}}
	for _, t := range ts {
		switch rule := ruleOf(t, now); {
		case rule < ruleWaiting:
			list.Tickets = append(list.Tickets, NextTicket{rule.reason(t), t})
		case t.Held(now):
			list.Held++
		case len(t.BlockedBy) > 0:
			list.Blocked++
		}
	}
	return list, nil
}

func countUnblocks(ts []*model.Ticket, byID map[string]*model.Ticket) {
	for _, t := range ts {
		if !t.Status.Active() {
			continue
		}
		for _, dep := range t.DependsOn {
			if d := byID[dep]; d != nil {
				d.Unblocks++
			}
		}
	}
}

// Hold keeps a ticket out of Next for a while.
func (s *Service) Hold(id string, length Age) (*model.Ticket, error) {
	return s.reclassify(id, "hold", func(t *model.Ticket) error {
		if !t.Status.Open() {
			return fmt.Errorf("%s is %s, so there is nothing to hold", id, t.Status)
		}
		until := s.Now().UTC().Add(time.Duration(length))
		t.HeldUntil = &until
		return nil
	})
}

func (s *Service) Unhold(id string) (*model.Ticket, error) {
	return s.reclassify(id, "unhold", func(t *model.Ticket) error {
		t.HeldUntil = nil
		return nil
	})
}

// setStatus also ends a hold, unless the ticket is still waiting to be started.
func setStatus(t *model.Ticket, status model.Status) {
	t.Status = status
	if !slices.Contains([]model.Status{model.StatusTriage, model.StatusReady}, status) {
		t.HeldUntil = nil
	}
}
