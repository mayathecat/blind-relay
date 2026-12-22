package relay

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"
	"time"
)

const defaultConfigPath = "/etc/relay/config.json"

const help = `Usage:
  relay serve [-config FILE]     run the relay
  relay admin COMMAND ...        manage relay passes and invites (as root: sudo relay admin ...)
  relay help                     show this help

-config is the relay's config file (default ` + defaultConfigPath + `).
Run "relay admin help" for the admin commands.
`

const adminHelp = `Usage: relay admin [-config FILE] COMMAND

Commands:
  invite -name NAME [-expires DAYS]   create a one-time invite code for NAME, e.g. -expires 7d
                                       (default and maximum: invite_expiry and invite_max_expiry in the config)
  list                                 list invites and relay passes (never codes or passes), with
                                       each pass's connections and data this month and last month (UTC)
  revoke NAME                          revoke NAME's relay passes and pending invites;
                                       hosts connected with them are closed with 4401
  stats                                open channels and clients right now, by name
  help                                 show this help

The admin commands talk to the running relay over its admin socket, so run them as root.
A name is 1 to 64 characters: a-z, 0-9, '.', '_' and '-'.

Examples:
  sudo relay admin invite -name alice -expires 7d
  sudo relay admin list
  sudo relay admin stats
  sudo relay admin revoke alice
`

// Main runs the relay command with args (without the program name) and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, help)
		return 2
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, help)
		return 0
	case "serve":
		return serveMain(args[1:], stdout, stderr)
	case "admin":
		return adminMain(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], help)
	return 2
}

func serveMain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("relay serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath, "path to the config file")
	if fs.Parse(args) != nil || fs.NArg() > 0 {
		return 2
	}
	log := slog.New(slog.NewJSONHandler(stdout, nil))
	cfg, err := LoadConfig(*configPath)
	if err == nil {
		err = serve(cfg, log)
	}
	log.Error("relay stopped", "error", err.Error())
	return 1
}

func adminMain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("relay admin", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", defaultConfigPath, "path to the config file")
	if fs.Parse(args) != nil || fs.NArg() == 0 {
		fmt.Fprint(stderr, adminHelp)
		return 2
	}
	cmd, rest := fs.Arg(0), fs.Args()[1:]
	if cmd == "help" {
		fmt.Fprint(stdout, adminHelp)
		return 0
	}
	req, err := parseAdmin(cmd, rest)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n\n%s", err, adminHelp)
		return 2
	}
	cfg, err := LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	resp, err := adminCall(cfg.AdminSocket, req)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprint(stdout, formatAdmin(req, resp))
	return 0
}

// parseAdmin reads an admin command's arguments.
func parseAdmin(cmd string, args []string) (adminRequest, error) {
	switch cmd {
	case "invite":
		fs := flag.NewFlagSet("invite", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		name := fs.String("name", "", "")
		expires := fs.String("expires", "", "")
		if err := fs.Parse(args); err != nil {
			return adminRequest{}, err
		}
		if *name == "" || fs.NArg() > 0 {
			return adminRequest{}, fmt.Errorf("invite needs -name NAME and nothing else")
		}
		var expiry time.Duration
		if *expires != "" {
			d, err := ParseDays(*expires)
			if err != nil {
				return adminRequest{}, err
			}
			expiry = d
		}
		return adminRequest{Command: "invite", Name: *name, Expiry: Duration(expiry)}, nil
	case "list", "stats":
		if len(args) > 0 {
			return adminRequest{}, fmt.Errorf("%s takes no arguments", cmd)
		}
		return adminRequest{Command: cmd}, nil
	case "revoke":
		if len(args) != 1 {
			return adminRequest{}, fmt.Errorf("revoke takes one name")
		}
		return adminRequest{Command: "revoke", Name: args[0]}, nil
	}
	return adminRequest{}, fmt.Errorf("unknown admin command %q", cmd)
}

const timeLayout = "2006-01-02 15:04"

// formatAdmin is what an admin command prints.
func formatAdmin(req adminRequest, resp adminResponse) string {
	switch req.Command {
	case "invite":
		return fmt.Sprintf("Invite for %s, expires %s UTC:\n  %s\n", req.Name, resp.Expires.UTC().Format(timeLayout), resp.Code)
	case "revoke":
		return fmt.Sprintf("Revoked %s and %s for %s.\n", plural(resp.Passes, "pass", "passes"), plural(resp.Invites, "invite", "invites"), req.Name)
	case "stats":
		return formatStats(*resp.Stats)
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tKIND\tSTATUS\tCREATED\tEXPIRES / LAST USED\tTHIS MONTH\tLAST MONTH")
	for _, r := range resp.Rows {
		when := "-"
		if r.Expires != nil {
			when = r.Expires.UTC().Format(timeLayout)
		} else if r.LastUsed != nil {
			when = r.LastUsed.UTC().Format(timeLayout)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Name, r.Kind, r.Status, r.Created.UTC().Format(timeLayout), when, formatUsage(r.ThisMonth), formatUsage(r.LastMonth))
	}
	w.Flush()
	return b.String()
}

func formatStats(s Stats) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Open channels: %d of %d, clients online: %d\n", s.Channels, s.MaxChannels, s.Clients)
	if len(s.Rows) == 0 {
		return b.String()
	}
	b.WriteString("\n")
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tCHANNELS\tCLIENTS")
	for _, r := range s.Rows {
		name := r.Name
		if name == "" {
			name = "(pruned pass)"
		}
		fmt.Fprintf(w, "%s\t%d\t%d\n", name, r.Channels, r.Clients)
	}
	w.Flush()
	return b.String()
}

// formatUsage is "1.8 GB, 41 conn.", or "-" for an invite.
func formatUsage(u *Usage) string {
	if u == nil {
		return "-"
	}
	return fmt.Sprintf("%s, %d conn.", formatBytes(u.Bytes), u.Connections)
}

// formatBytes uses decimal units with one decimal, like the transfer allowance.
func formatBytes(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	v, units := float64(n), []string{"kB", "MB", "GB", "TB"}
	for i, u := range units {
		v /= 1000
		if v < 999.95 || i == len(units)-1 {
			return fmt.Sprintf("%.1f %s", v, u)
		}
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
