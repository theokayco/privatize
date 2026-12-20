package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/api"
	"github.com/theokayco/privatize/cli/internal/config"
	"github.com/theokayco/privatize/cli/internal/data"
	"github.com/theokayco/privatize/cli/internal/report"
)

// ---------------------------------------------------------------------------------------------------------------
// upgrade

func (a *App) upgrade(args []string) int {
	f := a.newFlags("upgrade", "upgrade [--yearly] [--email you@example.com]",
		fmt.Sprintf(`Gets CLI Pro: %s a month, or %s a year with --yearly. CLI Pro adds private link checks (check),
an hourly scam list for Pi-hole and AdGuard Home (sync), scam alerts in watch, and live company profiles.
It's separate from Pro in the Privatize phone app. The free commands stay free and need no account.

Opens checkout in your browser (and prints the link). After you pay, we email a link to confirm the
purchase: that's how we know the email is yours, so nobody can buy CLI Pro in someone else's name. Open it
within 15 minutes and your licence key is saved on this computer, readable only by you; unconfirmed
purchases are refunded. Give --email to choose where the link, the receipt and key recovery go.`, config.CLIProMonthly, config.CLIProYearly),
		`  privatize upgrade
  privatize upgrade --yearly --email you@example.com`)
	yearly := f.Bool("yearly", false, "pay yearly ("+config.CLIProYearly+") instead of monthly ("+config.CLIProMonthly+")")
	email := f.String("email", "", "email for the confirmation link, the receipt and recovering the key")
	noBrowser := f.Bool("no-browser", false, "only print the checkout link")
	force := f.Bool("force", false, "buy even though a licence key is already saved")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) > 0 {
		return a.usageError("upgrade", "upgrade takes no addresses; did you mean --email "+pos[0]+"?")
	}
	if c, _ := config.Load(); c.LicenseKey != "" && !*force {
		fmt.Fprintln(a.Out, "A CLI Pro licence key is already saved on this computer. Run `privatize status` to see it.")
		fmt.Fprintln(a.Out, "To buy another anyway, add --force.")
		return ExitOK
	}
	plan, price := "monthly", config.CLIProMonthly+" a month"
	if *yearly {
		plan, price = "yearly", config.CLIProYearly+" a year"
	}
	client := api.New(Version, "")
	co, err := client.StartCheckout(a.ctx, plan, *email)
	if err != nil {
		fmt.Fprintln(a.Err, "Couldn't start checkout.")
		return a.fail("upgrade", err)
	}
	fmt.Fprintf(a.Out, "CLI Pro, %s. Finish checkout in your browser:\n\n  %s\n\n", price, a.blue(co.CheckoutURL))
	fmt.Fprintf(a.Out, "%s\n\n", a.dim("By subscribing you agree to the CLI terms: "+config.AppSite+"/terms/cli/"))
	if !*noBrowser {
		if err := a.openBrowser(co.CheckoutURL); err != nil {
			fmt.Fprintln(a.Out, a.dim("Couldn't open a browser here; open the link above yourself."))
		}
	}
	fmt.Fprintf(a.Out, "Waiting for checkout to finish (up to %d minutes; Ctrl-C stops waiting).\n", int(a.PollTimeout.Minutes()))
	told := false
	cl, err := client.WaitForClaim(a.ctx, co.ClaimCode, a.PollInterval, a.PollTimeout, func(c *api.Claim) {
		if c.Status == "confirm_email" && !told {
			told = true
			to := c.Email
			if to == "" {
				to = "your email"
			}
			fmt.Fprintf(a.Out, "\nPayment received. One more step: open the link we've emailed to %s within 15 minutes.\n", to)
			fmt.Fprintln(a.Out, a.dim("It shows we're giving CLI Pro to the owner of that email. Unconfirmed purchases are refunded."))
		}
	})
	if errors.Is(err, context.DeadlineExceeded) {
		fmt.Fprintln(a.Err, "Checkout didn't finish in time. If you paid, your key is safe:")
		fmt.Fprintf(a.Err, "run `privatize login --email you@example.com` and a new key is emailed from %s.\n", config.DevelopersEmail)
		return ExitNetwork
	}
	if err != nil {
		return a.fail("upgrade", err)
	}
	if err := config.Save(config.Config{LicenseKey: cl.LicenseKey, Plan: cl.Plan}); err != nil {
		fmt.Fprintf(a.Err, "Paid, but the key couldn't be saved: %s\nYour key: %s\nSave it with `privatize login <key>`.\n", err, cl.LicenseKey)
		return ExitInput
	}
	path, _ := config.Path()
	fmt.Fprintf(a.Out, "\n%s\n", a.bold("Welcome to CLI Pro."))
	fmt.Fprintf(a.Out, "Your licence key is saved in %s, readable only by you.\n\n", path)
	fmt.Fprintln(a.Out, "Try:")
	fmt.Fprintln(a.Out, "  privatize check https://example.com")
	fmt.Fprintln(a.Out, "  privatize sync --pihole")
	fmt.Fprintln(a.Out, "  privatize watch /var/log/pihole/pihole.log --notify")
	fmt.Fprintln(a.Out, a.dim("\nCLI Pro is separate from Pro in the Privatize phone app."))
	return ExitOK
}

func (a *App) openBrowser(link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("not a web link")
	}
	if a.OpenURL != nil {
		return a.OpenURL(link)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", link).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", link).Start()
	default:
		return exec.Command("xdg-open", link).Start()
	}
}

// ---------------------------------------------------------------------------------------------------------------
// login, logout, status

func (a *App) login(args []string) int {
	f := a.newFlags("login", "login <licence-key>  |  login -  |  login --email you@example.com",
		fmt.Sprintf(`Saves a CLI Pro licence key on this computer (readable only by you) after checking it with the API.
Give - to read the key from standard input, so it stays out of your shell history.

Lost your key? --email asks for a new one: if that address has CLI Pro, a new key is emailed from
%s. The new key replaces the old one, and the old one stops working.

API keys (pvz_live_sk_…, pvz_test_sk_…) aren't saved here: set PRIVATIZE_API_KEY instead.`, config.DevelopersEmail),
		`  privatize login pvz_cli_…
  pbpaste | privatize login -
  privatize login --email you@example.com`)
	email := f.String("email", "", "email a new licence key to this address")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if *email != "" {
		if len(pos) > 0 {
			return a.usageError("login", "give a key or --email, not both")
		}
		if !strings.Contains(*email, "@") {
			return a.usageError("login", "that doesn't look like an email address")
		}
		if _, err := api.New(Version, "").Recover(a.ctx, *email); err != nil {
			return a.fail("login", err)
		}
		fmt.Fprintf(a.Out, "If %s has CLI Pro, a new licence key is on its way from %s.\n", *email, config.DevelopersEmail)
		fmt.Fprintln(a.Out, "When it arrives, run `privatize login <key>`.")
		fmt.Fprintln(a.Out, "The new key replaces the old one: the old key stops working, on every computer.")
		return ExitOK
	}
	if len(pos) != 1 {
		return a.usageError("login", "give your licence key, - to read it from standard input, or --email to get a new one")
	}
	key := strings.TrimSpace(pos[0])
	if key == "-" {
		line, _ := bufio.NewReader(a.In).ReadString('\n')
		key = strings.TrimSpace(line)
	}
	kind, _, ok := config.KeyKind(key)
	if !ok {
		fmt.Fprintln(a.Err, "That isn't a Privatize licence key. Licence keys start with pvz_cli_ and are 44 characters long;")
		fmt.Fprintln(a.Err, "check for a missing or extra character.")
		return ExitUsage
	}
	if kind != "cli" {
		fmt.Fprintln(a.Err, "That's an API key, not a CLI Pro licence. Use it by setting PRIVATIZE_API_KEY:")
		if runtime.GOOS == "windows" {
			fmt.Fprintln(a.Err, "  $env:PRIVATIZE_API_KEY = \"<your key>\"")
		} else {
			fmt.Fprintln(a.Err, "  export PRIVATIZE_API_KEY=<your key>")
		}
		return ExitUsage
	}
	me, err := api.New(Version, key).Me(a.ctx)
	var ne *api.NetError
	switch {
	case errors.As(err, &ne):
		fmt.Fprintln(a.Err, a.dim("Couldn't reach the API to check the key; saving it anyway."))
	case err != nil:
		return a.fail("login", err)
	}
	if err := config.Save(config.Config{LicenseKey: key}); err != nil {
		return a.fail("login", err)
	}
	path, _ := config.Path()
	fmt.Fprintf(a.Out, "Saved your licence key in %s, readable only by you.\n", path)
	if me != nil && me.ActiveUntil > 0 {
		fmt.Fprintf(a.Out, "CLI Pro is active until %s%s.\n", time.Unix(me.ActiveUntil, 0).Format("2 January 2006"), forEmail(me.Email))
	}
	return ExitOK
}

func forEmail(e string) string {
	if e == "" {
		return ""
	}
	return " for " + e
}

func (a *App) logout(args []string) int {
	f := a.newFlags("logout", "logout", "Removes the saved licence key from this computer. It doesn't cancel CLI Pro.", "")
	if _, code := a.parse(f, args); code >= 0 {
		return code
	}
	c, err := config.Load()
	if err != nil {
		return a.fail("logout", err)
	}
	if c.LicenseKey == "" {
		fmt.Fprintln(a.Out, "No licence key is saved on this computer.")
		return ExitOK
	}
	c.LicenseKey, c.Plan = "", ""
	if err := config.Save(c); err != nil {
		return a.fail("logout", err)
	}
	fmt.Fprintln(a.Out, "Removed the licence key from this computer. CLI Pro itself keeps running; `privatize login` brings it back.")
	return ExitOK
}

func (a *App) status(args []string) int {
	f := a.newFlags("status", "status [--json]", "Shows which licence or API key this CLI uses, whether CLI Pro is active, and the data version.", "").withJSON()
	if _, code := a.parse(f, args); code >= 0 {
		return code
	}
	key, source := config.Key()
	m := data.Current()
	out := map[string]any{"api_base": config.APIBase(), "list_version": m.ListVersion, "updated_at": m.UpdatedAt, "data": m.Origin, "key_source": source}
	if key == "" {
		if *f.json {
			out["pro"] = false
			return a.writeJSON(out)
		}
		fmt.Fprintln(a.Out, "No licence key saved and no PRIVATIZE_API_KEY set.")
		fmt.Fprintln(a.Out, "The free commands work offline without one: who, scan, report, audit, company, watch.")
		fmt.Fprintf(a.Out, "CLI Pro (%s a month or %s a year): `privatize upgrade`.\n", config.CLIProMonthly, config.CLIProYearly)
		fmt.Fprintf(a.Out, "\nData: list %s (%s)\n", m.ListVersion, m.Origin)
		return ExitOK
	}
	kind, mode, _ := config.KeyKind(key)
	out["key"] = config.Mask(key)
	out["key_kind"] = kind
	if kind == "demo" {
		if *f.json {
			out["pro"] = false
			return a.writeJSON(out)
		}
		fmt.Fprintf(a.Out, "API key (from PRIVATIZE_API_KEY): the public demo key, %s\n", config.Mask(key))
		fmt.Fprintln(a.Out, "It works for link checks and company profiles, a few a minute. Free keys: "+config.DashboardURL)
		fmt.Fprintf(a.Out, "Data: list %s (%s)\nAPI: %s\n", m.ListVersion, m.Origin, config.APIBase())
		return ExitOK
	}
	me, err := api.New(Version, key).Me(a.ctx)
	if *f.json {
		if err != nil {
			out["error"] = err.Error()
		} else {
			out["license"] = me
			out["pro"] = me.Type == "cli" && me.ActiveUntil > a.Now().Unix()
		}
		a.writeJSON(out)
		if err != nil {
			return a.fail("status", err)
		}
		return ExitOK
	}
	label := "Licence"
	if source == "PRIVATIZE_API_KEY" {
		label = "API key (from PRIVATIZE_API_KEY"
		if mode == "test" {
			label += ", test mode"
		}
		label += ")"
	}
	fmt.Fprintf(a.Out, "%s: %s\n", label, config.Mask(key))
	if err != nil {
		code := a.fail("status", err)
		fmt.Fprintf(a.Out, "\nData: list %s (%s)\n", m.ListVersion, m.Origin)
		return code
	}
	if me.Type == "cli" {
		until := time.Unix(me.ActiveUntil, 0)
		state := "active until " + until.Format("2 January 2006")
		if until.Before(a.Now()) {
			state = "ended " + until.Format("2 January 2006") + "; renew with `privatize upgrade`"
		}
		fmt.Fprintf(a.Out, "CLI Pro: %s%s\n", state, forEmail(me.Email))
	} else if me.Email != "" {
		fmt.Fprintf(a.Out, "Account: %s\n", me.Email)
	}
	fmt.Fprintf(a.Out, "Data: list %s (%s)\nAPI: %s\n", m.ListVersion, m.Origin, config.APIBase())
	return ExitOK
}

// ---------------------------------------------------------------------------------------------------------------
// check

func (a *App) check(args []string) int {
	f := a.newFlags("check", "check <link>... [--plain] [--json]",
		`Checks links against public scam, phishing and malware lists.

We can't see what you check. By default each link's host and parent domains are hashed (SHA-256) on this
computer and only the first 5 characters of a hash are sent. The API answers with every listed hash that
starts the same way, padded with decoys, and the comparison happens here. --plain sends the link itself
instead (faster, less private).

Needs CLI Pro or an API key in PRIVATIZE_API_KEY. Exits with 1 when any link is listed. A link that isn't
listed isn't proven safe.`,
		`  privatize check https://example.com/login
  privatize check paypa1-secure.example bank.example --json
  cat links.txt | privatize check`).withJSON()
	plain := f.Bool("plain", false, "send the link itself instead of a hash prefix")
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) == 0 {
		if a.InIsTTY {
			return a.usageError("check", "give one or more links, or pipe them in")
		}
		sc := bufio.NewScanner(a.In)
		for sc.Scan() {
			pos = append(pos, strings.Fields(sc.Text())...)
		}
		if len(pos) == 0 {
			return a.usageError("check", "standard input held no links")
		}
	}
	c, source := a.client()
	if source == "" {
		return needsKey(a, "Link checking")
	}
	cache := api.NewRangeCache()
	var results []*api.LinkResult
	for _, link := range pos {
		var r *api.LinkResult
		var err error
		if *plain {
			r, err = c.CheckPlain(a.ctx, link)
			var p *api.Problem
			if errors.As(err, &p) && (p.Code == "invalid_url" || p.Code == "invalid_host") {
				r, err = &api.LinkResult{Link: link, Verdict: "invalid", Lists: []string{}, Method: "plain"}, nil
			}
		} else {
			r, err = c.CheckRange(a.ctx, link, cache)
		}
		if err != nil {
			return a.fail("check", err)
		}
		results = append(results, r)
	}
	listed := 0
	for _, r := range results {
		if r.Verdict == "listed" {
			listed++
		}
	}
	if *f.json {
		a.writeJSON(map[string]any{"object": "list", "count": len(results), "listed": listed, "data": results})
	} else {
		var rows [][]string
		for _, r := range results {
			switch r.Verdict {
			case "listed":
				m := "on " + strings.Join(r.Lists, ", ") + " lists"
				if r.Matched != "" && r.Matched != r.Host {
					m += " (as " + r.Matched + ")"
				}
				rows = append(rows, []string{truncate(r.Link, 48), a.bold("Listed"), m})
			case "not_listed":
				rows = append(rows, []string{truncate(r.Link, 48), "Not listed", ""})
			default:
				rows = append(rows, []string{truncate(r.Link, 48), "Not a link", ""})
			}
		}
		a.table(a.Out, []string{"Link", "Verdict", ""}, rows)
		fmt.Fprintln(a.Out)
		if listed > 0 {
			fmt.Fprintln(a.Out, "Listed links are on public scam, phishing or malware lists. Lists can be wrong, but don't enter anything there.")
		} else {
			fmt.Fprintln(a.Out, "Not on our lists. That doesn't prove a link is safe.")
		}
		method := "private hash-prefix check: the links never left this computer"
		if *plain {
			method = "plain check: the links were sent to the API, which doesn't keep them"
		}
		v := ""
		if len(results) > 0 && results[0].ListVersion != "" {
			v = "Feed " + results[0].ListVersion + " · "
		}
		fmt.Fprintln(a.Out, a.dim(v+method+"."))
	}
	if listed > 0 {
		return ExitFound
	}
	return ExitOK
}

// plural helper reused by sync and watch
func n(x int, one, many string) string { return report.Number(x) + " " + report.Plural(x, one, many) }
