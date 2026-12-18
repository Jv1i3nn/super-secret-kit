package horoquartz

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

const dateLayout = "2006-01-02"

// Absence is one day (or half-day) of leave found in Horoquartz.
type Absence struct {
	Date   string `json:"date"`   // YYYY-MM-DD
	Unit   string `json:"unit"`   // D (full day), M (morning), A (afternoon)
	Reason string `json:"reason"` // e.g. 01.CP, 01.RTT
	Title  string `json:"title"`  // e.g. Congé payé
	Status string `json:"status"` // ACCEPTED, or the pending request status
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

	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "HQInvalidTokenException") || strings.Contains(string(body), "Invalid token") {
		return nil, ErrInvalidToken
	}

	var events EventsResponse
	if err := json.Unmarshal(body, &events); err != nil {
		return nil, fmt.Errorf("failed to decode events response: %w", err)
	}
	if events.Status != "SUCCESS" {
		return nil, fmt.Errorf("failed to get events (status %d): %s", resp.StatusCode, string(body))
	}
	return &events, nil
}

// GetAbsences returns the leave days (CP, RTT, recovery...) between start and end,
// one entry per weekday. Telework and public holidays are not leave and are left out.
func (s *Service) GetAbsences(start, end time.Time) ([]Absence, error) {
	if s.client == nil {
		return nil, fmt.Errorf("not authenticated")
	}

	events, err := s.client.GetEvents(start, end)
	if IsInvalidTokenErr(err) {
		fmt.Println("⚠️  Jeton Horoquartz expiré ou invalide, ré-authentification automatique...")
		if reauthErr := s.EnsureAuthenticated(true); reauthErr != nil {
			return nil, fmt.Errorf("re-authentication failed: %w", reauthErr)
		}
		events, err = s.client.GetEvents(start, end)
	}
	if err != nil {
		return nil, err
	}
	return absencesFromEvents(events, start, end), nil
}

func absencesFromEvents(events *EventsResponse, start, end time.Time) []Absence {
	type key struct{ date, reason string }
	seen := map[key]bool{}
	var absences []Absence

	add := func(e event, status string) {
		reason := strings.TrimPrefix(e.Data, "reason_")
		if !isLeave(reason) || !isLiveStatus(status) {
			return
		}
		for _, day := range expandPeriod(e.Period, start, end) {
			k := key{day.Date, reason}
			if seen[k] {
				continue
			}
			seen[k] = true
			day.Reason = reason
			day.Title = events.Content.Datas[e.Data].Title
			day.Status = status
			absences = append(absences, day)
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

	sort.Slice(absences, func(i, j int) bool {
		if absences[i].Date != absences[j].Date {
			return absences[i].Date < absences[j].Date
		}
		return absences[i].Reason < absences[j].Reason
	})
	return absences
}

// isLeave keeps absence reasons; telework (01.TW*) and public holidays (*.JF) are not leave.
func isLeave(reason string) bool {
	return reason != "" && !strings.HasPrefix(reason, "01.TW") && !strings.HasSuffix(reason, ".JF")
}

// isLiveStatus drops refused, cancelled and neutralized requests.
func isLiveStatus(status string) bool {
	return !strings.HasPrefix(status, "CANCEL") && status != "REFUSED" && status != "NEUTRALISED" //nolint:misspell // Horoquartz API value
}

// expandPeriod turns a period into one Absence per weekday inside [start, end].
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
		unit := "D"
		if d.Equal(first) && p.StartUnit != "" {
			unit = p.StartUnit
		} else if d.Equal(last) && p.EndUnit != "" {
			unit = p.EndUnit
		}
		days = append(days, Absence{Date: d.Format(dateLayout), Unit: unit})
	}
	return days
}
