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
 {"period":{"sd":"2026-07-17"},"data":"reason_01.FORM"},
 {"period":{"sd":"2026-07-23"},"data":"reason_01.CP"},
 {"period":{"sd":"2026-07-30","ed":"2026-08-04","su":"A","eu":"M"},"data":"reason_01.CP"}
],
"req":[
 {"period":{"sd":"2026-07-23"},"data":"reason_01.CP","status":"ACCEPTED"},
 {"period":{"sd":"2026-07-24","su":"M","eu":"M"},"data":"reason_01.RTT","status":"PENDING"},
 {"period":{"sd":"2026-07-27","su":"D"},"data":"reason_01.RJTR","status":"NEUTRALISED"},
 {"period":{"sd":"2026-07-28","su":"D"},"data":"reason_01.RJTR","status":"CANCEL_ACCEPTED"},
 {"period":{"sd":"2026-07-29","su":"D"},"data":"reason_01.RJTR","status":"REFUSED"}
]}}],
"datas":{"reason_01.CP":{"title":"Congé payé"},"reason_01.RTT":{"title":"RTT salarié"},"reason_01.FORM":{"title":"Formation"}}}}`

var (
	july1  = time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	july31 = time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC)
)

func newEventsServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/hq-web/api/v1/self/events" || q.Get("rollNumber") != "12345" || q.Get("start") != "2026-07-01" || q.Get("end") != "2026-07-31" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func newTestService(url string) *Service {
	return &Service{client: NewClient(url, &Session{RoleID: "12345/0002", RollNumber: "12345"})}
}

func TestGetAbsences(t *testing.T) {
	server := newEventsServer(t, http.StatusOK, eventsBody)

	got, unknown, err := newTestService(server.URL).GetAbsences(july1, july31)
	if err != nil {
		t.Fatalf("GetAbsences() error = %v", err)
	}

	// Holiday, telework, dead requests and days outside the range are left out;
	// the CP listed as request and absence appears once; the weekend is skipped.
	want := []Absence{
		{Date: "2026-07-23", Unit: "D", Reason: "01.CP", Title: "Congé payé", Status: "ACCEPTED"},
		{Date: "2026-07-24", Unit: "M", Reason: "01.RTT", Title: "RTT salarié", Status: "PENDING"},
		{Date: "2026-07-30", Unit: "A", Reason: "01.CP", Title: "Congé payé", Status: "ACCEPTED"},
		{Date: "2026-07-31", Unit: "D", Reason: "01.CP", Title: "Congé payé", Status: "ACCEPTED"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("GetAbsences() =\n%+v\nwant\n%+v", got, want)
	}
	if !reflect.DeepEqual(unknown, []string{"01.FORM (Formation)"}) {
		t.Fatalf("GetAbsences() unknown = %v, want [01.FORM (Formation)]", unknown)
	}
}

func TestGetAbsencesTwoHalfDaysMakeAFullDay(t *testing.T) {
	server := newEventsServer(t, http.StatusOK, `{"status":"SUCCESS","content":{"persons":[{"events":{"req":[
 {"period":{"sd":"2026-07-23","su":"M","eu":"M"},"data":"reason_01.CP","status":"ACCEPTED"},
 {"period":{"sd":"2026-07-23","su":"A","eu":"A"},"data":"reason_01.CP","status":"ACCEPTED"}
]}}]}}`)

	got, _, err := newTestService(server.URL).GetAbsences(july1, july31)
	if err != nil {
		t.Fatalf("GetAbsences() error = %v", err)
	}
	if len(got) != 1 || got[0].Unit != "D" {
		t.Fatalf("GetAbsences() = %+v, want one full day", got)
	}
}

func TestGetEventsErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		token  bool
	}{
		"invalid token":   {http.StatusOK, `{"status":"FAILED","messages":[{"type":"HQInvalidTokenException"}]}`, true},
		"unauthorized":    {http.StatusUnauthorized, `<html>login</html>`, true},
		"server error":    {http.StatusBadGateway, `<html>bad gateway</html>`, false},
		"failed response": {http.StatusOK, `{"status":"FAILED","messages":[{"reason":"boom"}]}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			server := newEventsServer(t, tc.status, tc.body)
			_, err := newTestService(server.URL).client.GetEvents(july1, july31)
			if err == nil || (err == ErrInvalidToken) != tc.token {
				t.Fatalf("GetEvents() error = %v, want invalid token: %v", err, tc.token)
			}
		})
	}
}

func TestExpandPeriodUnits(t *testing.T) {
	for name, tc := range map[string]struct {
		period eventPeriod
		want   []Absence
	}{
		"single morning":            {eventPeriod{StartDate: "2026-08-03", StartUnit: "M", EndUnit: "M"}, []Absence{{Date: "2026-08-03", Unit: "M"}}},
		"single afternoon, su only": {eventPeriod{StartDate: "2026-08-03", StartUnit: "A"}, []Absence{{Date: "2026-08-03", Unit: "A"}}},
		"single morning, su only":   {eventPeriod{StartDate: "2026-08-03", StartUnit: "M"}, []Absence{{Date: "2026-08-03", Unit: "M"}}},
		"single day morning to end": {eventPeriod{StartDate: "2026-08-03", EndDate: "2026-08-03", StartUnit: "M", EndUnit: "A"}, []Absence{{Date: "2026-08-03", Unit: "D"}}},
		"single day ending at noon": {eventPeriod{StartDate: "2026-08-03", StartUnit: "D", EndUnit: "M"}, []Absence{{Date: "2026-08-03", Unit: "M"}}},
		"single day from noon":      {eventPeriod{StartDate: "2026-08-03", StartUnit: "A", EndUnit: "D"}, []Absence{{Date: "2026-08-03", Unit: "A"}}},
		"period morning to evening": {
			eventPeriod{StartDate: "2026-08-03", EndDate: "2026-08-05", StartUnit: "M", EndUnit: "A"},
			[]Absence{{Date: "2026-08-03", Unit: "D"}, {Date: "2026-08-04", Unit: "D"}, {Date: "2026-08-05", Unit: "D"}},
		},
		"period noon to noon": {
			eventPeriod{StartDate: "2026-08-03", EndDate: "2026-08-05", StartUnit: "A", EndUnit: "M"},
			[]Absence{{Date: "2026-08-03", Unit: "A"}, {Date: "2026-08-04", Unit: "D"}, {Date: "2026-08-05", Unit: "M"}},
		},
		"period clipped by range": {
			eventPeriod{StartDate: "2026-07-30", EndDate: "2026-08-04", StartUnit: "A", EndUnit: "M"},
			[]Absence{{Date: "2026-08-03", Unit: "D"}, {Date: "2026-08-04", Unit: "M"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := expandPeriod(tc.period, time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC), nil)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("expandPeriod() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestGetAbsencesSkipsHolidaysAndCancelledLeave(t *testing.T) {
	server := newEventsServer(t, http.StatusOK, `{"status":"INFO","content":{"persons":[{"events":{
"abs":[
 {"period":{"sd":"2026-07-14"},"data":"reason_ZZ.JF"},
 {"period":{"sd":"2026-07-13","ed":"2026-07-15"},"data":"reason_01.CP"},
 {"period":{"sd":"2026-07-20"},"data":"reason_01.RTT"}
],
"req":[
 {"period":{"sd":"2026-07-13","su":"D","ed":"2026-07-15","eu":"D"},"data":"reason_01.CP","status":"ACCEPTED"},
 {"period":{"sd":"2026-07-20","su":"D"},"data":"reason_01.RTT","status":"CANCEL_ACCEPTED"}
]}}]}}`)

	got, _, err := newTestService(server.URL).GetAbsences(july1, july31)
	if err != nil {
		t.Fatalf("GetAbsences() error = %v", err)
	}
	var dates []string
	for _, a := range got {
		dates = append(dates, a.Date)
	}
	// 14/07 is a holiday inside the CP period; the RTT of 20/07 was cancelled.
	if want := []string{"2026-07-13", "2026-07-15"}; !reflect.DeepEqual(dates, want) {
		t.Fatalf("GetAbsences() dates = %v, want %v", dates, want)
	}
}

func TestGetAbsencesMatchesHalfDays(t *testing.T) {
	server := newEventsServer(t, http.StatusOK, `{"status":"SUCCESS","content":{"persons":[{"events":{
"abs":[
 {"period":{"sd":"2026-07-06","su":"A"},"data":"reason_01.CP"},
 {"period":{"sd":"2026-07-07","su":"M"},"data":"reason_01.CP"}
],
"req":[
 {"period":{"sd":"2026-07-06","su":"M"},"data":"reason_01.CP","status":"REFUSED"},
 {"period":{"sd":"2026-07-07","su":"M"},"data":"reason_01.CP","status":"ACCEPTED"},
 {"period":{"sd":"2026-07-07","su":"A"},"data":"reason_01.CP","status":"REQUESTED"}
]}}]}}`)

	got, _, err := newTestService(server.URL).GetAbsences(july1, july31)
	if err != nil {
		t.Fatalf("GetAbsences() error = %v", err)
	}
	var summary []string
	for _, a := range got {
		summary = append(summary, a.Date+" "+a.Unit+" "+a.Status)
	}
	// 06/07: the refused morning does not hide the afternoon recorded on its own.
	// 07/07: an accepted morning and a pending afternoon make a pending day.
	if want := []string{"2026-07-06 A ACCEPTED", "2026-07-07 D REQUESTED"}; !reflect.DeepEqual(summary, want) {
		t.Fatalf("GetAbsences() = %v, want %v", summary, want)
	}
}

func TestGetAbsencesKeepsUnknownStatuses(t *testing.T) {
	server := newEventsServer(t, http.StatusOK, `{"status":"SUCCESS","content":{"persons":[{"events":{
"abs":[{"period":{"sd":"2026-07-06"},"data":"reason_01.CP"}],
"req":[{"period":{"sd":"2026-07-06","su":"D"},"data":"reason_01.CP","status":"NEW_STATUS"}]}}]}}`)

	got, _, err := newTestService(server.URL).GetAbsences(july1, july31)
	if err != nil {
		t.Fatalf("GetAbsences() error = %v", err)
	}
	// An unknown status keeps the leave and shows the status, instead of hiding the day.
	if len(got) != 1 || got[0].Date != "2026-07-06" || got[0].Unit != "D" || got[0].Status != "NEW_STATUS" {
		t.Fatalf("GetAbsences() = %+v, want 2026-07-06 D NEW_STATUS", got)
	}
}

func TestGetAbsencesPastHolidaysFollowHoroquartz(t *testing.T) {
	server := newEventsServer(t, http.StatusOK, `{"status":"SUCCESS","content":{"persons":[{"events":{
"abs":[{"period":{"sd":"2026-07-13","ed":"2026-07-17"},"data":"reason_01.CP"}]}}]}}`)
	service := newTestService(server.URL)
	defer func() { now = time.Now }()

	count := func() int {
		got, _, err := service.GetAbsences(july1, july31)
		if err != nil {
			t.Fatalf("GetAbsences() error = %v", err)
		}
		return len(got)
	}
	// Before 14/07, Horoquartz does not list it yet: the computed holiday is skipped.
	now = func() time.Time { return time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC) }
	if n := count(); n != 4 {
		t.Fatalf("upcoming week with 14/07 = %d days, want 4", n)
	}
	// Once past, only a JF event makes it a holiday (none here, e.g. a worked day).
	now = func() time.Time { return time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC) }
	if n := count(); n != 5 {
		t.Fatalf("past week without a JF event = %d days, want 5", n)
	}
}

func TestExpandPeriodSkipsComputedHolidays(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	got := expandPeriod(eventPeriod{StartDate: "2026-12-21", EndDate: "2026-12-31", StartUnit: "D", EndUnit: "D"}, start, end, frenchHolidays(2026, 2026))
	if len(got) != 8 {
		t.Fatalf("CP from 21/12 to 31/12 = %d days, want 8 (Christmas is a holiday)", len(got))
	}
}

func TestFrenchHolidays(t *testing.T) {
	h := frenchHolidays(2026, 2027)
	for _, d := range []string{"2026-04-06", "2026-05-14", "2026-05-25", "2026-12-25", "2027-03-29", "2027-05-06", "2027-05-17"} {
		if !h[d] {
			t.Errorf("%s should be a holiday", d)
		}
	}
	if len(h) != 22 {
		t.Errorf("got %d holidays over two years, want 22", len(h))
	}
}
