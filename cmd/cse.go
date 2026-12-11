package cmd

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"ssk/internal/config"
	"ssk/internal/models"
	"ssk/internal/services"
	"ssk/internal/services/cse"
)

// cseCronSchedule is the fallback where anacron is missing (macOS): every
// hour of December, since cron does not catch up on missed runs and a past box
// cannot be opened. Once the box is open a run only loads three pages, and a
// run after the 24th removes the entry.
const cseCronSchedule = "0 * * 12 *"

// cseAnacrontab holds the daily job that anacron, started every hour from the
// user crontab, runs once a day, the first hour the machine is on.
const cseAnacrontab = "cse-advent.anacrontab"

// cseCronMarker ends the crontab entries ssk installs: only those are
// replaced or removed.
const cseCronMarker = "# ssk:cse-advent"

// cseSigninFailed marks an automatic sign-in that needs a run by hand.
const cseSigninFailed = "cse-advent.signin-failed"

// cseRunLock is held by the automatic run in progress.
const cseRunLock = "cse-advent.lock"

var errCSENeedsCode = errors.New("the CSE asks for an email code: run 'ssk cse advent' by hand once")

// anacronPaths are tried when anacron is not on PATH: it lives in sbin, which
// some distributions leave out of the PATH of users.
var anacronPaths = []string{"/usr/sbin/anacron", "/usr/local/sbin/anacron"}

var (
	cseInstallCron   bool
	cseUninstallCron bool
	cseResetCreds    bool
)

var cseCmd = &cobra.Command{
	Use:   "cse",
	Short: "Works council (CSE) website",
}

var cseAdventCmd = &cobra.Command{
	Use:          "advent",
	Short:        "Open today's box of the CSE advent calendar",
	SilenceUsage: true,
	Long: `Sign in to the CSE website and open today's box of the advent calendar.

The URL of the CSE page linking to the calendar is asked on first use and
saved as CSE_ADVENT_URL in ~/.ssk/.env. Login and password are stored
encrypted per site (service "cse@https://host") on first run. The CSE emails a code at login: the
session is kept in ~/.ssk/cse_cookies.json, so the code is only asked again
when the site's device cookie expires. Without a terminal (cron) the command
signs in again with the stored credentials, and fails if the site asks for a
code. If a run that signed in fails, at sign-in or later, automatic runs stop
signing in until a run succeeds, usually by hand while the session is valid
(marker ~/.ssk/cse-advent.signin-failed). One automatic run at a time
(lock ~/.ssk/cse-advent.lock). The credentials are saved in the record of
the site they signed in to, once the page links to the calendar: automatic
runs only send them to that site, and a run by hand asks for them on another
one. The single "cse" record of older versions is used for the site recorded
with it, a run by hand asks before sending it elsewhere, and it is removed
once credentials are saved for a site.

--install-cron runs the command once a day with anacron, from the user
crontab, or every hour of December with cron where anacron is missing
(macOS). Without a terminal, the result is shown as a desktop
notification, with the command to run again on failure. After December 24th
the next run removes the automatic run.

Examples:
  # Open today's box
  ssk cse advent

  # Enter the login and password again
  ssk cse advent --reset-credentials

  # Run it automatically every day of December (1st-24th)
  ssk cse advent --install-cron

  # Remove the automatic run
  ssk cse advent --uninstall-cron`,
	RunE: func(cmd *cobra.Command, args []string) error {
		notice, err := runCSEAdvent()
		if cseInstallCron || cseUninstallCron || term.IsTerminal(int(os.Stdin.Fd())) {
			return err
		}
		if err != nil {
			notifyDesktop("CSE advent calendar: failed", cseFailureMessage(err), true)
		} else if notice != "" {
			notifyDesktop("CSE advent calendar", notice, false)
		}
		return err
	},
}

func init() {
	rootCmd.AddCommand(cseCmd)
	cseCmd.AddCommand(cseAdventCmd)

	cseAdventCmd.Flags().BoolVar(&cseInstallCron, "install-cron", false, "run this command automatically every day, December 1st to 24th")
	cseAdventCmd.Flags().BoolVar(&cseUninstallCron, "uninstall-cron", false, "remove the automatic run")
	cseAdventCmd.Flags().BoolVarP(&cseResetCreds, "reset-credentials", "r", false, "enter the CSE login and password again")
}

const (
	adventOpen = iota // December 1st to 24th
	adventSoon        // November: automatic run installed ahead of time
	adventOver
)

func adventSeason(t time.Time) int {
	switch {
	case t.Month() == time.December && t.Day() <= 24:
		return adventOpen
	case t.Month() == time.November:
		return adventSoon
	}
	return adventOver
}

// runCSEAdvent returns the notice worth a desktop notification, if any.
func runCSEAdvent() (string, error) {
	cfg, err := config.Load()
	if err != nil {
		return "", fmt.Errorf("failed to load config: %w", err)
	}
	sskDir := cfg.ExternalProjectPath

	if cseUninstallCron {
		removed, uninstallErr := uninstallCSECron(sskDir)
		if removed {
			fmt.Println("✅ Automatic run removed.")
		}
		return "", uninstallErr
	}
	season := adventSeason(time.Now())
	if cseInstallCron && season == adventOver {
		return "", errors.New("the advent calendar is over: install the automatic run from November 1st, a run after December 24th removes it")
	}
	if !cseInstallCron {
		switch season {
		case adventSoon:
			fmt.Println("The advent calendar starts on December 1st.")
			return "", nil
		case adventOver:
			removed, uninstallErr := uninstallCSECron(sskDir)
			if uninstallErr != nil || !removed {
				fmt.Println("No advent calendar box today.")
				return "", uninstallErr
			}
			notice := "The advent calendar is over: automatic run removed."
			fmt.Println("✅ " + notice)
			return notice, nil
		}
	}

	adventURL, err := ensureCSEAdventURL(cfg)
	if err != nil {
		return "", err
	}

	if cseInstallCron {
		if _, statErr := os.Stat(filepath.Join(sskDir, cse.CookieFile)); statErr != nil {
			fmt.Println("⚠️ No CSE session yet: run 'ssk cse advent' by hand once, cron cannot enter the emailed code.")
		}
		return "", installCSECron(sskDir, adventURL)
	}

	interactive := term.IsTerminal(int(os.Stdin.Fd()))
	if cseResetCreds && !interactive {
		return "", errors.New("--reset-credentials needs a terminal to enter the login and password")
	}
	if !interactive {
		unlock, lockErr := lockCSERun(filepath.Join(sskDir, cseRunLock))
		if lockErr != nil {
			return "", lockErr
		}
		defer unlock()
	}
	credsService, err := initCredentialsService()
	if err != nil {
		return "", err
	}
	if cseResetCreds {
		_ = os.Remove(filepath.Join(sskDir, cse.CookieFile)) // force a new login
	}
	client, err := cse.NewClient(sskDir, adventURL)
	if err != nil {
		return "", err
	}

	// Credentials are stored per site (service "cse@<origin>"): one record
	// read and written at once, so they never go to another site unasked.
	// Older versions stored "cse" and "cse-origin" apart; this version only
	// deletes those, so reading the pair cannot mix two sites.
	origin := cseOrigin(adventURL)
	site, siteErr := credsService.Get(cseSiteService(origin))
	legacy, legacyErr := credsService.Get(models.ServiceCSE)
	var boundTo string
	if saved, getErr := credsService.Get(models.ServiceCSEOrigin); getErr == nil {
		boundTo = saved.Username
	}
	failedMarker := filepath.Join(sskDir, cseSigninFailed)
	attempted := false            // an automatic run posted, or may have posted, the password
	var saveSignedIn func() error // set by login, run once the calendar shows it worked

	login := func(creds *models.Credentials) error {
		fmt.Println("🔐 Signing in to the CSE website...")
		var email string
		chooseEmail := func(masked []string) (string, error) {
			if !interactive {
				return "", errCSENeedsCode // before the site emails a code
			}
			chosen, chooseErr := chooseCSEEmail(credsService, masked)
			email = chosen
			return chosen, chooseErr
		}
		askCode := func() (string, error) {
			if !interactive {
				return "", errCSENeedsCode
			}
			return promptCSE("Code received by email:")
		}
		if loginErr := client.Login(creds.Username, creds.Password, chooseEmail, askCode); loginErr != nil {
			if errors.Is(loginErr, cse.ErrLoginRejected) {
				return fmt.Errorf("%w: run 'ssk cse advent --reset-credentials' to enter them again", loginErr)
			}
			return loginErr
		}
		if creds != site {
			saveSignedIn = func() error { return saveCSECredentials(credsService, origin, creds) }
		}
		if email != "" {
			if saveErr := credsService.Update(models.ServiceCSEEmail, email, nil); saveErr != nil {
				fmt.Printf("⚠️ Could not remember the email address: %v\n", saveErr)
			}
		}
		return nil
	}
	signIn := func() error {
		var creds *models.Credentials
		switch cseCredentialUse(interactive, cseResetCreds, siteErr == nil, legacyErr == nil, boundTo == origin) {
		case cseCredsRefuse: // before the marker: nothing was sent
			if legacyErr == nil && boundTo != "" {
				return fmt.Errorf("the CSE credentials are bound to %s, not %s: if the site changed, run 'ssk cse advent --install-cron' again, otherwise run 'ssk cse advent' by hand once", boundTo, origin)
			}
			if legacyErr == nil {
				return fmt.Errorf("the CSE credentials are not confirmed for %s: run 'ssk cse advent' by hand once", origin)
			}
			return fmt.Errorf("no stored CSE credentials for %s (%v): run 'ssk cse advent' by hand once", origin, siteErr)
		case cseCredsUse:
			creds = site
		case cseCredsUseLegacy:
			creds = legacy
		case cseCredsConfirm:
			answer, promptErr := promptCSE(fmt.Sprintf("Send the stored CSE login %s to %s? [Y/n]", legacy.Username, origin))
			if promptErr != nil {
				return promptErr
			}
			if answer == "" || strings.ContainsAny(strings.ToLower(answer[:1]), "yo") {
				creds = legacy
			}
		}
		if creds == nil {
			var promptErr error
			// Saved only once the calendar shows they signed in.
			creds, promptErr = getOrPromptCredentials(credsService, CredentialOptions{
				Service:        cseSiteService(origin),
				UsernamePrompt: "CSE login:",
				PasswordPrompt: "CSE password:",
				ForcePrompt:    true,
				SkipSave:       true,
			})
			if promptErr != nil {
				return fmt.Errorf("failed to get CSE credentials: %w", promptErr)
			}
		}
		if interactive {
			return login(creds)
		}
		attempted = true
		return unattendedLogin(failedMarker, func() error { return login(creds) })
	}

	signedIn := func() error {
		if saveSignedIn == nil {
			return nil
		}
		return saveSignedIn()
	}
	outcome, err := client.OpenTodayCase(time.Now().Day(), signIn, signedIn)
	settleCSEMarker(failedMarker, attempted, err)
	if err != nil {
		return "", err
	}
	fmt.Println("🎄 " + outcome)
	if strings.HasPrefix(outcome, cse.NothingToOpen) {
		return "", nil // opened earlier: already notified, or opened by hand
	}
	return outcome, nil
}

const (
	cseCredsUse       = iota // send the credentials stored for this site
	cseCredsUseLegacy        // send the older "cse" record, bound to this site
	cseCredsConfirm          // ask before sending the older record to this site
	cseCredsPrompt           // ask for the credentials
	cseCredsRefuse           // without a terminal: fail before posting anything
)

// cseCredentialUse decides how to sign in. Credentials go unasked only to
// the site they are stored for; the older unbound record needs a run by hand
// to confirm it.
func cseCredentialUse(interactive, reset, site, legacy, legacyBound bool) int {
	switch {
	case reset:
		if interactive {
			return cseCredsPrompt
		}
		return cseCredsRefuse
	case site:
		return cseCredsUse
	case legacy && legacyBound:
		return cseCredsUseLegacy
	case !interactive:
		return cseCredsRefuse
	case legacy:
		return cseCredsConfirm
	}
	return cseCredsPrompt
}

// cseSiteService is the credential record of one CSE site.
func cseSiteService(origin string) string {
	return models.ServiceCSE + "@" + origin
}

// saveCSECredentials records the credentials that signed in to origin, in
// the record of that site, then drops the older unbound record.
func saveCSECredentials(credsService services.CredentialsService, origin string, creds *models.Credentials) error {
	if err := credsService.Update(cseSiteService(origin), creds.Username, &creds.Password); err != nil {
		return fmt.Errorf("failed to save CSE credentials: %w", err)
	}
	fmt.Printf("✅ CSE credentials saved for %s\n", origin)
	for _, old := range []string{models.ServiceCSE, models.ServiceCSEOrigin} {
		if err := credsService.Delete(old); err != nil {
			fmt.Printf("⚠️ Could not delete the older %s record: %v\n", old, err)
		}
	}
	return nil
}

// lockCSERun keeps a single automatic run at a time, until unlock or exit.
func lockCSERun(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another automatic CSE run is in progress")
		}
		return nil, fmt.Errorf("failed to lock %s: %w", path, err)
	}
	return func() { _ = f.Close() }, nil
}

// unattendedLogin lets automatic runs sign in once until a run succeeds: a
// code request, a rejected password or an unknown page after the password
// would otherwise repeat every hour with the cron fallback. The marker is
// written before the password is posted, so a run killed midway keeps it.
func unattendedLogin(marker string, login func() error) error {
	if _, err := os.Stat(marker); err == nil {
		return errors.New("automatic CSE sign-ins are paused after an earlier failure: run 'ssk cse advent' by hand once")
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		return err
	}
	return login()
}

// settleCSEMarker ends a run: success lets automatic runs sign in again; any
// failure of an automatic run that signed in keeps them paused, even a network
// error (it does not tell whether the password was posted) or a failure after
// the sign-in. The marker is written back in case a run by hand removed it
// meanwhile.
func settleCSEMarker(marker string, attempted bool, err error) {
	switch {
	case err == nil:
		_ = os.Remove(marker)
	case attempted:
		_ = os.WriteFile(marker, nil, 0o600)
	}
}

// cseOrigin is the site the credentials are bound to.
func cseOrigin(adventURL string) string {
	u, err := url.Parse(adventURL)
	if err != nil {
		return adventURL
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// chooseCSEEmail offers the address used last time, shown masked as the site
// does, and otherwise asks for one matching a masked address.
func chooseCSEEmail(credsService services.CredentialsService, masked []string) (string, error) {
	if last, err := credsService.Get(models.ServiceCSEEmail); err == nil {
		for _, m := range masked {
			if !cse.MatchMasked(m, last.Username) {
				continue
			}
			answer, err := promptCSE(fmt.Sprintf("Use the email from last time (%s)? [Y/n]", m))
			if err != nil {
				return "", err
			}
			if answer == "" || strings.ContainsAny(strings.ToLower(answer[:1]), "yo") {
				return last.Username, nil
			}
			break // asked once: the user wants another address
		}
	}
	return promptCSE(fmt.Sprintf("Email address to receive the code (%s):", strings.Join(masked, " or ")))
}

var stdin = bufio.NewReader(os.Stdin)

func promptCSE(prompt string) (string, error) {
	fmt.Print("📧 " + prompt + " ")
	answer, err := stdin.ReadString('\n')
	return strings.TrimSpace(answer), err
}

// cseCommand is the shell command running this ssk binary, with its config.
func cseCommand() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("failed to locate ssk binary: %w", err)
	}
	command := shellQuote(exe)
	if cfgFile != "" {
		abs, err := filepath.Abs(cfgFile) // cron runs from $HOME
		if err != nil {
			return "", fmt.Errorf("failed to resolve config path: %w", err)
		}
		command += " --config " + shellQuote(abs)
	}
	return command, nil
}

func cseFailureMessage(err error) string {
	command, cmdErr := cseCommand()
	if cmdErr != nil {
		command = "ssk"
	}
	// The scheduled job sets the URL chosen at install: rerun with it, so the
	// session refreshed by hand is the one the job uses.
	if pageURL := os.Getenv("CSE_ADVENT_URL"); pageURL != "" {
		command = "CSE_ADVENT_URL=" + shellQuote(pageURL) + " " + command
	}
	return fmt.Sprintf("%v\n\nRun it again in a terminal:\n%s cse advent", err, command)
}

// notifyDesktop shows a desktop notification. Errors are ignored: the message
// is also in the log the scheduled run writes to.
func notifyDesktop(title, body string, critical bool) {
	if runtime.GOOS == "darwin" {
		script := "on run argv\ndisplay notification (item 2 of argv) with title (item 1 of argv)\nend run"
		_ = exec.Command("osascript", "-e", script, title, body).Run()
		return
	}
	urgency := "normal"
	if critical {
		urgency = "critical" // stays on screen until dismissed
	}
	notify := exec.Command("notify-send", "-a", "ssk", "-u", urgency, title, body)
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" { // unset under cron
		notify.Env = append(os.Environ(), fmt.Sprintf("DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/%d/bus", os.Getuid()))
	}
	_ = notify.Run()
}

// installCSECron replaces any previous entry, to follow a moved binary or
// config. The job gets the URL resolved now, which the environment or the
// config may no longer give it.
func installCSECron(sskDir, adventURL string) error {
	command, err := cseCommand()
	if err != nil {
		return err
	}
	current, err := readCrontab()
	if err != nil {
		return err
	}
	tab := filepath.Join(sskDir, cseAnacrontab)
	kept, _ := withoutCSEEntries(current)
	job := "CSE_ADVENT_URL=" + shellQuote(adventURL) + " " + command + " cse advent >> " + shellQuote(filepath.Join(sskDir, "cse-advent.log")) + " 2>&1"

	anacron := findAnacron()
	if anacron == "" {
		entry := cseCronSchedule + " " + strings.ReplaceAll(job, "%", `\%`) + " " + cseCronMarker
		if err := appendCrontab(kept, entry); err != nil {
			return err
		}
		fmt.Printf("✅ Hourly cron entry installed (anacron not found):\n   %s\n", entry)
		return nil
	}

	spool := filepath.Join(sskDir, "cse-advent.anacron")
	if err := os.MkdirAll(spool, 0o700); err != nil {
		return fmt.Errorf("failed to create anacron spool: %w", err)
	}
	if err := os.WriteFile(tab, []byte("SHELL=/bin/sh\n1 5 cse-advent "+job+"\n"), 0o600); err != nil {
		return fmt.Errorf("failed to write anacrontab: %w", err)
	}
	entry := "@hourly " + cronQuote(anacron) + " -s -t " + cronQuote(tab) + " -S " + cronQuote(spool) + " " + cseCronMarker
	if err := appendCrontab(kept, entry); err != nil {
		return err
	}
	fmt.Printf("✅ Daily run installed with anacron (%s), started by the cron entry:\n   %s\n", tab, entry)
	return nil
}

func findAnacron() string {
	if path, err := exec.LookPath("anacron"); err == nil {
		return path
	}
	for _, path := range anacronPaths {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// withoutCSEEntries drops the entries ssk installed, and reports whether
// there were any.
func withoutCSEEntries(crontab string) (string, bool) {
	var kept strings.Builder
	found := false
	for _, line := range strings.SplitAfter(crontab, "\n") {
		if strings.HasSuffix(strings.TrimRight(line, "\r\n"), " "+cseCronMarker) {
			found = true
			continue
		}
		kept.WriteString(line)
	}
	return kept.String(), found
}

// uninstallCSECron removes the cron entry and the anacrontab, and reports
// whether there was anything to remove.
func uninstallCSECron(sskDir string) (bool, error) {
	current, err := readCrontab()
	if err != nil {
		return false, err
	}
	tab := filepath.Join(sskDir, cseAnacrontab)
	_ = os.Remove(filepath.Join(sskDir, cseSigninFailed)) // would block next year's first run
	kept, removed := withoutCSEEntries(current)
	if removed {
		if err := writeCrontab(kept); err != nil {
			return false, err
		}
	}
	// The anacron spool stays: anacron writes the job timestamp there after
	// the run that removes the job.
	switch err := os.Remove(tab); {
	case err == nil:
		removed = true
	case !errors.Is(err, fs.ErrNotExist):
		return removed, fmt.Errorf("failed to remove anacrontab: %w", err)
	}
	return removed, nil
}

func readCrontab() (string, error) {
	var stderr bytes.Buffer
	list := exec.Command("crontab", "-l")
	list.Stderr = &stderr
	current, err := list.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return "", nil // no cron, so no entry: writing one fails with a clear error
	}
	// "no crontab for <user>" is the only error that means "empty": any other
	// one must stop us, or rewriting the crontab would wipe existing entries.
	if err != nil && !strings.Contains(stderr.String(), "no crontab") {
		return "", fmt.Errorf("failed to read crontab: %w: %s", err, stderr.String())
	}
	return string(current), nil
}

func appendCrontab(current, entry string) error {
	if current != "" && !strings.HasSuffix(current, "\n") {
		current += "\n"
	}
	return writeCrontab(current + entry + "\n")
}

func writeCrontab(content string) error {
	install := exec.Command("crontab", "-")
	install.Stdin = strings.NewReader(content)
	if out, err := install.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to write crontab: %w: %s", err, out)
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// cronQuote also escapes "%", which cron would otherwise turn into a newline.
func cronQuote(s string) string {
	return strings.ReplaceAll(shellQuote(s), "%", `\%`)
}
