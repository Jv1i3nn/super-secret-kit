package cmd

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ssk/internal/config"
	"ssk/internal/models"
	"ssk/internal/services"
	"ssk/internal/services/cse"
)

func TestCronQuote(t *testing.T) {
	got := cronQuote("/home/John Doe/it's 100%/ssk")
	want := `'/home/John Doe/it'\''s 100\%/ssk'`
	if got != want {
		t.Fatalf("cronQuote = %s, want %s", got, want)
	}
}

func TestCSEAdventURLHTTPS(t *testing.T) {
	cfg := &config.Config{CSEAdventURL: "http://cse.example.com/com/page/1"}
	if _, err := ensureCSEAdventURL(cfg); err == nil {
		t.Fatal("http:// CSE URL accepted")
	}
	for _, pageURL := range []string{"https://cse.example.com/com/page/1", "HTTPS://cse.example.com/com/page/1"} {
		cfg.CSEAdventURL = pageURL
		if got, err := ensureCSEAdventURL(cfg); err != nil || got != pageURL {
			t.Fatalf("https URL %s: %q, %v", pageURL, got, err)
		}
	}
}

func TestAdventSeason(t *testing.T) {
	for date, want := range map[string]int{
		"2026-11-30": adventSoon,
		"2026-12-01": adventOpen,
		"2026-12-24": adventOpen,
		"2026-12-25": adventOver,
		"2027-01-05": adventOver,
	} {
		day, _ := time.Parse(time.DateOnly, date)
		if got := adventSeason(day); got != want {
			t.Errorf("adventSeason(%s) = %d, want %d", date, got, want)
		}
	}
}

func TestCSEFailureMessage(t *testing.T) {
	t.Setenv("CSE_ADVENT_URL", "")
	msg := cseFailureMessage(errors.New("session expired"))
	if !strings.Contains(msg, "session expired") || !strings.Contains(msg, " cse advent") || strings.Contains(msg, "CSE_ADVENT_URL") {
		t.Fatalf("failure message: %q", msg)
	}
	t.Setenv("CSE_ADVENT_URL", "https://cse.example.com/com/page/1")
	if msg := cseFailureMessage(errors.New("session expired")); !strings.Contains(msg, "\nCSE_ADVENT_URL='https://cse.example.com/com/page/1' '") {
		t.Fatalf("failure message without the job URL: %q", msg)
	}
}

// fakeCrontab puts crontab (and anacron if asked) alone on PATH, hides the
// real anacron, and returns the file holding the crontab.
func fakeCrontab(t *testing.T, withAnacron bool) string {
	bin := t.TempDir()
	file := filepath.Join(bin, "crontab.txt")
	script := "#!/bin/sh\nif [ \"$1\" = -l ]; then /bin/cat '" + file + "' 2>/dev/null || { echo 'no crontab for john' >&2; exit 1; }; else /bin/cat > '" + file + "'; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "crontab"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if withAnacron {
		if err := os.WriteFile(filepath.Join(bin, "anacron"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	saved := anacronPaths
	anacronPaths = nil
	t.Cleanup(func() { anacronPaths = saved })
	return file
}

func TestCSECronInstallUninstall(t *testing.T) {
	// Not ours: a job of the user running the same command, and their own
	// anacrontab in the ssk dir.
	const other = "0 12 * * * other job\n0 9 * * * ssk cse advent # mine\n"
	for _, withAnacron := range []bool{true, false} {
		file := fakeCrontab(t, withAnacron)
		sskDir := t.TempDir()
		ownTab := filepath.Join(sskDir, "anacrontab")
		for path, content := range map[string]string{file: other, ownTab: "1 5 mine true\n"} {
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		for range 2 { // the second install must not add a line
			if err := installCSECron(sskDir, "https://cse.example.com/com/page/1"); err != nil {
				t.Fatal(err)
			}
		}
		crontab, _ := os.ReadFile(file)
		lines := strings.Split(strings.TrimSpace(string(crontab)), "\n")
		if len(lines) != 3 || strings.Join(lines[:2], "\n")+"\n" != other || !strings.HasSuffix(lines[2], " "+cseCronMarker) {
			t.Fatalf("anacron=%v crontab:\n%s", withAnacron, crontab)
		}
		tab, tabErr := os.ReadFile(filepath.Join(sskDir, cseAnacrontab))
		if withAnacron {
			if !strings.HasPrefix(lines[2], "@hourly ") || tabErr != nil || !strings.Contains(string(tab), "\n1 5 cse-advent CSE_ADVENT_URL='https://cse.example.com/com/page/1' '") {
				t.Fatalf("anacron entry %q, anacrontab %q (%v)", lines[2], tab, tabErr)
			}
		} else if !strings.HasPrefix(lines[2], cseCronSchedule+" CSE_ADVENT_URL='https://cse.example.com/com/page/1' '") || tabErr == nil {
			t.Fatalf("cron entry %q, anacrontab error %v", lines[2], tabErr)
		}

		marker := filepath.Join(sskDir, cseSigninFailed)
		_ = os.WriteFile(marker, nil, 0o600)
		if removed, err := uninstallCSECron(sskDir); err != nil || !removed {
			t.Fatalf("uninstall: %v, %v", removed, err)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatal("sign-in marker not removed")
		}
		crontab, _ = os.ReadFile(file)
		if string(crontab) != other {
			t.Fatalf("crontab after uninstall:\n%s", crontab)
		}
		if _, err := os.Stat(filepath.Join(sskDir, cseAnacrontab)); err == nil {
			t.Fatal("anacrontab not removed")
		}
		if _, err := os.Stat(ownTab); err != nil {
			t.Fatalf("user anacrontab removed: %v", err)
		}
		if removed, err := uninstallCSECron(sskDir); err != nil || removed {
			t.Fatalf("second uninstall: %v, %v", removed, err)
		}
	}
}

func TestUnattendedLogin(t *testing.T) {
	marker := filepath.Join(t.TempDir(), cseSigninFailed)
	calls := 0
	login := func(err error) func() error {
		return func() error {
			if _, statErr := os.Stat(marker); statErr != nil {
				t.Fatal("password posted before the marker was written")
			}
			calls++
			return err
		}
	}
	// One automatic run: sign in, then settle the marker with the run result.
	run := func(loginErr, runErr error) error {
		err := unattendedLogin(marker, login(loginErr))
		if err == nil {
			err = runErr
		}
		settleCSEMarker(marker, true, err)
		return err
	}

	if err := run(nil, nil); err != nil || calls != 1 {
		t.Fatalf("first sign-in: err=%v calls=%d", err, calls)
	}
	failures := []struct{ login, run error }{
		{errCSENeedsCode, nil},
		{fmt.Errorf("%w: reset", cse.ErrLoginRejected), nil},
		{fmt.Errorf("failed to submit login: %w", &url.Error{Op: "Post", URL: "/com/login_check", Err: errors.New("refused form redirect")}), nil},
		{nil, errors.New("box 11 not recognized")}, // after a sign-in that worked
	}
	for _, f := range failures {
		settleCSEMarker(marker, false, nil) // a successful run
		calls = 0
		if err := run(f.login, f.run); err == nil {
			t.Fatalf("%v/%v: error dropped", f.login, f.run)
		}
		if err := run(nil, nil); err == nil || calls != 1 {
			t.Fatalf("signed in again after %v/%v: err=%v calls=%d", f.login, f.run, err, calls)
		}
	}

	// A run by hand that succeeds during a failing attempt removes the
	// marker: the attempt writes it back.
	settleCSEMarker(marker, false, nil)
	concurrent := func() error { settleCSEMarker(marker, false, nil); return errCSENeedsCode }
	err := unattendedLogin(marker, concurrent)
	settleCSEMarker(marker, true, err)
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatal("marker not written back after a failed attempt")
	}
	// A run that did not try to sign in leaves the marker alone.
	settleCSEMarker(marker, false, errors.New("network down"))
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatal("marker removed by a failed run that did not sign in")
	}
}

func TestLockCSERun(t *testing.T) {
	path := filepath.Join(t.TempDir(), cseRunLock)
	unlock, err := lockCSERun(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, lockErr := lockCSERun(path); lockErr == nil || !strings.Contains(lockErr.Error(), "in progress") {
		t.Fatal("two automatic runs at once")
	}
	unlock()
	unlock, err = lockCSERun(path)
	if err != nil {
		t.Fatalf("lock not released: %v", err)
	}
	unlock()
}

func TestCSECredentialUse(t *testing.T) {
	const a, b = "https://a.example.com", "https://b.example.com"
	tests := []struct {
		name                       string
		interactive, reset, stored bool
		boundTo                    string
		want                       int
	}{
		{"cron, same site", false, false, true, a, cseCredsUse},
		{"cron, site changed", false, false, true, b, cseCredsRefuse},
		{"cron, site never recorded", false, false, true, "", cseCredsRefuse},
		{"cron, no credentials", false, false, false, a, cseCredsRefuse},
		{"cron, reset", false, true, true, a, cseCredsRefuse},
		{"hand, same site", true, false, true, a, cseCredsUse},
		{"hand, site changed", true, false, true, b, cseCredsPrompt},
		{"hand, site never recorded", true, false, true, "", cseCredsConfirm},
		{"hand, no credentials", true, false, false, "", cseCredsPrompt},
		{"hand, reset", true, true, true, a, cseCredsPrompt},
	}
	for _, tt := range tests {
		if got := cseCredentialUse(tt.interactive, tt.reset, tt.stored, tt.boundTo, a); got != tt.want {
			t.Errorf("%s: got %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestCSEOrigin(t *testing.T) {
	if got := cseOrigin("https://CSE.Example.com/com/page/1?x=1"); got != "https://cse.example.com" {
		t.Fatalf("origin: %q", got)
	}
	if cseOrigin("https://cse.example.com:8443/") == cseOrigin("https://cse.example.com/") {
		t.Fatal("port ignored")
	}
}

// fakeCreds is an in-memory credential store whose Update can fail for one service.
type fakeCreds struct {
	services.CredentialsService
	data    map[string]string
	failFor string
}

func (f *fakeCreds) Update(service, username string, _ *string) error {
	if service == f.failFor {
		return errors.New("disk full")
	}
	f.data[service] = username
	return nil
}

func (f *fakeCreds) Delete(service string) error {
	delete(f.data, service)
	return nil
}

func TestSaveCSECredentials(t *testing.T) {
	const a, b = "https://a.example.com", "https://b.example.com"
	creds := &models.Credentials{Username: "john.doe", Password: "secret"}

	store := &fakeCreds{data: map[string]string{models.ServiceCSE: "old", models.ServiceCSEOrigin: a}}
	if err := saveCSECredentials(store, creds, true, b); err != nil || store.data[models.ServiceCSE] != "john.doe" || store.data[models.ServiceCSEOrigin] != b {
		t.Fatalf("saved %v (%v)", store.data, err)
	}

	// Saving the new credentials fails: the old site must not keep them, nor
	// be left bound to anything automatic runs would sign in to.
	store = &fakeCreds{data: map[string]string{models.ServiceCSE: "old", models.ServiceCSEOrigin: a}, failFor: models.ServiceCSE}
	if err := saveCSECredentials(store, creds, true, b); err == nil {
		t.Fatal("error dropped")
	}
	if _, ok := store.data[models.ServiceCSEOrigin]; ok {
		t.Fatalf("site kept after a failed save: %v", store.data)
	}
}
