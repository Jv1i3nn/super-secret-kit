package cmd

import (
	"testing"
	"time"
)

func TestAbsencesRange(t *testing.T) {
	now := time.Date(2026, 2, 17, 15, 0, 0, 0, time.Local)

	start, end, err := absencesRange("", "", now)
	if err != nil || start.Format("2006-01-02") != "2026-02-01" || end.Format("2006-01-02") != "2026-02-28" {
		t.Fatalf("default range = %s..%s, %v; want 2026-02-01..2026-02-28", start, end, err)
	}

	if _, _, err := absencesRange("2026-03-10", "2026-03-01", now); err == nil {
		t.Fatal("expected an error when --to is before --from")
	}
	if _, _, err := absencesRange("10/03/2026", "", now); err == nil {
		t.Fatal("expected an error on a malformed date")
	}
}
