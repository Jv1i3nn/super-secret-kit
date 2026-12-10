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

	if err := unattendedLogin(marker, login(nil)); err != nil || calls != 1 {
		t.Fatalf("first sign-in: err=%v calls=%d", err, calls)
	}
	causes := []error{
		errCSENeedsCode,
		fmt.Errorf("%w: reset", cse.ErrLoginRejected),
		fmt.Errorf("failed to submit login: %w", &url.Error{Op: "Post", URL: "/com/login_check", Err: errors.New("refused form redirect")}),
	}
	for _, cause := range causes {
		_ = os.Remove(marker) // a successful run
		calls = 0
		if err := unattendedLogin(marker, login(cause)); !errors.Is(err, cause) {
			t.Fatalf("error: %v", err)
		}
		if err := unattendedLogin(marker, login(nil)); err == nil || calls != 1 {
			t.Fatalf("signed in again after %v: err=%v calls=%d", cause, err, calls)
		}
	}

	// A run that succeeds during a failing attempt removes the marker: the
	// attempt puts it back.
	_ = os.Remove(marker)
	concurrent := func() error { _ = os.Remove(marker); return errCSENeedsCode }
	if err := unattendedLogin(marker, concurrent); !errors.Is(err, errCSENeedsCode) {
		t.Fatalf("error: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("marker not written back after a failed attempt")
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
