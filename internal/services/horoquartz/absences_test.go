package horoquartz

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

// Shape of a real /v1/self/events answer, with fictitious ids.
//
//nolint:misspell // NEUTRALISED is the Horoquartz API value
const eventsBody = `{"status":"SUCCESS","content":{"persons":[{"name":"DOE John","resource":"12345","events":{
"abs":[
 {"period":{"sd":"2026-07-14"},"data":"reason_ZZ.JF"},
 {"period":{"sd":"2026-07-16","su":"A"},"data":"reason_01.TWHW"},
 {"period":{"sd":"2026-07-23"},"data":"reason_01.CP"},
 {"period":{"sd":"2026-07-30","ed":"2026-08-04","su":"A","eu":"M"},"data":"reason_01.CP"}
],
"req":[
 {"period":{"sd":"2026-07-23"},"data":"reason_01.CP","status":"ACCEPTED"},
 {"period":{"sd":"2026-07-24","su":"M"},"data":"reason_01.RTT","status":"PENDING"},
 {"period":{"sd":"2026-07-27","su":"D"},"data":"reason_01.RJTR","status":"NEUTRALISED"},
 {"period":{"sd":"2026-07-28","su":"D"},"data":"reason_01.RJTR","status":"CANCEL_ACCEPTED"}
]}}],
"datas":{"reason_01.CP":{"title":"Congé payé"},"reason_01.RTT":{"title":"RTT salarié"}}}}`

func TestGetAbsences(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/hq-web/api/v1/self/events" || q.Get("rollNumber") != "12345" || q.Get("start") != "2026-07-01" || q.Get("end") != "2026-07-31" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = w.Write([]byte(eventsBody))
	}))
	t.Cleanup(server.Close)

	s := &Service{client: NewClient(server.URL, &Session{RoleID: "12345/0002", RollNumber: "12345"})}
	got, err := s.GetAbsences(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("GetAbsences() error = %v", err)
	}

	// Holiday, telework, dead requests and days outside the range are left out;
	// the CP recorded twice (request + absence) appears once; the weekend is skipped.
	want := []Absence{
		{Date: "2026-07-23", Unit: "D", Reason: "01.CP", Title: "Congé payé", Status: "ACCEPTED"},
		{Date: "2026-07-24", Unit: "M", Reason: "01.RTT", Title: "RTT salarié", Status: "PENDING"},
		{Date: "2026-07-30", Unit: "A", Reason: "01.CP", Title: "Congé payé", Status: "ACCEPTED"},
		{Date: "2026-07-31", Unit: "D", Reason: "01.CP", Title: "Congé payé", Status: "ACCEPTED"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("GetAbsences() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestGetEventsInvalidToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"FAILED","messages":[{"type":"HQInvalidTokenException"}]}`))
	}))
	t.Cleanup(server.Close)

	client := NewClient(server.URL, &Session{RoleID: "12345/0002", RollNumber: "12345"})
	if _, err := client.GetEvents(time.Now(), time.Now()); err != ErrInvalidToken {
		t.Fatalf("GetEvents() error = %v, want ErrInvalidToken", err)
	}
}

func TestExpandPeriodLastDayUnit(t *testing.T) {
	start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC)
	got := expandPeriod(eventPeriod{StartDate: "2026-07-30", EndDate: "2026-08-04", StartUnit: "A", EndUnit: "M"}, start, end)
	want := []Absence{{Date: "2026-08-03", Unit: "D"}, {Date: "2026-08-04", Unit: "M"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expandPeriod() = %+v, want %+v", got, want)
	}
}
