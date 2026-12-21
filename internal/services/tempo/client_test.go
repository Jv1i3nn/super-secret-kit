package tempo

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ssk/internal/models"
)

func TestGetWorklogsFollowsEveryPage(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("missing token on %s", r.URL)
		}
		switch r.URL.Query().Get("offset") {
		case "":
			if r.URL.Query().Get("from") != "2026-12-01" || r.URL.Query().Get("to") != "2026-12-15" {
				t.Errorf("unexpected first page %s", r.URL)
			}
			_, _ = fmt.Fprintf(w, `{"results":[{"startDate":"2026-12-01","timeSpentSeconds":3600}],"metadata":{"next":"%s/4/worklogs/user/acc?offset=1"}}`, server.URL)
		case "1":
			_, _ = w.Write([]byte(`{"results":[{"startDate":"2026-12-15","timeSpentSeconds":7200}],"metadata":{}}`))
		default:
			t.Errorf("unexpected page %s", r.URL)
		}
	}))
	defer server.Close()

	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	got, err := NewClient(server.URL, &models.Credentials{Username: "token"}).GetWorklogs("acc", from, from.AddDate(0, 0, 14))
	if err != nil {
		t.Fatalf("GetWorklogs() error = %v", err)
	}
	if len(got) != 2 || got[1].StartDate != "2026-12-15" || got[1].TimeSpentSeconds != 7200 {
		t.Fatalf("GetWorklogs() = %+v, want the worklogs of both pages", got)
	}
}

func TestGetWorklogsRefusesAForeignOrRepeatedNextPage(t *testing.T) {
	for name, next := range map[string]string{
		"other host": "https://evil.example/4/worklogs?offset=1",
		"same page":  "SELF",
	} {
		t.Run(name, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := strings.Replace(next, "SELF", server.URL+r.URL.String(), 1)
				_, _ = fmt.Fprintf(w, `{"results":[],"metadata":{"next":%q}}`, n)
			}))
			defer server.Close()

			day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			if _, err := NewClient(server.URL, &models.Credentials{Username: "token"}).GetWorklogs("acc", day, day); err == nil {
				t.Fatal("GetWorklogs() error = nil, want an error")
			}
		})
	}
}
