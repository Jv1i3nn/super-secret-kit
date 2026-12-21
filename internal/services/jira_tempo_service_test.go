package services

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"ssk/internal/models"
	"ssk/internal/services/jira"
	"ssk/internal/services/tempo"
)

func TestGetDaysOffForDatesUsesTheYearOfEachDate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("year") {
		case "2026":
			_, _ = w.Write([]byte(`{"results":[{"date":"2026-12-25"}]}`))
		case "2027":
			_, _ = w.Write([]byte(`{"results":[{"date":"2027-01-01"}]}`))
		default:
			t.Errorf("unexpected year in %s", r.URL)
		}
	}))
	defer server.Close()

	s := &JiraTempoService{tempoClient: tempo.NewClient(server.URL, &models.Credentials{Username: "token"})}
	// Filling late December from January: Christmas must still be a day off.
	got, err := s.GetDaysOffForDates([]time.Time{
		time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("GetDaysOffForDates() error = %v", err)
	}
	if want := []string{"2026-12-25", "2027-01-01"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("GetDaysOffForDates() = %v, want %v", got, want)
	}
	if !IsDayOff(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), got) {
		t.Fatal("2026-12-25 should be a day off")
	}
}

func TestBuildAutoFillDateWindow(t *testing.T) {
	now := time.Date(2026, 4, 2, 15, 30, 0, 0, time.UTC)

	dates := BuildAutoFillDateWindow(now)

	if len(dates) != 6 {
		t.Fatalf("BuildAutoFillDateWindow() len = %d, want 6", len(dates))
	}

	if got := dates[0].Format("2006-01-02"); got != "2026-03-28" {
		t.Fatalf("first date = %s, want 2026-03-28", got)
	}

	if got := dates[5].Format("2006-01-02"); got != "2026-04-02" {
		t.Fatalf("last date = %s, want 2026-04-02", got)
	}
}

func TestIsTicketEligibleForDay_RequiresCreationOnOrBeforeTargetDay(t *testing.T) {
	day := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	ticket := testTicket("PROJ-1", "1001", "2026-04-02T09:00:00.000+0000", "2026-04-02T10:00:00.000+0000", "")

	if IsTicketEligibleForDay(ticket, day, time.UTC) {
		t.Fatal("ticket should not be eligible before its creation date")
	}
}

func TestIsTicketEligibleForDay_RejectsSameDayCompletion(t *testing.T) {
	day := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	ticket := testTicket("PROJ-1", "1001", "2026-03-20T09:00:00.000+0000", "2026-04-01T10:00:00.000+0000", "2026-04-01T17:30:00.000+0000")

	if IsTicketEligibleForDay(ticket, day, time.UTC) {
		t.Fatal("ticket should not be eligible on its resolution day")
	}
}

func TestIsTicketEligibleForDay_AllowsLaterCompletion(t *testing.T) {
	day := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	ticket := testTicket("PROJ-1", "1001", "2026-03-20T09:00:00.000+0000", "2026-04-02T10:00:00.000+0000", "2026-04-02T17:30:00.000+0000")

	if !IsTicketEligibleForDay(ticket, day, time.UTC) {
		t.Fatal("ticket should be eligible before its resolution day")
	}
}

func TestSelectMostRecentlyUpdatedEligibleTicket(t *testing.T) {
	day := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	tickets := []jira.Ticket{
		testTicket("PROJ-1", "1001", "2026-03-20T09:00:00.000+0000", "2026-04-01T09:00:00.000+0000", ""),
		testTicket("PROJ-2", "1002", "2026-03-21T09:00:00.000+0000", "2026-04-01T11:00:00.000+0000", ""),
		testTicket("PROJ-3", "1003", "2026-04-02T09:00:00.000+0000", "2026-04-01T12:00:00.000+0000", ""),
	}

	selected, ok := SelectMostRecentlyUpdatedEligibleTicket(tickets, day, time.UTC)
	if !ok {
		t.Fatal("expected an eligible ticket")
	}

	if selected.Key != "PROJ-2" {
		t.Fatalf("selected key = %s, want PROJ-2", selected.Key)
	}
}

func TestAutoFillDay_DryRun(t *testing.T) {
	service := &JiraTempoService{}
	day := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	tickets := []jira.Ticket{
		testTicket("PROJ-1", "1001", "2026-03-20T09:00:00.000+0000", "2026-04-01T11:00:00.000+0000", ""),
	}
	worklogs := map[string]DayWorklogs{
		"2026-04-01": {Spent: 3 * 3600, Busy: [][2]int{{8 * 3600, 11 * 3600}}},
	}

	result := service.autoFillDay(day, nil, worklogs, tickets, true)

	if result.Status != "filled" {
		t.Fatalf("status = %s, want filled", result.Status)
	}

	if result.TicketKey != "PROJ-1" {
		t.Fatalf("ticket = %s, want PROJ-1", result.TicketKey)
	}

	if result.AddedSeconds != 5*3600 {
		t.Fatalf("added seconds = %d, want %d", result.AddedSeconds, 5*3600)
	}

	if result.StartTime != "11:00:00" {
		t.Fatalf("start time = %s, want 11:00:00, after the 3h already logged", result.StartTime)
	}
}

func TestAutoFillDay_SkipsAlreadyAboveTarget(t *testing.T) {
	service := &JiraTempoService{}
	day := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	worklogs := map[string]DayWorklogs{
		"2026-04-01": {Spent: 9 * 3600, Busy: [][2]int{{8 * 3600, 17 * 3600}}},
	}

	result := service.autoFillDay(day, nil, worklogs, nil, true)

	if result.Status != "skipped" {
		t.Fatalf("status = %s, want skipped", result.Status)
	}

	if result.Reason != "already above target" {
		t.Fatalf("reason = %s, want already above target", result.Reason)
	}
}

func testTicket(key, id, created, updated, resolution string) jira.Ticket {
	fields := map[string]interface{}{
		"summary": "Test summary",
		"created": created,
		"updated": updated,
	}
	if resolution != "" {
		fields["resolutiondate"] = resolution
	}

	return jira.Ticket{
		ID:     id,
		Key:    key,
		Fields: fields,
	}
}

func TestNextStartTakesTheFirstFreeSlotFrom8(t *testing.T) {
	w := func(start string, hours float64) tempo.Worklog {
		return tempo.Worklog{StartDate: "2026-12-01", StartTime: start, TimeSpentSeconds: int(hours * 3600)}
	}
	tests := []struct {
		name         string
		worklogs     []tempo.Worklog
		hours        float64
		want         string
		wantOverlaps bool
	}{
		{"empty day starts at 08:00", nil, 3, "08:00:00", false},
		{"after contiguous worklogs", []tempo.Worklog{w("08:00:00", 3), w("11:00:00", 2)}, 3, "13:00:00", false},
		{"before a worklog logged by hand in the afternoon", []tempo.Worklog{w("14:00:00", 1)}, 2, "08:00:00", false},
		{"after it when the morning is too short", []tempo.Worklog{w("14:00:00", 1)}, 7, "15:00:00", false},
		{"in a gap between worklogs", []tempo.Worklog{w("08:00:00", 2), w("13:00:00", 3)}, 3, "10:00:00", false},
		{"a late worklog logged by hand does not block the day", []tempo.Worklog{w("18:30:00", 1)}, 7, "08:00:00", false},
		{"after overlapping worklogs logged at 08:00", []tempo.Worklog{w("08:00:00", 3), w("08:00:00", 2)}, 1, "11:00:00", false},
		{"not before 08:00", []tempo.Worklog{w("07:00:00", 0.5)}, 1, "08:00:00", false},
		{"unreadable start time taken as 08:00", []tempo.Worklog{w("", 2), w("8h", 1)}, 1, "10:00:00", false},
		{"fractional end", []tempo.Worklog{w("08:00:00", 2.5)}, 1, "10:30:00", false},
		{"ends at midnight", []tempo.Worklog{w("08:00:00", 12)}, 4, "20:00:00", false},
		{"an empty worklog takes no slot", []tempo.Worklog{w("10:00:00", 0)}, 3, "08:00:00", false},
		{"no free slot: 08:00, overlapping", []tempo.Worklog{w("08:00:00", 12)}, 5, "08:00:00", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, overlaps := SummarizeWorklogs(tt.worklogs)["2026-12-01"].NextStart(int(tt.hours * 3600))
			if got != tt.want || overlaps != tt.wantOverlaps {
				t.Fatalf("NextStart() = %q, %v; want %q, %v", got, overlaps, tt.want, tt.wantOverlaps)
			}
		})
	}
}

func TestSummarizeWorklogsByDay(t *testing.T) {
	got := SummarizeWorklogs([]tempo.Worklog{
		{StartDate: "2026-12-01", StartTime: "08:00:00", TimeSpentSeconds: 3 * 3600},
		{StartDate: "2026-12-02", StartTime: "09:00:00", TimeSpentSeconds: 3600},
		{StartDate: "2026-12-01", StartTime: "11:00:00", TimeSpentSeconds: 2 * 3600},
		{StartTime: "08:00:00", TimeSpentSeconds: 3600}, // no date
	})
	want := map[string]DayWorklogs{
		"2026-12-01": {Spent: 5 * 3600, Busy: [][2]int{{8 * 3600, 11 * 3600}, {11 * 3600, 13 * 3600}}},
		"2026-12-02": {Spent: 3600, Busy: [][2]int{{9 * 3600, 10 * 3600}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SummarizeWorklogs() = %+v, want %+v", got, want)
	}
}

func TestAutoFillDay_OverlapsWhenNoSlotIsFree(t *testing.T) {
	service := &JiraTempoService{}
	day := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	tickets := []jira.Ticket{
		testTicket("PROJ-1", "1001", "2026-03-20T09:00:00.000+0000", "2026-04-01T11:00:00.000+0000", ""),
	}
	// 2h logged by hand from 22:00 and 1h from 08:00: the 5h left only fit from 09:00.
	worklogs := map[string]DayWorklogs{"2026-04-01": {Spent: 3 * 3600, Busy: [][2]int{{22 * 3600, 24 * 3600}, {8 * 3600, 9 * 3600}}}}
	if result := service.autoFillDay(day, nil, worklogs, tickets, true); result.Status != "filled" || result.StartTime != "09:00:00" || result.Overlaps {
		t.Fatalf("autoFillDay() = %+v, want filled at 09:00:00 without overlap", result)
	}

	// A day already busy from 08:00 to 23:00 with 1h logged: no 7h slot is left.
	worklogs = map[string]DayWorklogs{"2026-04-01": {Spent: 3600, Busy: [][2]int{{8 * 3600, 23 * 3600}}}}
	if result := service.autoFillDay(day, nil, worklogs, tickets, true); result.Status != "filled" || result.StartTime != "08:00:00" || !result.Overlaps {
		t.Fatalf("autoFillDay() = %+v, want filled at 08:00:00 with an overlap", result)
	}
}

// One day split over three tickets, logged one call at a time as logtime does:
// each worklog starts where the previous one ends.
func TestLogWorkTimeChainsTheWorklogsOfADay(t *testing.T) {
	var mu sync.Mutex
	var stored []tempo.Worklog
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"results": stored})
		case http.MethodPost:
			var worklog tempo.Worklog
			if err := json.NewDecoder(r.Body).Decode(&worklog); err != nil {
				t.Errorf("bad worklog: %v", err)
			}
			stored = append(stored, worklog)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(worklog)
		}
	}))
	defer server.Close()

	s := &JiraTempoService{tempoClient: tempo.NewClient(server.URL, &models.Credentials{Username: "token"}), accountID: "acc"}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i, hours := range []int{3, 2, 3} {
		days, err := s.GetDayWorklogs(day, day)
		if err != nil {
			t.Fatalf("GetDayWorklogs() error = %v", err)
		}
		start, _ := days["2026-12-01"].NextStart(hours * 3600)
		if _, err := s.LogWorkTime(1000+i, day, start, hours*3600); err != nil {
			t.Fatalf("LogWorkTime() error = %v", err)
		}
	}

	var got []string
	for _, w := range stored {
		got = append(got, w.StartTime)
	}
	if want := []string{"08:00:00", "11:00:00", "13:00:00"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("start times = %v, want %v", got, want)
	}
}
