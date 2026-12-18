package horoquartz

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

const dateLayout = "2006-01-02"

// leaveReasons are the Horoquartz reasons that mean a day off.
var leaveReasons = map[string]bool{
	"01.CP":   true, // paid leave
	"01.RTT":  true, // RTT taken by the employee
	"01.RTTE": true, // RTT set by the employer
	"01.REC":  true, // recovery day
	"01.RJTR": true, // recovery for days worked on rest days
}

// liveStatuses are the request statuses where the leave still stands: accepted,
// waiting for approval, or with a cancellation not accepted (yet). Refused,
// cancelled, neutralized, draft and temporary requests are left out.
var liveStatuses = map[string]bool{
	"ACCEPTED":           true,
	"ACCEPTED_IN_SELF":   true,
	"REQUESTED":          true,
	"TO_CONFIRM":         true,
	"PENDING":            true,
	"IN_PROGRESS":        true,
	"WAITING":            true,
	"CANCEL_PENDING":     true,
	"CANCEL_IN_PROGRESS": true,
	"CANCEL_REFUSED":     true,
}

// Absence is one day (or half-day) of leave found in Horoquartz.
type Absence struct {
	Date   string `json:"date"`   // YYYY-MM-DD
	Unit   string `json:"unit"`   // D (full day), M (morning), A (afternoon)
	Reason string `json:"reason"` // e.g. 01.CP, 01.RTT
	Title  string `json:"title"`  // e.g. Congé payé
	Status string `json:"status"` // ACCEPTED, or the request status while it is not accepted
}

type eventPeriod struct {
	StartDate string `json:"sd"`
	EndDate   string `json:"ed"`
	StartUnit string `json:"su"`
	EndUnit   string `json:"eu"`
}

type event struct {
	Period eventPeriod `json:"period"`
	Data   string      `json:"data"`
	Status string      `json:"status"`
}

// EventsResponse is the body of GET /hq-web/api/v1/self/events (the planning view).
// "abs" holds recorded absences, "req" the requests with their workflow status.
type EventsResponse struct {
	Status  string `json:"status"`
	Content struct {
		Persons []struct {
			Events struct {
				Abs []event `json:"abs"`
				Req []event `json:"req"`
			} `json:"events"`
		} `json:"persons"`
		Datas map[string]struct {
			Title string `json:"title"`
		} `json:"datas"`
	} `json:"content"`
}

// GetEvents fetches the planning events of the logged-in employee between start and end.
func (c *Client) GetEvents(start, end time.Time) (*EventsResponse, error) {
	resp, err := c.Get("/hq-web/api/v1/self/events", map[string]string{
		"roleId":     c.session.RoleID,
		"rollNumber": c.session.RollNumber,
		"start":      start.Format(dateLayout),
		"end":        end.Format(dateLayout),
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read events response: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || strings.Contains(string(body), "HQInvalidTokenException") || strings.Contains(string(body), "Invalid token") {
		return nil, ErrInvalidToken
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get events (status %d): %s", resp.StatusCode, string(body))
	}

	var events EventsResponse
	if err := json.Unmarshal(body, &events); err != nil {
		return nil, fmt.Errorf("failed to decode events response: %w", err)
	}
	if events.Status != "SUCCESS" {
		return nil, fmt.Errorf("failed to get events: %s", string(body))
	}
	return &events, nil
}

// GetAbsences returns the leave days between start and end, one entry per weekday.
// Unknown lists the reasons met in the period that are neither leave nor telework
// nor public holidays, so the caller can show what was left out.
func (s *Service) GetAbsences(start, end time.Time) (absences []Absence, unknown []string, err error) {
	if s.client == nil {
		return nil, nil, fmt.Errorf("not authenticated")
	}

	events, err := s.client.GetEvents(start, end)
	if IsInvalidTokenErr(err) {
		fmt.Println("⚠️  Jeton Horoquartz expiré ou invalide, ré-authentification automatique...")
		if reauthErr := s.EnsureAuthenticated(true); reauthErr != nil {
			return nil, nil, fmt.Errorf("re-authentication failed: %w", reauthErr)
		}
		events, err = s.client.GetEvents(start, end)
	}
	if err != nil {
		return nil, nil, err
	}
	absences, unknown = absencesFromEvents(events, start, end)
	return absences, unknown, nil
}

func absencesFromEvents(events *EventsResponse, start, end time.Time) ([]Absence, []string) {
	type key struct{ date, reason string }
	byDay := map[key]*Absence{}
	unknownSet := map[string]bool{}

	add := func(e event, status string) {
		reason := strings.TrimPrefix(e.Data, "reason_")
		if !leaveReasons[reason] {
			if reason != "" && !strings.HasPrefix(reason, "01.TW") && !strings.HasSuffix(reason, ".JF") {
				unknownSet[fmt.Sprintf("%s (%s)", reason, events.Content.Datas[e.Data].Title)] = true
			}
			return
		}
		if !liveStatuses[status] {
			return
		}
		for _, day := range expandPeriod(e.Period, start, end) {
			k := key{day.Date, reason}
			if prev, ok := byDay[k]; ok {
				// The same leave is listed as a request and as an absence, or two
				// half-days of the same reason fall on one date.
				if prev.Unit != day.Unit {
					prev.Unit = "D"
				}
				continue
			}
			day.Reason = reason
			day.Title = events.Content.Datas[e.Data].Title
			day.Status = status
			byDay[k] = &day
		}
	}

	for _, person := range events.Content.Persons {
		// Requests first: they carry the status; recorded absences are accepted ones.
		for _, e := range person.Events.Req {
			add(e, e.Status)
		}
		for _, e := range person.Events.Abs {
			add(e, "ACCEPTED")
		}
	}

	absences := make([]Absence, 0, len(byDay))
	for _, a := range byDay {
		absences = append(absences, *a)
	}
	sort.Slice(absences, func(i, j int) bool {
		if absences[i].Date != absences[j].Date {
			return absences[i].Date < absences[j].Date
		}
		return absences[i].Reason < absences[j].Reason
	})

	unknown := make([]string, 0, len(unknownSet))
	for r := range unknownSet {
		unknown = append(unknown, r)
	}
	sort.Strings(unknown)
	return absences, unknown
}

// expandPeriod turns a period into one Absence per weekday inside [start, end].
// su and eu are the period bounds, as when a request is created: su "A" starts
// at noon, eu "M" ends at noon. A single day is a half-day only when both say so.
func expandPeriod(p eventPeriod, start, end time.Time) []Absence {
	first, err := time.Parse(dateLayout, p.StartDate)
	if err != nil {
		return nil
	}
	last := first
	if p.EndDate != "" {
		if last, err = time.Parse(dateLayout, p.EndDate); err != nil {
			return nil
		}
	}

	var days []Absence
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		if d.Before(start) || d.After(end) || d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			continue
		}
		days = append(days, Absence{Date: d.Format(dateLayout), Unit: dayUnit(p, d.Equal(first), d.Equal(last))})
	}
	return days
}

func dayUnit(p eventPeriod, isFirst, isLast bool) string {
	switch {
	case isFirst && isLast:
		// A single day: su alone ("A" for an afternoon), or su = eu.
		if (p.StartUnit == "M" || p.StartUnit == "A") && (p.EndUnit == "" || p.EndUnit == p.StartUnit) {
			return p.StartUnit
		}
	case isFirst:
		if p.StartUnit == "A" {
			return "A"
		}
	case isLast:
		if p.EndUnit == "M" {
			return "M"
		}
	}
	return "D"
}
