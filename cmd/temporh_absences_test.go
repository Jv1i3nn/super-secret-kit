package cmd

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"ssk/internal/services/horoquartz"
)

func TestAbsencesRange(t *testing.T) {
	now := time.Date(2026, 2, 17, 15, 0, 0, 0, time.Local)

	start, end, err := absencesRange("", "", now)
	if err != nil || start.Format("2006-01-02") != "2026-02-01" || end.Format("2006-01-02") != "2026-02-28" {
		t.Fatalf("default range = %s..%s, %v; want 2026-02-01..2026-02-28", start, end, err)
	}

	start, end, err = absencesRange("2027-01-05", "", now)
	if err != nil || start.Format("2006-01-02") != "2027-01-05" || end.Format("2006-01-02") != "2027-01-31" {
		t.Fatalf("--from only = %s..%s, %v; want 2027-01-05..2027-01-31", start, end, err)
	}

	if _, _, err := absencesRange("2026-03-10", "2026-03-01", now); err == nil {
		t.Fatal("expected an error when --to is before --from")
	}
	if _, _, err := absencesRange("10/03/2026", "", now); err == nil {
		t.Fatal("expected an error on a malformed date")
	}
}

func TestWriteAbsences(t *testing.T) {
	start := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC)

	var empty bytes.Buffer
	if err := writeAbsences(&empty, "json", nil, start, end); err != nil || strings.TrimSpace(empty.String()) != "[]" {
		t.Fatalf("empty JSON = %q, %v; want []", empty.String(), err)
	}

	absences := []horoquartz.Absence{{Date: "2026-07-24", Unit: "M", Reason: "01.RTT", Title: "RTT salarié", Status: "PENDING"}}
	var js bytes.Buffer
	if err := writeAbsences(&js, "json", absences, start, end); err != nil {
		t.Fatalf("writeAbsences(json) error = %v", err)
	}
	var decoded []horoquartz.Absence
	if err := json.Unmarshal(js.Bytes(), &decoded); err != nil || !reflect.DeepEqual(decoded, absences) {
		t.Fatalf("JSON output %q does not decode to the absences: %v", js.String(), err)
	}

	var table bytes.Buffer
	if err := writeAbsences(&table, "table", absences, start, end); err != nil {
		t.Fatalf("writeAbsences(table) error = %v", err)
	}
	if !strings.Contains(table.String(), "ven. 24/07 matin") {
		t.Fatalf("table output = %q, want a French weekday and unit", table.String())
	}
}
