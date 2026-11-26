package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andyswe/360player-mcp-go/internal/player360"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var stockholm, _ = time.LoadLocation("Europe/Stockholm")

// 2026-11-26 12:00 Stockholm.
var testNow = time.Date(2026, 11, 26, 12, 0, 0, 0, stockholm)

func unix(day, hour int) int64 {
	return time.Date(2026, 11, day, hour, 0, 0, 0, stockholm).Unix()
}

type fake struct {
	logins   atomic.Int32
	requests atomic.Int32
	version  string // the version the API demands
	token    string // the token currently accepted
}

// fakeAPI serves a tiny family: parent Pia (account 1) with child Kim (account 2, user 20 in club 500).
// Club 500 has a match (canceled), a practice and a meeting where only the parent is invited.
func fakeAPI(t *testing.T, f *fake) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<html><script>window['TS'] = {"apiUrl":"/api","version":%q};</script></html>`, f.version)
	})
	checkVersion := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("X-Client-Version") != f.version {
			w.WriteHeader(http.StatusUpgradeRequired)
			return false
		}
		return true
	}
	mux.HandleFunc("POST /api/v1/auth", func(w http.ResponseWriter, r *http.Request) {
		if !checkVersion(w, r) {
			return
		}
		body, _ := io.ReadAll(r.Body)
		var in map[string]string
		_ = json.Unmarshal(body, &in)
		if in["username"] != "pia@example.com" || in["password"] != "pw" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":"invalid credentials"}`)
			return
		}
		n := f.logins.Add(1)
		f.token = fmt.Sprintf("tok%d", n)
		fmt.Fprintf(w, `{"account":{"id":1,"firstName":"Pia","lastName":"Test","birthDate":"1980-01-01","users":null},"token":%q}`, f.token)
	})
	js := func(s string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			f.requests.Add(1)
			if !checkVersion(w, r) {
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+f.token {
				w.WriteHeader(401)
				return
			}
			fmt.Fprint(w, s)
		}
	}
	kim := `{"id":20,"accountId":2,"firstName":"Kim","lastName":"Test"}`
	pia := `{"id":21,"accountId":1,"firstName":"Pia","lastName":"Test"}`
	other := `{"id":30,"accountId":3,"firstName":"Olle","lastName":"Annan"}`
	coach := `{"id":40,"accountId":4,"firstName":"Tina","lastName":"Tränare"}`
	group := `{"id":700,"name":"P2017 Test"}`
	ev := func(id int, typ, status, title string, start int64, users string) string {
		return fmt.Sprintf(`{"id":%d,"groupId":700,"startsAt":%d,"endsAt":%d,"title":%q,"description":"Ta med vattenflaska","location":"Planen",
			"type":%q,"status":%q,"meetBeforeMinutes":30,"rsvpBefore":null,"group":%s,"users":[%s],
			"attendanceStats":{"acceptedCount":5,"declinedCount":2,"pendingCount":1}}`, id, start, start+3600, title, typ, status, group, users)
	}
	eu := func(user, status, role string) string {
		return fmt.Sprintf(`{"status":%q,"attendanceStatus":"unset","role":%q,"comment":"","user":%s}`, status, role, user)
	}
	mux.HandleFunc("GET /api/v1/account-relations", js(`{"records":[{"accountId":1,"targetAccountId":2,"type":"legalGuardian",
		"targetAccount":{"id":2,"firstName":"Kim","lastName":"Test","birthDate":"2017-05-05","users":[{"id":20,"accountId":2,"organizationId":500,"organization":{"name":" Test FF"}}]}}]}`))
	mux.HandleFunc("GET /api/v1/organizations/500/events", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("from") == "" || r.URL.Query().Get("to") == "" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"missing query parameter from"}`)
			return
		}
		js(`{"meta":{"totalCount":4},"records":[`+
			ev(103, "meeting", "published", "Föräldramöte", unix(30, 18), eu(pia, "pending", "participant"))+`,`+
			ev(101, "match", "canceled", "Match mot Exempel IF", unix(28, 10), eu(kim, "pending", "participant"))+`,`+
			ev(102, "practice", "published", "Träning", unix(27, 17), eu(kim, "accepted", "participant"))+`,`+
			ev(104, "practice", "published", "Söndagsträning", unix(29, 17), eu(kim, "declined", "participant"))+`,`+
			ev(100, "practice", "published", "Gammal träning", unix(20, 17), eu(kim, "declined", "participant"))+`]}`)(w, r)
	})
	// Unanswered invitations, no date range: one far ahead (outside the default ranges) and the meeting.
	mux.HandleFunc("GET /api/v1/organizations/500/events/pending", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("account_ids") == "" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"one of account_ids or user_ids needs to be set"}`)
			return
		}
		js(`{"records":[`+ev(103, "meeting", "published", "Föräldramöte", unix(30, 18), eu(pia, "pending", "participant"))+`,`+
			strings.Replace(ev(200, "camp", "published", "Vårläger", unix(30, 9)+120*86400, eu(kim, "pending", "participant")),
				`"rsvpBefore":null`, fmt.Sprintf(`"rsvpBefore":%d`, unix(30, 9)+100*86400), 1)+`]}`)(w, r)
	})
	mux.HandleFunc("GET /api/v1/organizations/500/events/101", js(`{"id":101,"groupId":700,"startsAt":`+fmt.Sprint(unix(28, 10))+`,"endsAt":`+fmt.Sprint(unix(28, 11))+`,
		"title":"Match mot Exempel IF","type":"match","status":"canceled","group":`+group+`,"user":{"firstName":"Tina","lastName":"Tränare"},
		"users":[`+eu(kim, "pending", "participant")+`,`+eu(other, "accepted", "participant")+`,`+eu(coach, "accepted", "organizer")+`],
		"game":{"id":9,"homeTeam":{"name":"P2017 Test"},"awayTeam":{"name":"Exempel IF"},"isFriendly":true,
			"fields":[{"icon":"schedule","label":"Matchstart: "},{"icon":"dashboard","label":"7v7"},{"icon":"stadium","label":"Konstgräs"}]}}`))
	mux.HandleFunc("GET /api/v1/organizations/500/events/101/comments", js(`{"records":[{"id":1,"comment":"Matchen är inställd pga snö.","createdAt":`+
		fmt.Sprint(unix(27, 9))+`,"user":{"firstName":"Tina","lastName":"Tränare"}}]}`))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func newTestServer(t *testing.T, f *fake) *server {
	api := player360.New("pia@example.com", "pw")
	api.AppURL = fakeAPI(t, f).URL
	return &server{api: api, loc: stockholm, now: func() time.Time { return testNow }, ttl: time.Minute}
}

func ids(evs []eventOut) []int {
	var out []int
	for _, e := range evs {
		out = append(out, e.ID)
	}
	return out
}

func TestListFamily(t *testing.T) {
	s := newTestServer(t, &fake{version: "9.9.9"})
	out, err := s.listFamily(context.Background(), listFamilyIn{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.People) != 2 || out.People[0].Relation != "self" || out.People[1].FirstName != "Kim" ||
		out.People[1].BirthYear != 2017 || out.People[1].Clubs[0].Name != "Test FF" || out.People[1].Clubs[0].UserID != 20 {
		t.Fatalf("unexpected family: %+v", out.People)
	}
}

func TestListEvents(t *testing.T) {
	s := newTestServer(t, &fake{version: "9.9.9"})
	ctx := context.Background()
	cases := []struct {
		in   listEventsIn
		want []int
	}{
		{listEventsIn{}, []int{102, 101, 104, 103}},
		{listEventsIn{From: "-14d"}, []int{100, 102, 101, 104, 103}},
		{listEventsIn{Person: "kim"}, []int{102, 101, 104}},
		{listEventsIn{Person: "Pia"}, []int{103}},
		{listEventsIn{Type: "match"}, []int{101}},
		{listEventsIn{Type: "practice, match", Status: "active"}, []int{102, 104}},
		{listEventsIn{Status: "canceled"}, []int{101}},
		{listEventsIn{State: "not_attending", Person: "Kim"}, []int{104}},
		{listEventsIn{State: "canceled"}, []int{101}},
		{listEventsIn{State: "to_answer"}, []int{103}},
		{listEventsIn{Query: "möte|exempel"}, []int{101, 103}},
		{listEventsIn{To: "2026-11-27"}, []int{102}},
		{listEventsIn{Limit: 1}, []int{102}},
	}
	for _, c := range cases {
		out, err := s.listEvents(ctx, c.in)
		if err != nil {
			t.Fatalf("%+v: %v", c.in, err)
		}
		if got := ids(out.Events); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%+v: got %v, want %v", c.in, got, c.want)
		}
	}
	out, _ := s.listEvents(ctx, listEventsIn{Type: "match"})
	m := out.Events[0]
	if !m.Canceled || m.Start != "2026-11-28T10:00:00+01:00" || m.MeetAt != "2026-11-28T09:30:00+01:00" || m.Team != "P2017 Test" ||
		len(m.Invitations) != 1 || m.Invitations[0].Person != "Kim" || m.Invitations[0].Response != "pending" || m.Invitations[0].State != "canceled" || m.TeamAnswers.Pending != 1 {
		t.Errorf("unexpected match: %+v", m)
	}
	if _, err := s.listEvents(ctx, listEventsIn{Person: "Nobody"}); err == nil || !strings.Contains(err.Error(), "Kim") {
		t.Errorf("unknown person should list known names, got %v", err)
	}
	if _, err := s.listEvents(ctx, listEventsIn{Status: "bogus"}); err == nil {
		t.Error("bad status accepted")
	}
}

func TestGetInvitations(t *testing.T) {
	s := newTestServer(t, &fake{version: "9.9.9"})
	ctx := context.Background()
	out, err := s.getInvitations(ctx, getInvitationsIn{})
	if err != nil {
		t.Fatal(err)
	}
	evIDs := func(l []invitedEvent) string {
		var b []string
		for _, e := range l {
			b = append(b, fmt.Sprintf("%s:%d", e.Person, e.EventID))
		}
		return strings.Join(b, ",")
	}
	got := fmt.Sprint(out.Summary, " ", evIDs(out.ToAnswer), " | ", evIDs(out.Attending), " | ", evIDs(out.NotAttending), " | ", evIDs(out.Canceled))
	want := "{2 1 1 1} Pia:103,Kim:200 | Kim:102 | Kim:104 | Kim:101"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	camp := out.ToAnswer[1]
	if camp.Type != "camp" || camp.AnswerBy == "" || !strings.Contains(camp.Action, "360Player app before") {
		t.Errorf("unexpected to_answer entry: %+v", camp)
	}
	if !strings.Contains(out.Attending[0].Action, "calendar") || !strings.Contains(out.NotAttending[0].Action, "nothing to do") {
		t.Errorf("unexpected actions: %q / %q", out.Attending[0].Action, out.NotAttending[0].Action)
	}
	kim, err := s.getInvitations(ctx, getInvitationsIn{Person: "Kim"})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(kim.Summary) != "{1 1 1 1}" {
		t.Errorf("Kim summary = %v", kim.Summary)
	}
}

func TestGetEvent(t *testing.T) {
	s := newTestServer(t, &fake{version: "9.9.9"})
	out, err := s.getEvent(context.Background(), getEventIn{EventID: 101})
	if err != nil {
		t.Fatal(err)
	}
	if out.OrgID != 500 || out.HomeTeam != "P2017 Test" || out.AwayTeam != "Exempel IF" || !out.Friendly ||
		fmt.Sprint(out.MatchInfo) != "[7v7 Konstgräs]" || out.Organizer != "Tina Tränare" {
		t.Errorf("unexpected event: %+v", out)
	}
	if fmt.Sprint(out.Players.Accepted, out.Players.Pending, out.Leaders.Accepted) != "[Olle A.] [Kim T.] [Tina T.]" {
		t.Errorf("unexpected answers: %+v %+v", out.Players, out.Leaders)
	}
	if len(out.Comments) != 1 || !strings.Contains(out.Comments[0].Text, "inställd") || out.Comments[0].Author != "Tina Tränare" {
		t.Errorf("unexpected comments: %+v", out.Comments)
	}
	if _, err := s.getEvent(context.Background(), getEventIn{EventID: 999}); err == nil {
		t.Error("missing event should fail")
	}
}

func TestReloginAndVersionRefresh(t *testing.T) {
	f := &fake{version: "1.0.0"}
	s := newTestServer(t, f)
	ctx := context.Background()
	if _, err := s.listFamily(ctx, listFamilyIn{}); err != nil {
		t.Fatal(err)
	}
	// The web app is updated and the token revoked: the client must re-read the version and log in again.
	f.version, f.token = "2.0.0", "revoked"
	s.cache = nil
	if _, err := s.listFamily(ctx, listFamilyIn{}); err != nil {
		t.Fatal(err)
	}
	if f.logins.Load() != 2 {
		t.Errorf("logins = %d, want 2", f.logins.Load())
	}
}

func TestBadPassword(t *testing.T) {
	s := newTestServer(t, &fake{version: "9.9.9"})
	s.api.Password = "wrong"
	if err := s.api.Login(context.Background()); err == nil || !strings.Contains(err.Error(), "login refused") {
		t.Fatalf("want login refused, got %v", err)
	}
}

// TestMCP runs the real server over an in-memory transport and checks the tool list and a structured result.
func TestMCP(t *testing.T) {
	s := newTestServer(t, &fake{version: "9.9.9"})
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	srv := newServer(slog.New(slog.NewTextHandler(io.Discard, nil)), s)
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range tools.Tools {
		names = append(names, tl.Name)
	}
	if fmt.Sprint(names) != "[get_event get_invitations list_events list_family]" {
		t.Errorf("tools = %v", names)
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_events", Arguments: map[string]any{"type": "match", "person": "Kim"}})
	if err != nil || res.IsError {
		t.Fatalf("call failed: %v %+v", err, res)
	}
	b, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(b), `"canceled":true`) {
		t.Errorf("structured result: %s", b)
	}
}
