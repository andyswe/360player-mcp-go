package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

type getInvitationsIn struct {
	Person string `json:"person,omitempty" jsonschema:"family member (first name or account id); default the whole family"`
	From   string `json:"from,omitempty" jsonschema:"start of the range (default now)"`
	To     string `json:"to,omitempty" jsonschema:"end of the range, a date is inclusive (default +60d); to_answer ignores it and lists all unanswered invitations"`
}

type invitedEvent struct {
	Person      string `json:"person" jsonschema:"family member's first name"`
	State       string `json:"state" jsonschema:"to_answer, attending, not_attending or canceled"`
	Action      string `json:"action" jsonschema:"what the parent or agent should do"`
	Comment     string `json:"comment,omitempty" jsonschema:"the family's comment on the answer (kommentar)"`
	EventID     int    `json:"event_id" jsonschema:"event id, for get_event (details, motståndare, kommentarer)"`
	OrgID       int    `json:"org_id" jsonschema:"club (organization) id"`
	Type        string `json:"type" jsonschema:"match (match: seriematch or träningsmatch), practice (träning), meeting (möte, e.g. föräldramöte), camp (läger/cup) or uncategorized (övrigt, e.g. extra träning or lagavslutning)"`
	Title       string `json:"title" jsonschema:"title (rubrik) as written by the leaders, often in Swedish, e.g. Träningsmatch mot X"`
	Team        string `json:"team,omitempty" jsonschema:"team (lag), e.g. P2016 Blå"`
	Start       string `json:"start" jsonschema:"start time (starttid, avspark for matches)"`
	End         string `json:"end" jsonschema:"end time (sluttid)"`
	MeetAt      string `json:"meet_at,omitempty" jsonschema:"gathering time (samling), when to be there before the start"`
	Location    string `json:"location,omitempty" jsonschema:"place (plats): venue or address"`
	AnswerBy    string `json:"answer_by,omitempty" jsonschema:"deadline for answering (svara senast)"`
	Description string `json:"description,omitempty" jsonschema:"description (beskrivning) by the leaders, often what to bring (ta med) or the opponent"`
}

type invitationSummary struct {
	ToAnswer     int `json:"to_answer" jsonschema:"kallad, inte svarat"`
	Attending    int `json:"attending" jsonschema:"tackat ja"`
	NotAttending int `json:"not_attending" jsonschema:"tackat nej"`
	Canceled     int `json:"canceled" jsonschema:"inställda"`
}

type getInvitationsOut struct {
	From         string            `json:"from"`
	To           string            `json:"to"`
	Summary      invitationSummary `json:"summary"`
	ToAnswer     []invitedEvent    `json:"to_answer" jsonschema:"kallad, inte svarat: the parent should answer in the 360Player app"`
	Attending    []invitedEvent    `json:"attending" jsonschema:"tackat ja: going, remember time and place (calendar, reminder)"`
	NotAttending []invitedEvent    `json:"not_attending" jsonschema:"tackat nej: nothing to do"`
	Canceled     []invitedEvent    `json:"canceled" jsonschema:"inställda: nothing to do, remove from calendar if added"`
}

func (s *server) getInvitations(ctx context.Context, in getInvitationsIn) (getInvitationsOut, error) {
	now := s.now()
	from, _, err := parseWhen(cmp.Or(in.From, "now"), now, s.loc)
	if err != nil {
		return getInvitationsOut{}, err
	}
	to, dateOnly, err := parseWhen(cmp.Or(in.To, "+60d"), now, s.loc)
	if err != nil {
		return getInvitationsOut{}, err
	}
	if dateOnly {
		to = to.AddDate(0, 0, 1)
	}
	if !to.After(from) || to.Sub(from) > 400*24*time.Hour {
		return getInvitationsOut{}, fmt.Errorf("from..to must be a forward range of at most about 13 months")
	}
	f, err := s.family(ctx)
	if err != nil {
		return getInvitationsOut{}, err
	}
	accounts := []int{}
	who := 0
	if in.Person != "" {
		p, err := f.findPerson(in.Person)
		if err != nil {
			return getInvitationsOut{}, err
		}
		who = p.AccountID
		accounts = append(accounts, p.AccountID)
	} else {
		for _, p := range f.People {
			accounts = append(accounts, p.AccountID)
		}
	}

	all, err := s.events(ctx, f, from, to)
	if err != nil {
		return getInvitationsOut{}, err
	}
	// Unanswered invitations after `to` too, as the app counts them.
	seen := map[int]bool{}
	for _, oe := range all {
		seen[oe.Event.ID] = true
	}
	for _, o := range f.Orgs {
		pend, err := memo(ctx, s, fmt.Sprintf("pending:%d:%v", o.ID, accounts), func(ctx context.Context) ([]orgEvent, error) {
			evs, err := s.api.Pending(ctx, o.ID, accounts)
			out := make([]orgEvent, 0, len(evs))
			for _, e := range evs {
				out = append(out, orgEvent{OrgID: o.ID, Event: e})
			}
			return out, err
		})
		if err != nil {
			return getInvitationsOut{}, err
		}
		for _, oe := range pend {
			if !seen[oe.Event.ID] {
				seen[oe.Event.ID] = true
				all = append(all, oe)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b orgEvent) int { return cmp.Compare(a.Event.StartsAt, b.Event.StartsAt) })

	out := getInvitationsOut{From: from.In(s.loc).Format(time.RFC3339), To: to.In(s.loc).Format(time.RFC3339),
		ToAnswer: []invitedEvent{}, Attending: []invitedEvent{}, NotAttending: []invitedEvent{}, Canceled: []invitedEvent{}}
	for _, oe := range all {
		e := oe.Event
		if e.EndsAt <= from.Unix() {
			continue
		}
		ev := s.toEvent(oe.OrgID, e, f, 200)
		for _, inv := range ev.Invitations {
			if who != 0 && inv.AccountID != who {
				continue
			}
			if inv.State != stateToAnswer && e.StartsAt >= to.Unix() {
				continue
			}
			ie := invitedEvent{Person: inv.Person, State: inv.State, Action: inv.Action, Comment: inv.Comment,
				EventID: ev.ID, OrgID: ev.OrgID, Type: ev.Type, Title: ev.Title, Team: ev.Team, Start: ev.Start, End: ev.End,
				MeetAt: ev.MeetAt, Location: ev.Location, AnswerBy: ev.AnswerBy, Description: strings.TrimSpace(ev.Description)}
			switch inv.State {
			case stateToAnswer:
				out.ToAnswer = append(out.ToAnswer, ie)
			case stateAttending:
				out.Attending = append(out.Attending, ie)
			case stateNotAttending:
				out.NotAttending = append(out.NotAttending, ie)
			default:
				out.Canceled = append(out.Canceled, ie)
			}
		}
	}
	out.Summary = invitationSummary{ToAnswer: len(out.ToAnswer), Attending: len(out.Attending),
		NotAttending: len(out.NotAttending), Canceled: len(out.Canceled)}
	return out, nil
}
