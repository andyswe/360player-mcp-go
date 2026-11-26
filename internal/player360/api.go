package player360

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Account is a person's login (parent) or a child account managed by a guardian.
type Account struct {
	ID        int    `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	BirthDate string `json:"birthDate"`
	Users     []User `json:"users"`
}

// User is an account's membership in one organization (club).
type User struct {
	ID             int    `json:"id"`
	AccountID      int    `json:"accountId"`
	OrganizationID int    `json:"organizationId"`
	FirstName      string `json:"firstName"`
	LastName       string `json:"lastName"`
	Organization   *Group `json:"organization"`
}

// Group is a club (organization) or a team.
type Group struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	OrganizationID *int   `json:"organizationId"`
}

// Relation links the logged-in account to another one (type "legalGuardian" for children).
type Relation struct {
	AccountID       int     `json:"accountId"`
	TargetAccountID int     `json:"targetAccountId"`
	Type            string  `json:"type"`
	ApprovedAt      *int64  `json:"approvedAt"`
	TargetAccount   Account `json:"targetAccount"`
}

type records[T any] struct {
	Records []T `json:"records"`
}

// Relations returns the logged-in account's relations (children etc.).
func (c *Client) Relations(ctx context.Context) ([]Relation, error) {
	var out records[Relation]
	err := c.Get(ctx, "/v1/account-relations", nil, &out)
	return out.Records, err
}

// EventUser is one invited person's entry on an event.
type EventUser struct {
	ID               int    `json:"id"`
	UserID           int    `json:"userId"`
	EventID          int    `json:"eventId"`
	Status           string `json:"status"`           // pending, accepted, declined
	AttendanceStatus string `json:"attendanceStatus"` // unset, attended, other, ...
	Comment          string `json:"comment"`
	Role             string `json:"role"` // participant, organizer
	User             *struct {
		ID        int    `json:"id"`
		AccountID int    `json:"accountId"`
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
	} `json:"user"`
}

// Event is a calendar event: match, practice, meeting, camp, uncategorized, ...
type Event struct {
	ID                int         `json:"id"`
	GroupID           int         `json:"groupId"`
	EventSeriesID     *int        `json:"eventSeriesId"`
	StartsAt          int64       `json:"startsAt"`
	EndsAt            int64       `json:"endsAt"`
	Timezone          string      `json:"timezone"`
	Title             string      `json:"title"`
	Description       string      `json:"description"`
	Location          string      `json:"location"`
	Type              string      `json:"type"`
	Status            string      `json:"status"` // published, canceled, draft?
	MeetBeforeMinutes int         `json:"meetBeforeMinutes"`
	RSVPBefore        *int64      `json:"rsvpBefore"`
	GameID            *int        `json:"gameId"`
	Group             *Group      `json:"group"`
	Users             []EventUser `json:"users"`
	Game              *Game       `json:"game"`
	CreatedAt         int64       `json:"createdAt"`
	UpdatedAt         int64       `json:"updatedAt"`
	AttendanceStats   *struct {
		AcceptedCount            int `json:"acceptedCount"`
		AcceptedParticipantCount int `json:"acceptedParticipantCount"`
		DeclinedCount            int `json:"declinedCount"`
		PendingCount             int `json:"pendingCount"`
	} `json:"attendanceStats"`
	User *struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
	} `json:"user"` // creator
}

// Game is the match info attached to a match event (event detail only).
type Game struct {
	ID         int       `json:"id"`
	HomeTeam   *GameTeam `json:"homeTeam"`
	AwayTeam   *GameTeam `json:"awayTeam"`
	IsFriendly bool      `json:"isFriendly"`
	Fields     []struct {
		Icon  string `json:"icon"`
		Label string `json:"label"`
	} `json:"fields"`
}

// GameTeam is one side of a game.
type GameTeam struct {
	Name    string `json:"name"`
	GroupID *int   `json:"groupId"`
}

// Comment is a comment on an event (often the coach explaining a change or cancellation).
type Comment struct {
	ID              int    `json:"id"`
	Comment         string `json:"comment"`
	ParentCommentID *int   `json:"parentCommentId"`
	CreatedAt       int64  `json:"createdAt"`
	User            *struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
	} `json:"user"`
}

// Events returns the events of an organization between from and to that concern
// the logged-in account or its children (the API filters by the caller).
func (c *Client) Events(ctx context.Context, orgID int, from, to time.Time) ([]Event, error) {
	q := url.Values{"from": {strconv.FormatInt(from.Unix(), 10)}, "to": {strconv.FormatInt(to.Unix(), 10)}}
	var out records[Event]
	err := c.Get(ctx, fmt.Sprintf("/v1/organizations/%d/events", orgID), q, &out)
	return out.Records, err
}

// Event returns one event with all invited users and the game (for matches).
func (c *Client) Event(ctx context.Context, orgID, eventID int) (Event, error) {
	var out Event
	err := c.Get(ctx, fmt.Sprintf("/v1/organizations/%d/events/%d", orgID, eventID), nil, &out)
	return out, err
}

// Comments returns an event's comments, newest first.
func (c *Client) Comments(ctx context.Context, orgID, eventID int) ([]Comment, error) {
	var out records[Comment]
	err := c.Get(ctx, fmt.Sprintf("/v1/organizations/%d/events/%d/comments", orgID, eventID), nil, &out)
	return out.Records, err
}

// Pending returns the upcoming, not cancelled events in an organization where one of
// the accounts is invited and has not answered yet (what the app counts as
// unanswered invitations). No date range: all of them.
func (c *Client) Pending(ctx context.Context, orgID int, accountIDs []int) ([]Event, error) {
	ids := make([]string, len(accountIDs))
	for i, id := range accountIDs {
		ids[i] = strconv.Itoa(id)
	}
	var out records[Event]
	err := c.Get(ctx, fmt.Sprintf("/v1/organizations/%d/events/pending", orgID), url.Values{"account_ids": {strings.Join(ids, ",")}}, &out)
	return out.Records, err
}
