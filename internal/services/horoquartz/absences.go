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

// deadStatuses are the request statuses where the leave no longer stands: refused,
// cancelled, neutralized, draft or temporary. Any other status (accepted, waiting
// for approval, cancellation not accepted, or a status not known here) keeps the
// leave, shown with its status so a pending or unknown one can be checked.
var deadStatuses = map[string]bool{
	"REFUSED":         true,
	"CANCELLED":       true,
	"CANCEL_ACCEPTED": true,
	"NEUTRALISED":     true, //nolint:misspell // Horoquartz API value
	"DRAFT":           true,
	"TEMPORARY":       true,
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
	if events.Status != "SUCCESS" && events.Status != "INFO" {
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
	// Requests and absences are matched per half-day, so a refused morning does not
	// hide an afternoon recorded on its own, and each half keeps its own status.
	type key struct{ date, reason, half string }
	halves := map[key]*Absence{}
	cancelled := map[key]bool{}
	unknownSet := map[string]bool{}
	// Past holidays come from the JF events of Horoquartz, which follow the employer
	// (e.g. a worked Whit Monday); upcoming ones are not listed yet, so they are computed.
	holidays := map[string]bool{}
	today := now().Format(dateLayout)
	for day := range frenchHolidays(start.Year(), end.Year()) {
		if day >= today {
			holidays[day] = true
		}
	}
	for _, person := range events.Content.Persons {
		for _, e := range person.Events.Abs {
			if strings.HasSuffix(e.Data, ".JF") {
				holidays[e.Period.StartDate] = true
			}
		}
	}

	add := func(e event, status string, fromRequest bool) {
		reason := strings.TrimPrefix(e.Data, "reason_")
		if reason == "" || strings.HasPrefix(reason, "01.TW") || strings.HasSuffix(reason, ".JF") {
			return
		}
		live := !deadStatuses[status]
		for _, day := range expandPeriod(e.Period, start, end, holidays) {
			for _, half := range halvesOf(day.Unit) {
				k := key{day.Date, reason, half}
				switch {
				case !leaveReasons[reason]:
					if live {
						unknownSet[fmt.Sprintf("%s (%s)", reason, events.Content.Datas[e.Data].Title)] = true
					}
				case !live:
					// A refused or cancelled request also hides the absence it had recorded.
					cancelled[k] = true
				case halves[k] != nil:
					// The same leave is listed as a request and as an absence.
				case !fromRequest && cancelled[k]:
				default:
					halves[k] = &Absence{
						Date:   day.Date,
						Unit:   half,
						Reason: reason,
						Title:  events.Content.Datas[e.Data].Title,
						Status: status,
					}
				}
			}
		}
	}

	for _, person := range events.Content.Persons {
		// Requests first: they carry the status; recorded absences are accepted ones.
		for _, e := range person.Events.Req {
			add(e, e.Status, true)
		}
		for _, e := range person.Events.Abs {
			add(e, "ACCEPTED", false)
		}
	}

	// Morning first, then merge the two halves of one reason into a day.
	sorted := make([]*Absence, 0, len(halves))
	for _, a := range halves {
		sorted = append(sorted, a)
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Date != sorted[j].Date {
			return sorted[i].Date < sorted[j].Date
		}
		if sorted[i].Reason != sorted[j].Reason {
			return sorted[i].Reason < sorted[j].Reason
		}
		return sorted[i].Unit > sorted[j].Unit // "M" before "A"
	})
	absences := make([]Absence, 0, len(sorted))
	for _, a := range sorted {
		last := len(absences) - 1
		if last < 0 || absences[last].Date != a.Date || absences[last].Reason != a.Reason {
			absences = append(absences, *a)
			continue
		}
		absences[last].Unit = "D"
		if isAccepted(absences[last].Status) {
			// A pending half keeps the merged day pending.
			absences[last].Status = a.Status
		}
	}

	unknown := make([]string, 0, len(unknownSet))
	for r := range unknownSet {
		unknown = append(unknown, r)
	}
	sort.Strings(unknown)
	return absences, unknown
}

// halvesOf splits a day unit (D, M or A) into its half-days.
func halvesOf(unit string) []string {
	if unit == "M" || unit == "A" {
		return []string{unit}
	}
	return []string{"M", "A"}
}

func isAccepted(status string) bool {
	return status == "ACCEPTED" || status == "ACCEPTED_IN_SELF"
}

// expandPeriod turns a period into one Absence per working day inside [start, end]:
// weekends and holidays (YYYY-MM-DD) are skipped, as Horoquartz does not charge them.
func expandPeriod(p eventPeriod, start, end time.Time, holidays map[string]bool) []Absence {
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
		date := d.Format(dateLayout)
		if d.Before(start) || d.After(end) || d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || holidays[date] {
			continue
		}
		days = append(days, Absence{Date: date, Unit: dayUnit(p, d.Equal(first), d.Equal(last))})
	}
	return days
}

// dayUnit reads su and eu as period bounds, as the request command writes them:
// su "A" starts at noon, eu "M" ends at noon. A single day recorded with su only
// (e.g. an afternoon) keeps su.
func dayUnit(p eventPeriod, isFirst, isLast bool) string {
	if isFirst && isLast && p.EndUnit == "" && (p.StartUnit == "M" || p.StartUnit == "A") {
		return p.StartUnit
	}
	startsAtNoon := isFirst && p.StartUnit == "A"
	endsAtNoon := isLast && p.EndUnit == "M"
	switch {
	case startsAtNoon && endsAtNoon:
		return "D" // noon to noon on one day: not a valid request, count the day
	case startsAtNoon:
		return "A"
	case endsAtNoon:
		return "M"
	}
	return "D"
}

// now is replaced in tests.
var now = time.Now

// frenchHolidays returns the French public holidays (YYYY-MM-DD) of the given years.
// Horoquartz only lists holidays as events once they are past, so they are computed.
func frenchHolidays(fromYear, toYear int) map[string]bool {
	holidays := map[string]bool{}
	for y := fromYear; y <= toYear; y++ {
		easter := easterSunday(y)
		for _, d := range []time.Time{
			time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC),
			easter.AddDate(0, 0, 1), // Easter Monday
			time.Date(y, 5, 1, 0, 0, 0, 0, time.UTC),
			time.Date(y, 5, 8, 0, 0, 0, 0, time.UTC),
			easter.AddDate(0, 0, 39), // Ascension
			easter.AddDate(0, 0, 50), // Whit Monday
			time.Date(y, 7, 14, 0, 0, 0, 0, time.UTC),
			time.Date(y, 8, 15, 0, 0, 0, 0, time.UTC),
			time.Date(y, 11, 1, 0, 0, 0, 0, time.UTC),
			time.Date(y, 11, 11, 0, 0, 0, 0, time.UTC),
			time.Date(y, 12, 25, 0, 0, 0, 0, time.UTC),
		} {
			holidays[d.Format(dateLayout)] = true
		}
	}
	return holidays
}

// easterSunday uses the anonymous Gregorian algorithm (Meeus/Jones/Butcher).
func easterSunday(y int) time.Time {
	a, b, c := y%19, y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}
