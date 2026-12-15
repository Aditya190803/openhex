package system

import (
	"fmt"
	"net/mail"
	"regexp"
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
