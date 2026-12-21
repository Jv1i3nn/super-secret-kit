package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"ssk/internal/config"
	"ssk/internal/services"
	"ssk/internal/services/horoquartz"
)

var (
	absencesFrom      string
	absencesTo        string
	absencesFormat    string
	absencesResetCred bool
)

var absencesCmd = &cobra.Command{
	Use:     "absences",
	Aliases: []string{"leaves", "list-absences"},
	Short:   "List leave days (CP, RTT, recovery...) declared in Horoquartz",
	Long: `List leave days declared in Horoquartz, one line per weekday.
Accepted and pending requests are shown; telework and public holidays are not.

Examples:
  # Leave days of the current month
  ssk temporh absences

  # Leave days of a given period, as JSON
  ssk temporh absences --from 2026-12-01 --to 2026-12-31 --format json`,
	RunE: runAbsences,
}

func init() {
	temporhCmd.AddCommand(absencesCmd)

	absencesCmd.Flags().StringVar(&absencesFrom, "from", "", "start date (YYYY-MM-DD, default: first day of the current month)")
	absencesCmd.Flags().StringVar(&absencesTo, "to", "", "end date (YYYY-MM-DD, default: last day of the --from month)")
	absencesCmd.Flags().StringVarP(&absencesFormat, "format", "f", "table", "output format (table, json)")
	absencesCmd.Flags().BoolVarP(&absencesResetCred, "reset-credentials", "r", false, "reset authentication")
}

func runAbsences(cmd *cobra.Command, args []string) error {
	if absencesFormat != "table" && absencesFormat != "json" {
		return fmt.Errorf("invalid --format %q (use table or json)", absencesFormat)
	}
	start, end, err := absencesRange(absencesFrom, absencesTo, time.Now())
	if err != nil {
		return err
	}

	out := cmd.OutOrStdout()
	if absencesFormat == "json" {
		// Authentication and re-authentication print to stdout: send them to
		// stderr so that stdout only holds the JSON document.
		// out already holds the real stdout.
		stdout := os.Stdout
		os.Stdout = os.Stderr
		defer func() { os.Stdout = stdout }()
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	apiURL, err := ensureHoroquartzURL(cfg)
	if err != nil {
		return err
	}
	encryptionService, err := services.NewEncryptionService(cfg.GetPassphrasePath())
	if err != nil {
		return fmt.Errorf("failed to initialize encryption service: %w", err)
	}

	horoquartzService := horoquartz.NewService(apiURL, encryptionService, cfg.ExternalProjectPath+"/temporh")
	if operationErr := horoquartzService.EnsureAuthenticated(absencesResetCred); operationErr != nil {
		return fmt.Errorf("authentication error: %w", operationErr)
	}

	absences, unknown, err := horoquartzService.GetAbsences(start, end)
	if err != nil {
		return fmt.Errorf("failed to get absences: %w", err)
	}
	for _, reason := range unknown {
		_, _ = fmt.Fprintf(os.Stderr, "⚠️  Motif non compté comme congé : %s\n", reason)
	}
	return writeAbsences(out, absencesFormat, absences, start, end)
}

var (
	absenceUnits   = map[string]string{"D": "journée", "M": "matin", "A": "après-midi"}
	frenchWeekdays = [...]string{"dim.", "lun.", "mar.", "mer.", "jeu.", "ven.", "sam."}
)

func writeAbsences(w io.Writer, format string, absences []horoquartz.Absence, start, end time.Time) error {
	if format == "json" {
		if absences == nil {
			absences = []horoquartz.Absence{}
		}
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(absences)
	}

	_, _ = fmt.Fprintf(w, "\n📅 Absences du %s au %s\n\n", start.Format("02/01/2006"), end.Format("02/01/2006"))
	if len(absences) == 0 {
		_, _ = fmt.Fprintln(w, "Aucune absence sur la période")
		return nil
	}
	for _, a := range absences {
		day, _ := time.Parse("2006-01-02", a.Date)
		unit, ok := absenceUnits[a.Unit]
		if !ok {
			unit = a.Unit
		}
		_, _ = fmt.Fprintf(w, "  %s %s %-11s %-10s %-25s %s\n", frenchWeekdays[day.Weekday()], day.Format("02/01"), unit, a.Reason, a.Title, a.Status)
	}
	return nil
}

// absencesRange parses --from/--to. Without --from, the range is the month of now;
// without --to, it ends with the month of --from.
func absencesRange(from, to string, now time.Time) (time.Time, time.Time, error) {
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, -1)
	var err error
	if from != "" {
		if start, err = time.Parse("2006-01-02", from); err != nil {
			return start, end, fmt.Errorf("invalid --from date (use YYYY-MM-DD): %w", err)
		}
		end = time.Date(start.Year(), start.Month()+1, 0, 0, 0, 0, 0, time.UTC) // end of the --from month
	}
	if to != "" {
		if end, err = time.Parse("2006-01-02", to); err != nil {
			return start, end, fmt.Errorf("invalid --to date (use YYYY-MM-DD): %w", err)
		}
	}
	if end.Before(start) {
		return start, end, fmt.Errorf("--to must not be before --from")
	}
	return start, end, nil
}
