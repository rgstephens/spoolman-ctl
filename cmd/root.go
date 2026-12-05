// Package cmd holds the spoolctl commands.
package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/rgstephens/spoolman-ctl/internal/extract"
	"github.com/rgstephens/spoolman-ctl/internal/spoolman"
)

// Set by -ldflags at build time.
var (
	Version   = "0.2.0-dev"
	BuildDate = ""
)

// Exit codes (SPEC.md §2).
const (
	ExitOK           = 0
	ExitError        = 1
	ExitUsage        = 2
	ExitNeedsReview  = 3
	ExitNotConfirmed = 4
)

// exitError carries an exit code with a message.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func exitf(code int, format string, a ...any) error {
	return &exitError{code: code, msg: fmt.Sprintf(format, a...)}
}

type globals struct {
	spoolmanURL string
	model       string
	timeout     time.Duration
	verbose     bool
	noColor     bool
}

var g globals

// versionString is "spoolctl 0.1.0 (4 Dec 2026)".
func versionString() string {
	d := "unknown build date"
	if t, err := time.Parse(time.RFC3339, BuildDate); err == nil {
		d = t.Format("2 Jan 2006")
	}
	return fmt.Sprintf("spoolctl %s (%s)", Version, d)
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "spoolctl",
		Short: "Add filament orders to Spoolman",
		Long: `spoolctl turns a pasted filament order (Amazon, the Bambu Lab store, or any
product text) into Spoolman spools: one spool per physical spool, with the
price split per spool, matched to your filaments or Spoolman's catalogue,
and skipped if that order was already imported.

  spoolctl init                         one-time: add spoolctl's extra fields to Spoolman
  pbpaste | spoolctl import -           read an order with Claude, review, confirm, create
  spoolctl import order.txt --dry-run   show what would be created
  spoolctl import --plan plan.json      apply a plan an agent wrote (no model call)
  spoolctl schema                       the plan format

Environment: SPOOLMAN_URL; ANTHROPIC_API_KEY or ANTHROPIC_AUTH_TOKEN, and
optionally ANTHROPIC_BASE_URL for a proxy (only for reading order text);
SPOOLCTL_MODEL (default ` + extract.DefaultModel + `).`,
		Version:       versionString(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("{{.Version}}\n")
	f := root.PersistentFlags()
	f.StringVar(&g.spoolmanURL, "spoolman-url", os.Getenv("SPOOLMAN_URL"), "Spoolman base URL (env SPOOLMAN_URL)")
	f.StringVar(&g.model, "model", envOr("SPOOLCTL_MODEL", extract.DefaultModel), "Claude model for reading order text (env SPOOLCTL_MODEL)")
	f.DurationVar(&g.timeout, "timeout", 60*time.Second, "timeout for each HTTP request")
	f.BoolVarP(&g.verbose, "verbose", "v", false, "log HTTP requests to stderr")
	f.BoolVar(&g.noColor, "no-color", os.Getenv("NO_COLOR") != "", "disable colour (env NO_COLOR)")

	root.AddCommand(newImport(), newExtract(), newSchema(), newInit(), &cobra.Command{
		Use:   "version",
		Short: "Print the version and build date",
		Args:  cobra.NoArgs,
		Run:   func(cmd *cobra.Command, _ []string) { fmt.Fprintln(cmd.OutOrStdout(), versionString()) },
	})
	return root
}

// Execute runs spoolctl and returns the process exit code.
func Execute() int {
	return execute(os.Args[1:], os.Stdout, os.Stderr)
}

func execute(args []string, stdout, stderr io.Writer) int {
	jsonEmitted = false
	root := newRoot()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	if err == nil {
		return ExitOK
	}
	code, msg := ExitError, err.Error()
	var ee *exitError
	switch {
	case errors.As(err, &ee):
		code, msg = ee.code, ee.msg
	case isUsageErr(err): // Cobra's own flag and argument errors
		code = ExitUsage
	}
	if msg != "" {
		fmt.Fprintln(stderr, "spoolctl:", msg)
	}
	// With --json, every failure gives JSON on stdout, even one that happens
	// before a command runs (a bad flag), unless the command already wrote it.
	if wantsJSON(args) && !jsonEmitted {
		status := "error"
		if code == ExitUsage {
			status = "usage_error"
		}
		emitJSON(stdout, true, jsonError{Status: status, Error: msg})
	}
	return code
}

// jsonEmitted records that a command printed its --json result.
var jsonEmitted bool

type jsonError struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

// wantsJSON looks for --json in the raw arguments, so it also works when
// flag parsing failed.
func wantsJSON(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "--json", "--json=true", "--json=1":
			return true
		}
	}
	return false
}

func isUsageErr(err error) bool {
	s := err.Error()
	for _, p := range []string{"unknown flag", "unknown command", "unknown shorthand", "accepts ", "requires ", "invalid argument", "flag needs"} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func client() (*spoolman.Client, error) {
	c, err := spoolman.New(g.spoolmanURL, g.timeout)
	if err != nil {
		return nil, exitf(ExitUsage, "%v", err)
	}
	if g.verbose {
		c.Verbose = os.Stderr
	}
	return c, nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func isTTY(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// readInput reads a file, or stdin for "-".
func readInput(name string) ([]byte, error) {
	if name == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(name)
}
