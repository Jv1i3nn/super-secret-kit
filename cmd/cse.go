package cmd

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"ssk/internal/config"
	"ssk/internal/models"
	"ssk/internal/services"
	"ssk/internal/services/cse"
)

// cseCronSchedule runs every hour, December 1st to 24th: cron does not catch
// up on missed runs and a past box cannot be opened, so any hour the machine
// is on must count. Once the box is open a run only loads three pages.
const cseCronSchedule = "0 * 1-24 12 *"

var (
	cseInstallCron bool
	cseResetCreds  bool
)

var cseCmd = &cobra.Command{
	Use:   "cse",
	Short: "Works council (CSE) website",
}

var cseAdventCmd = &cobra.Command{
	Use:   "advent",
	Short: "Open today's box of the CSE advent calendar",
	Long: `Sign in to the CSE website and open today's box of the advent calendar.

The URL of the CSE page linking to the calendar is asked on first use and
saved as CSE_ADVENT_URL in ~/.ssk/.env. Login and password are stored
encrypted (service "cse") on first run. The CSE emails a code at login: the
session is kept in ~/.ssk/cse_cookies.json, so the code is only asked again
when the session expires. Without a terminal (cron) the command then fails
without contacting the site: run it once by hand to refresh the session.

Examples:
  # Open today's box
  ssk cse advent

  # Enter the login and password again
  ssk cse advent --reset-credentials

  # Run it automatically every day of December (1st-24th)
  ssk cse advent --install-cron`,
	RunE: runCSEAdvent,
}

func init() {
	rootCmd.AddCommand(cseCmd)
	cseCmd.AddCommand(cseAdventCmd)

	cseAdventCmd.Flags().BoolVar(&cseInstallCron, "install-cron", false, "add a crontab entry running this command every hour, December 1st to 24th")
	cseAdventCmd.Flags().BoolVarP(&cseResetCreds, "reset-credentials", "r", false, "enter the CSE login and password again")
}

func runCSEAdvent(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	adventURL, err := ensureCSEAdventURL(cfg)
	if err != nil {
		return err
	}

	if cseInstallCron {
		// cron does not inherit the shell environment: keep the URL in .env.
		if os.Getenv("CSE_ADVENT_URL") != "" {
			if saveErr := config.SaveServiceURL("CSE_ADVENT_URL", adventURL); saveErr != nil {
				return fmt.Errorf("failed to save CSE_ADVENT_URL for cron: %w", saveErr)
			}
		}
		if _, statErr := os.Stat(filepath.Join(cfg.ExternalProjectPath, cse.CookieFile)); statErr != nil {
			fmt.Println("⚠️ No CSE session yet: run 'ssk cse advent' by hand once, cron cannot enter the emailed code.")
		}
		return installCSECron(cfg.ExternalProjectPath)
	}

	credsService, err := initCredentialsService()
	if err != nil {
		return err
	}
	if cseResetCreds {
		_ = os.Remove(filepath.Join(cfg.ExternalProjectPath, cse.CookieFile)) // force a new login
	}
	client, err := cse.NewClient(cfg.ExternalProjectPath, adventURL)
	if err != nil {
		return err
	}
	login := func() error {
		// Fail before posting the password: without a terminal the emailed
		// code cannot be entered, and hourly cron logins would pile up.
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return errors.New("the CSE session expired and an email code is required: run 'ssk cse advent' by hand once")
		}
		creds, credsErr := getOrPromptCredentials(credsService, CredentialOptions{
			Service:        models.ServiceCSE,
			UsernamePrompt: "CSE login:",
			PasswordPrompt: "CSE password:",
			ForcePrompt:    cseResetCreds,
		})
		if credsErr != nil {
			return fmt.Errorf("failed to get CSE credentials: %w", credsErr)
		}
		fmt.Println("🔐 Signing in to the CSE website...")

		var email string
		chooseEmail := func(masked []string) (string, error) {
			chosen, chooseErr := chooseCSEEmail(credsService, masked)
			email = chosen
			return chosen, chooseErr
		}
		askCode := func() (string, error) { return promptCSE("Code received by email:") }
		if loginErr := client.Login(creds.Username, creds.Password, chooseEmail, askCode); loginErr != nil {
			if errors.Is(loginErr, cse.ErrLoginRejected) {
				return fmt.Errorf("%w: run 'ssk cse advent --reset-credentials' to enter them again", loginErr)
			}
			return loginErr
		}
		if email != "" {
			if saveErr := credsService.Update(models.ServiceCSEEmail, email, nil); saveErr != nil {
				fmt.Printf("⚠️ Could not remember the email address: %v\n", saveErr)
			}
		}
		return nil
	}

	outcome, err := client.OpenTodayCase(time.Now().Day(), login)
	if err != nil {
		return err
	}
	fmt.Println("🎄 " + outcome)
	return nil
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

func installCSECron(sskDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to locate ssk binary: %w", err)
	}

	var stderr bytes.Buffer
	list := exec.Command("crontab", "-l")
	list.Stderr = &stderr
	current, err := list.Output()
	// "no crontab for <user>" is the only error that means "empty": any other
	// one must stop us, or rewriting the crontab would wipe existing entries.
	if err != nil && !strings.Contains(stderr.String(), "no crontab") {
		return fmt.Errorf("failed to read crontab: %w: %s", err, stderr.String())
	}

	if strings.Contains(string(current), " cse advent") {
		fmt.Println("✅ Cron entry already installed (crontab -l to check it).")
		return nil
	}

	command := cronQuote(exe)
	if cfgFile != "" {
		command += " --config " + cronQuote(cfgFile)
	}
	entry := fmt.Sprintf("%s %s cse advent >> %s 2>&1\n", cseCronSchedule, command, cronQuote(filepath.Join(sskDir, "cse-advent.log")))
	content := string(current)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}

	install := exec.Command("crontab", "-")
	install.Stdin = strings.NewReader(content + entry)
	if out, err := install.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to install crontab: %w: %s", err, out)
	}

	fmt.Printf("✅ Cron entry installed:\n   %s", entry)
	return nil
}

// cronQuote single-quotes s for the shell cron runs, and escapes "%", which
// cron would otherwise turn into a newline.
func cronQuote(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, "'", `'\''`), "%", `\%`) + "'"
}
