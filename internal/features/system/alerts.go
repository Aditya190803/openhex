package system

import (
	"fmt"
	"net/mail"
	"regexp"
	"strconv"
	"strings"

	"github.com/Aditya190803/openhex/internal/web"
)

// ---- alerts ----

func listAlerts(c *web.Ctx) (any, error) {
	a, err := readAlerts(c)
	if err != nil {
		return nil, err
	}
	return a, nil
}

func dismissAlert(c *web.Ctx) (any, error) {
	return nil, c.Call("alert.dismiss", nil, c.Path("id"))
}

func restoreAlert(c *web.Ctx) (any, error) {
	return nil, c.Call("alert.restore", nil, c.Path("id"))
}

// ---- plain wording ----

// Wording is an alert said in plain words: a headline, an optional line on
// what to do, where in OpenHex to act, and what kind of thing it is about.
type Wording struct {
	Title string
	Hint  string
	Link  string
	Kind  string // alert | storage | backup | update | app
}

var (
	reQuoted   = regexp.MustCompile(`["\x{201c}\x{201d}']([^"\x{201c}\x{201d}']+)["\x{201c}\x{201d}']`)
	reNTPHost  = regexp.MustCompile(`'([A-Za-z0-9.-]+\.[A-Za-z]{2,})'\s*:`)
	reDevice   = regexp.MustCompile(`/dev/([A-Za-z0-9]+)`)
	reCelsius  = regexp.MustCompile(`(?i)temperature\s+(\d+)\s*(?:celsius|°c|c\b)`)
	rePoolSt   = regexp.MustCompile(`(?i)pool\s+["']?([A-Za-z0-9_.:-]+)["']?\s+state is\s+([A-Z_]+)`)
	rePoolName = regexp.MustCompile(`(?i)pool\s+["'\x{201c}]?([A-Za-z0-9_.:-]+)["'\x{201d}]?`)
	rePercent  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%`)
	reDays     = regexp.MustCompile(`(?i)(\d+)\s+days?`)
	// A quoted name may hold spaces ("tank/Time Machine"); an unquoted one ends at a space.
	reDataset  = regexp.MustCompile(`(?i)dataset\s+(?:"([^"]+)"|'([^']+)'|([A-Za-z0-9_./:-]+?))(?:[.,:]|\s|$)`)
	reRepr     = regexp.MustCompile(`:?\s*[\[{(][^\]})]*['"][^\]})]*[\]})]+`)
	reStateWrd = regexp.MustCompile(`(?i)\bstate is ([A-Z_]+)`)
)

func firstMatch(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		for _, g := range m[1:] { // the first group that matched
			if g != "" {
				return strings.TrimSpace(g)
			}
		}
	}
	return ""
}

// cleanText drops raw program output (Python lists and dicts) from a message
// and keeps its first sentence or two.
func cleanText(s string) string {
	s = reRepr.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(strings.TrimRight(s, " -:;,"))
	if s != "" && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "!") && !strings.HasSuffix(s, "?") {
		s += "."
	}
	return s
}

// PlainAlert turns one TrueNAS alert (its class and its text) into plain words.
// The original text stays available to the caller as the details.
func PlainAlert(klass, text string) Wording {
	k := strings.ToLower(klass)
	t := plainText(text)
	lt := strings.ToLower(t)
	q := firstMatch(reQuoted, t)
	switch {
	case k == "ntphealthcheck" || strings.Contains(lt, "ntp health"):
		w := Wording{Title: "The NAS can't check its clock against an internet time server, so its time may drift.",
			Hint: "Check that the NAS can reach the internet (its router and DNS settings in Network).", Link: "/system/network", Kind: "alert"}
		if host := firstMatch(reNTPHost, t); host != "" {
			w.Title = "The NAS can't reach the time server " + host + ", so its clock may drift."
		}
		return w
	case k == "hasupdate" || k == "hasupdatenotice" || strings.HasPrefix(lt, "a system update is available"):
		return Wording{Title: "A TrueNAS update is available.", Hint: "Install it from Settings, Updates when it suits you.", Link: "/system/updates", Kind: "update"}
	case k == "appupdate" || k == "chartreleaseupdate" || strings.Contains(lt, "update is available for"):
		name := q
		if name == "" {
			return Wording{Title: "An app update is available.", Link: "/apps", Kind: "update"}
		}
		return Wording{Title: "An update is available for the app " + name + ".", Link: "/apps/installed/" + name, Kind: "update"}
	case k == "upsonbattery" || strings.Contains(lt, "on battery power"):
		return Wording{Title: "The power is out: the NAS is running on its battery backup (UPS).", Hint: "Save your work. The NAS shuts down by itself if the power stays off.", Link: "/system/ups", Kind: "alert"}
	case k == "upsbatterylow" || strings.Contains(lt, "battery level low"):
		return Wording{Title: "The battery backup (UPS) is almost empty. The NAS will shut down soon.", Link: "/system/ups", Kind: "alert"}
	case k == "upsonline" || strings.Contains(lt, "is on line power"):
		return Wording{Title: "Power is back: the battery backup (UPS) is on mains power again.", Link: "/system/ups", Kind: "alert"}
	case k == "upscommbad" || strings.Contains(lt, "lost communication") && strings.Contains(lt, "ups"):
		return Wording{Title: "The NAS lost contact with its battery backup (UPS).", Hint: "Check the cable between the UPS and the NAS.", Link: "/system/ups", Kind: "alert"}
	case k == "upsreplbatt" || strings.Contains(lt, "battery needs to be replaced"):
		return Wording{Title: "The battery in the UPS needs replacing.", Link: "/system/ups", Kind: "alert"}
	case strings.HasPrefix(k, "certificate") || strings.Contains(lt, "certificate"):
		name := q
		label := "A certificate"
		if name != "" {
			label = "The certificate " + name
		}
		if strings.Contains(k, "expired") || strings.Contains(lt, "has expired") {
			return Wording{Title: label + " has expired, so browsers will warn when you connect.", Hint: "Renew or replace it in TrueNAS.", Link: "/system", Kind: "alert"}
		}
		if d := firstMatch(reDays, t); d != "" {
			return Wording{Title: label + " expires in " + d + " " + plural(atoi(d), "day", "days") + ".", Hint: "Renew it before then.", Link: "/system", Kind: "alert"}
		}
		return Wording{Title: label + " needs attention: " + cleanText(t), Link: "/system", Kind: "alert"}
	case k == "bootpoolstatus" || strings.Contains(lt, "boot pool status"):
		st := firstMatch(reStateWrd, t)
		if st == "" {
			st = firstMatch(regexp.MustCompile(`(?i)status is ([A-Z_]+)`), t)
		}
		w := Wording{Title: "The system disk (boot pool) has a problem.", Hint: "TrueNAS itself runs from this disk. Replace it soon and keep a settings backup.", Link: "/storage", Kind: "storage"}
		if st != "" {
			w.Title = "The system disk (boot pool) is " + strings.ToLower(st) + "."
		}
		return w
	case strings.HasPrefix(k, "bootpool") || strings.Contains(lt, "boot pool"):
		if p := firstMatch(rePercent, t); p != "" {
			return Wording{Title: "The system disk (boot pool) is " + p + "% full.", Hint: "Remove older TrueNAS versions you no longer need, in Settings, Updates.", Link: "/system/updates", Kind: "storage"}
		}
		return Wording{Title: "The system disk (boot pool) needs attention.", Link: "/storage", Kind: "storage"}
	case k == "volumestatus" || rePoolSt.MatchString(t):
		m := rePoolSt.FindStringSubmatch(t)
		pool, st := "", ""
		if m != nil {
			pool, st = m[1], strings.ToUpper(m[2])
		}
		link := "/storage"
		label := "A storage pool"
		if pool != "" {
			link, label = "/storage/pools/"+pool, "Pool "+pool
		}
		switch st {
		case "DEGRADED":
			return Wording{Title: label + " is degraded: one of its disks has a problem.", Hint: "Your files are still there, but replace the disk soon.", Link: link, Kind: "storage"}
		case "FAULTED", "UNAVAIL", "REMOVED", "OFFLINE":
			return Wording{Title: label + " is offline (" + strings.ToLower(st) + "), so its files can't be reached.", Hint: "Check that its disks are connected.", Link: link, Kind: "storage"}
		}
		if strings.Contains(lt, "error") {
			return Wording{Title: label + " found errors in its data.", Hint: "Look at the pool to see which disk they come from.", Link: link, Kind: "storage"}
		}
		return Wording{Title: label + " needs attention.", Link: link, Kind: "storage"}
	case strings.HasPrefix(k, "zpoolcapacity") || strings.Contains(lt, "space usage for pool"):
		pool := q
		if pool == "" {
			pool = firstMatch(rePoolName, t)
		}
		w := Wording{Title: "A storage pool is almost full.", Link: "/storage", Kind: "storage"}
		if p := firstMatch(rePercent, t); p != "" && pool != "" {
			w.Title = "Pool " + pool + " is " + p + "% full."
			w.Link = "/storage/pools/" + pool
		}
		if !strings.HasSuffix(k, "notice") {
			w.Hint = "Free up space or add disks. Pools slow down when they get very full."
		}
		return w
	case strings.HasPrefix(k, "scrub") || strings.Contains(lt, "scrub"):
		pool := q
		if pool == "" {
			pool = firstMatch(rePoolName, t)
		}
		label, link := "a storage pool", "/storage"
		if pool != "" {
			label, link = "pool "+pool, "/storage/pools/"+pool
		}
		switch {
		case strings.Contains(k, "paused") || strings.Contains(lt, "paused"):
			return Wording{Title: "The health check of " + label + " is paused.", Link: link, Kind: "storage"}
		case strings.Contains(k, "notstarted") || strings.Contains(lt, "not start"):
			return Wording{Title: "The scheduled health check of " + label + " didn't start.", Hint: "It starts again at its next scheduled time.", Link: link, Kind: "storage"}
		case strings.Contains(k, "started") || strings.Contains(lt, "started"):
			return Wording{Title: "A health check of " + label + " started.", Link: link, Kind: "storage"}
		case strings.Contains(lt, "error"):
			return Wording{Title: "The health check of " + label + " found errors.", Link: link, Kind: "storage"}
		}
		return Wording{Title: "Health check of " + label + ": " + cleanText(t), Link: link, Kind: "storage"}
	case strings.HasPrefix(k, "quota") || strings.Contains(lt, "quota") && strings.Contains(lt, "exceeded"):
		ds := firstMatch(reDataset, t)
		name := ds
		if i := strings.LastIndex(ds, "/"); i >= 0 {
			name = ds[i+1:]
		}
		w := Wording{Title: "A folder is close to its size limit.", Hint: "Raise the limit or free up space in it.", Link: "/shares", Kind: "storage"}
		if name != "" {
			w.Title = "The folder " + name + " is close to its size limit."
			if p := firstMatch(rePercent, t); p != "" {
				w.Title = fmt.Sprintf("The folder %s has used %s%% of its size limit.", name, trimNum(p))
			}
		}
		return w
	case k == "smart" || strings.HasPrefix(k, "smart") || strings.HasPrefix(t, "Device: /dev/") || strings.Contains(lt, "smart"):
		dev := firstMatch(reDevice, t)
		label, link := "A disk", "/storage/disks"
		if dev != "" {
			label, link = "Disk "+dev, "/storage/disks/"+dev
		}
		switch {
		case reCelsius.MatchString(t):
			return Wording{Title: fmt.Sprintf("%s is too hot (%s °C).", label, firstMatch(reCelsius, t)), Hint: "Check the fans and the airflow around the NAS.", Link: link, Kind: "storage"}
		case strings.Contains(lt, "unreadable") || strings.Contains(lt, "pending") || strings.Contains(lt, "uncorrectable") || strings.Contains(lt, "reallocated"):
			return Wording{Title: label + " has areas it can't read: it may be starting to fail.", Hint: "Make sure your files are backed up and plan to replace the disk.", Link: link, Kind: "storage"}
		case strings.Contains(lt, "test") && strings.Contains(lt, "fail"):
			return Wording{Title: "A health test of " + strings.ToLower(label[:1]) + label[1:] + " failed.", Hint: "Plan to replace the disk.", Link: link, Kind: "storage"}
		}
		return Wording{Title: label + " reported a health problem.", Link: link, Kind: "storage"}
	case strings.Contains(k, "temperature") || strings.Contains(lt, "temperature"):
		dev := firstMatch(reDevice, t)
		if dev != "" {
			return Wording{Title: "Disk " + dev + " is running hot.", Hint: "Check the fans and the airflow around the NAS.", Link: "/storage/disks/" + dev, Kind: "storage"}
		}
		return Wording{Title: "Something in the NAS is running hot.", Hint: "Check the fans and the airflow around the NAS.", Link: "/storage/disks", Kind: "alert"}
	case strings.HasPrefix(k, "replication") || strings.Contains(lt, "replication"):
		plan := "A backup plan"
		if q != "" {
			plan = "The backup plan " + q
		}
		if strings.Contains(k, "success") || !strings.Contains(lt, "fail") {
			return Wording{Title: plan + " finished.", Link: "/backup", Kind: "backup"}
		}
		return Wording{Title: plan + " failed.", Hint: "Look at the plan to see why and run it again.", Link: "/backup", Kind: "backup"}
	case strings.HasPrefix(k, "cloudsync") || strings.HasPrefix(k, "cloudbackup") || strings.Contains(lt, "cloud sync") || strings.Contains(lt, "cloud backup"):
		plan := "A cloud backup"
		if q != "" {
			plan = "The cloud backup " + q
		}
		return Wording{Title: plan + " failed.", Hint: "Look at the plan to see why and run it again.", Link: "/backup", Kind: "backup"}
	case strings.Contains(k, "snapshot") || strings.Contains(lt, "snapshot"):
		ds := firstMatch(reDataset, t)
		if ds == "" {
			ds = q
		}
		w := Wording{Title: "Undo points (snapshots) could not be made.", Hint: "Without them you can't go back to earlier versions of your files.", Link: "/backup", Kind: "backup"}
		if ds != "" {
			w.Title = "Undo points (snapshots) for " + ds + " could not be made."
		}
		return w
	case k == "nopools":
		return Wording{Title: "No storage pool is set up yet.", Hint: "Set one up to start keeping files on the NAS.", Link: "/setup", Kind: "storage"}
	case strings.HasPrefix(k, "app") || strings.HasPrefix(k, "chartrelease") || strings.HasPrefix(k, "catalog") || strings.HasPrefix(k, "docker"):
		return Wording{Title: cleanText(t), Link: "/apps", Kind: "app"}
	}
	return Wording{Title: cleanText(t), Link: "/system/alerts", Kind: "alert"}
}

// SameWords reports whether two texts say nearly the same thing (TrueNAS's
// words add nothing to the plain sentence), so no "Details" is offered.
func SameWords(a, b string) bool {
	words := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
			out[strings.TrimSuffix(w, "s")] = true
		}
		return out
	}
	wa, wb := words(a), words(b)
	if len(wa) == 0 || len(wb) == 0 {
		return len(wa) == len(wb)
	}
	both := 0
	for w := range wa {
		if wb[w] {
			both++
		}
	}
	return float64(both)/float64(len(wa)+len(wb)-both) >= 0.6
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func trimNum(s string) string {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return strconv.FormatFloat(float64(int(f+0.5)), 'f', -1, 64)
	}
	return s
}

// ---- email ----

type tnMail struct {
	FromEmail string         `json:"fromemail"`
	FromName  string         `json:"fromname"`
	Server    string         `json:"outgoingserver"`
	Port      int            `json:"port"`
	Security  string         `json:"security"`
	SMTP      bool           `json:"smtp"`
	User      *string        `json:"user"`
	Pass      *string        `json:"pass"`
	OAuth     map[string]any `json:"oauth"`
}

type tnAlertService struct {
	ID         int            `json:"id"`
	Name       string         `json:"name"`
	Attributes map[string]any `json:"attributes"`
	Level      string         `json:"level"`
	Enabled    bool           `json:"enabled"`
}

func mailAlertService(c *web.Ctx) (*tnAlertService, error) {
	var rows []tnAlertService
	if err := c.Call("alertservice.query", &rows); err != nil {
		return nil, err
	}
	for i := range rows {
		if t, _ := rows[i].Attributes["type"].(string); t == "Mail" {
			return &rows[i], nil
		}
	}
	return nil, nil
}

// EmailView is the email settings page. It never carries the password.
type EmailView struct {
	Configured  bool   `json:"configured"`
	From        string `json:"from"`
	FromName    string `json:"from_name"`
	Server      string `json:"server"`
	Port        int    `json:"port"`
	Security    string `json:"security"`
	Auth        bool   `json:"auth"`
	User        string `json:"user"`
	HasPassword bool   `json:"has_password"`
	Provider    string `json:"provider"` // smtp, or gmail / outlook when set up with sign-in in TrueNAS
	SendTo      string `json:"send_to"`
	Level       string `json:"level"`
	AlertsOn    bool   `json:"alerts_on"`
	AdminEmail  string `json:"admin_email"`
}

func getEmail(c *web.Ctx) (any, error) {
	var m tnMail
	var svc *tnAlertService
	var admin *string
	var g group
	g.run("mail", func() error { return c.Call("mail.config", &m) })
	g.run("alertservice", func() error {
		var err error
		svc, err = mailAlertService(c)
		return err
	})
	g.run("admin", func() error { return c.Call("mail.local_administrator_email", &admin) })
	failed := g.wait()
	for _, f := range failed {
		if f == "mail" {
			return nil, web.Fail(502, "TrueNAS did not send its email settings. Try again.")
		}
	}
	v := EmailView{From: m.FromEmail, FromName: m.FromName, Server: m.Server, Port: m.Port, Security: m.Security,
		Auth: m.SMTP, Provider: "smtp", Level: "WARNING"}
	if m.User != nil {
		v.User = *m.User
	}
	v.HasPassword = m.Pass != nil && *m.Pass != ""
	if p, _ := m.OAuth["provider"].(string); p != "" {
		v.Provider = strings.ToLower(p)
	} else if len(m.OAuth) > 0 {
		v.Provider = "gmail"
	}
	v.Configured = v.Provider != "smtp" || (m.Server != "" && m.FromEmail != "")
	if svc != nil {
		v.SendTo, _ = svc.Attributes["email"].(string)
		v.Level, v.AlertsOn = svc.Level, svc.Enabled
	}
	if admin != nil {
		v.AdminEmail = *admin
	}
	return v, nil
}

var serverRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

// plainEmail checks one bare email address.
func plainEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && a.Name == ""
}

var alertLevels = map[string]bool{"INFO": true, "WARNING": true, "ERROR": true, "CRITICAL": true}

func putEmail(c *web.Ctx) (any, error) {
	var in struct {
		From      string `json:"from"`
		FromName  string `json:"from_name"`
		Server    string `json:"server"`
		Port      int    `json:"port"`
		Security  string `json:"security"`
		Auth      bool   `json:"auth"`
		User      string `json:"user"`
		Password  string `json:"password"`
		KeepOAuth bool   `json:"keep_oauth"`
		SendTo    string `json:"send_to"`
		Level     string `json:"level"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	in.From, in.Server, in.User, in.SendTo = strings.TrimSpace(in.From), strings.TrimSpace(in.Server), strings.TrimSpace(in.User), strings.TrimSpace(in.SendTo)
	if in.Level == "" {
		in.Level = "WARNING"
	}
	if !alertLevels[in.Level] {
		return nil, bad("Choose which alerts to email.")
	}
	if in.SendTo != "" && !plainEmail(in.SendTo) {
		return nil, bad("The address to send alerts to does not look like an email address.")
	}
	upd := map[string]any{"fromname": strings.TrimSpace(in.FromName)}
	if in.From != "" || !in.KeepOAuth {
		if !plainEmail(in.From) {
			return nil, bad("Enter the address emails come from, like nas@example.com.")
		}
		upd["fromemail"] = in.From
	}
	if !in.KeepOAuth {
		if in.Server == "" || !serverRE.MatchString(in.Server) {
			return nil, bad("Enter your mail provider's outgoing (SMTP) server, like smtp.gmail.com.")
		}
		if in.Port < 1 || in.Port > 65535 {
			return nil, bad("The port is a number between 1 and 65535. It is usually 587 (with TLS) or 465 (with SSL).")
		}
		switch in.Security {
		case "PLAIN", "SSL", "TLS":
		default:
			return nil, bad("Choose how to secure the connection.")
		}
		upd["outgoingserver"], upd["port"], upd["security"], upd["smtp"] = in.Server, in.Port, in.Security, in.Auth
		upd["oauth"] = nil
		if in.Auth {
			if in.User == "" {
				return nil, bad("Enter the user name for your mail account.")
			}
			upd["user"] = in.User
			if in.Password != "" {
				upd["pass"] = in.Password
			} else {
				var cur tnMail
				if err := c.Call("mail.config", &cur); err != nil {
					return nil, err
				}
				if cur.Pass == nil || *cur.Pass == "" {
					return nil, bad("Enter the password for your mail account.")
				}
			}
		}
	}
	if err := c.Call("mail.update", nil, upd); err != nil {
		return nil, err
	}
	svc, err := mailAlertService(c)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"name": "Email", "attributes": map[string]any{"type": "Mail", "email": in.SendTo},
		"level": in.Level, "enabled": in.SendTo != ""}
	switch {
	case svc != nil:
		body["name"] = svc.Name
		err = c.Call("alertservice.update", nil, svc.ID, body)
	case in.SendTo != "":
		err = c.Call("alertservice.create", nil, body)
	}
	if err != nil {
		return nil, err
	}
	return getEmail(c)
}

func testEmail(c *web.Ctx) (any, error) {
	var in struct {
		To string `json:"to"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	to := strings.TrimSpace(in.To)
	if to == "" {
		if svc, err := mailAlertService(c); err == nil && svc != nil {
			to, _ = svc.Attributes["email"].(string)
		}
	}
	if !plainEmail(to) {
		return nil, bad("Enter the address to send the test email to.")
	}
	var info tnInfo
	_ = c.Call("system.info", &info)
	msg := map[string]any{
		"subject": "Test email from your NAS",
		"text":    fmt.Sprintf("Hello! This is a test email from %s, sent from OpenHex. If you can read it, email alerts work.", info.Hostname),
		"to":      []string{to},
	}
	return c.StartJob("mail.send", msg, map[string]any{})
}
