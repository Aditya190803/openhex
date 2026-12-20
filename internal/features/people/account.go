package people

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"
)

// My own password and two-step sign-in.
//
// Changing either needs the current password (and the current code when the
// account already asks for one), checked by TrueNAS and slowed down by
// web.RateLimit, so a stolen browser session alone cannot take over the
// account's second factor or guess its password.
//
// Setting up two-step sign-in, and why it is in this order. TrueNAS has one
// call that hands out a two-step secret, user.renew_2fa_secret, and it
// stores the new secret at once (plugins/account_/2fa.py); there is no call
// to make a secret, check a code against it and only then keep it, and no
// call to set a secret that OpenHex made. TrueNAS's own web interface does
// the same: confirm, renew, then show the QR code. So OpenHex:
//  1. checks the current password (and current code) first;
//  2. renews, and keeps the secret TrueNAS handed back on the server, tied
//     to this browser session, for 30 minutes;
//  3. checks the code from the app against that kept secret, never against
//     one the browser sends;
//  4. on Cancel, turns two-step sign-in off again if the account did not
//     have it before (user.unset_2fa_secret, which needs an administrator);
//     otherwise the old codes are gone, as the setup dialog says up front.

const setupTTL = 30 * time.Minute

type pendingSetup struct {
	user     string
	secret   string
	digits   int
	interval int
	had      bool // two-step sign-in was set up before this setup started
	expires  time.Time
}

var (
	pendingMu sync.Mutex
	// pending is keyed by the browser session's own TrueNAS connection.
	pending = map[*truenas.Client]*pendingSetup{}
)

func putPending(c *web.Ctx, p *pendingSetup) {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	now := time.Now()
	for k, v := range pending {
		if now.After(v.expires) || k.Closed() {
			delete(pending, k)
		}
	}
	pending[c.TN] = p
}

// takePending returns this session's setup; with remove it also forgets it.
func takePending(c *web.Ctx, remove bool) *pendingSetup {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	p := pending[c.TN]
	if p == nil || p.user != c.User || time.Now().After(p.expires) {
		delete(pending, c.TN)
		return nil
	}
	if remove {
		delete(pending, c.TN)
	}
	return p
}

// decodeOptional reads a JSON body that may be missing.
func decodeOptional(c *web.Ctx, v any) error {
	if c.R.ContentLength == 0 {
		return nil
	}
	return c.Decode(v)
}

// reauth checks the signed-in person's current password, and their current
// code when their account asks for one, by signing in again on their own
// TrueNAS connection. TrueNAS allows auth.login_ex on a connection that is
// already signed in: on success it swaps in the new credentials for the same
// account (SessionManager.login in plugins/auth.py); a wrong password
// answers AUTH_ERR and leaves the session as it was. Wrong answers count
// toward web.RateLimit's "password" limit, the same one the password change
// uses.
func reauth(c *web.Ctx, password, code string) error {
	if password == "" {
		return web.Fail(http.StatusBadRequest, "Enter your current password.")
	}
	a, err := web.RateLimit(c, "password")
	if err != nil {
		return err
	}
	defer a.Done()
	var r struct {
		ResponseType string `json:"response_type"`
	}
	if err := c.Call("auth.login_ex", &r, map[string]any{"mechanism": "PASSWORD_PLAIN", "username": c.User, "password": password}); err != nil {
		return err
	}
	switch r.ResponseType {
	case "SUCCESS":
		a.Success()
		return nil
	case "OTP_REQUIRED":
		code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
		if code == "" {
			// The password was right; this is not a wrong guess.
			return web.Fail(http.StatusBadRequest, "Enter the code from your authenticator app too.")
		}
		if err := c.Call("auth.login_ex_continue", &r, map[string]any{"mechanism": "OTP_TOKEN", "otp_token": code}); err != nil {
			return err
		}
		if r.ResponseType != "SUCCESS" {
			a.Fail()
			return web.Fail(http.StatusBadRequest, "That code did not work. Enter the newest code from your authenticator app.")
		}
		a.Success()
		return nil
	case "EXPIRED":
		return web.Fail(http.StatusBadRequest, "Your password has expired. Change it first.")
	}
	a.Fail()
	return web.Fail(http.StatusBadRequest, "Your current password is not right.")
}

func changeMyPassword(c *web.Ctx) (any, error) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if in.Current == "" {
		return nil, web.Fail(http.StatusBadRequest, "Enter your current password.")
	}
	if msg := CheckPassword(in.New, c.User); msg != "" {
		return nil, web.Fail(http.StatusBadRequest, msg)
	}
	if in.New == in.Current {
		return nil, web.Fail(http.StatusBadRequest, "The new password is the same as the current one.")
	}
	a, err := web.RateLimit(c, "password")
	if err != nil {
		return nil, err
	}
	defer a.Done()
	err = c.Call("user.set_password", nil, map[string]any{"username": c.User, "old_password": in.Current, "new_password": in.New})
	if err != nil {
		if strings.Contains(err.Error(), "failed to validate password") {
			a.Fail()
			return nil, web.Fail(http.StatusBadRequest, "Your current password is not right.")
		}
		return nil, err
	}
	a.Success()
	// Anyone else signed in as this account (on another browser) has to
	// sign in again with the new password.
	c.EndOtherSessions()
	return map[string]any{"ok": true}, nil
}

func startTwoFactor(c *web.Ctx) (any, error) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeOptional(c, &in); err != nil {
		return nil, err
	}
	me, _, err := myInfo(c)
	if err != nil {
		return nil, err
	}
	had := myTwoFactor(c, me)
	if err := reauth(c, in.Password, in.Code); err != nil {
		return nil, err
	}
	var out struct {
		Config struct {
			URI      *string `json:"provisioning_uri"`
			Interval int     `json:"interval"`
			Digits   int     `json:"otp_digits"`
		} `json:"twofactor_config"`
	}
	if err := c.Call("user.renew_2fa_secret", &out, c.User, map[string]any{"otp_digits": 6, "interval": 30}); err != nil {
		return nil, err
	}
	uri := deref(out.Config.URI)
	secret := SecretFromURI(uri)
	if secret == "" {
		return nil, web.Fail(http.StatusBadGateway, "TrueNAS did not hand back a code to set up. Try again.")
	}
	if out.Config.Digits == 0 {
		out.Config.Digits = 6
	}
	if out.Config.Interval == 0 {
		out.Config.Interval = 30
	}
	putPending(c, &pendingSetup{user: c.User, secret: secret, digits: out.Config.Digits, interval: out.Config.Interval,
		had: had, expires: time.Now().Add(setupTTL)})
	return map[string]any{"uri": uri, "secret": secret, "digits": out.Config.Digits, "interval": out.Config.Interval}, nil
}

func verifyTwoFactor(c *web.Ctx) (any, error) {
	var in struct {
		Code    string `json:"code"`
		Require bool   `json:"require"`
		// Older pages also sent these back. They are ignored: the code is
		// checked against the secret TrueNAS handed this session.
		Secret   string `json:"secret"`
		Digits   int    `json:"digits"`
		Interval int    `json:"interval"`
	}
	if err := c.Decode(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Code) == "" {
		return nil, web.Fail(http.StatusBadRequest, "Enter the code your authenticator app shows.")
	}
	p := takePending(c, false)
	if p == nil {
		return nil, web.Fail(http.StatusBadRequest, "This setup has timed out or was started in another window. Start it again.")
	}
	a, err := web.RateLimit(c, "twofactor-setup")
	if err != nil {
		return nil, err
	}
	defer a.Done()
	if !VerifyTOTP(p.secret, in.Code, p.digits, p.interval, time.Now()) {
		a.Fail()
		return nil, web.Fail(http.StatusBadRequest, "That code did not match. Check that your phone's clock is right and enter the newest code.")
	}
	a.Success()
	takePending(c, true)
	_, admin, err := myInfo(c)
	if err != nil {
		return nil, err
	}
	req := nasRequiresTwoFactor(c)
	if in.Require && admin && req != nil && !*req {
		if err := c.Call("auth.twofactor.update", nil, map[string]any{"enabled": true}); err != nil {
			return nil, err
		}
		t := true
		req = &t
	}
	return map[string]any{"ok": true, "nas_requires": req}, nil
}

// cancelTwoFactor ends a setup that was not finished. If the account had no
// two-step sign-in before, it is turned off again (when the account may do
// that); "off" says whether two-step sign-in is now off.
func cancelTwoFactor(c *web.Ctx) (any, error) {
	p := takePending(c, true)
	if p == nil {
		return map[string]any{"ok": true, "off": false, "had": false}, nil
	}
	if p.had {
		return map[string]any{"ok": true, "off": false, "had": true}, nil
	}
	if err := c.Call("user.unset_2fa_secret", nil, c.User); err != nil {
		if isDenied(err) {
			return map[string]any{"ok": true, "off": false, "had": false}, nil
		}
		return nil, err
	}
	return map[string]any{"ok": true, "off": true, "had": false}, nil
}

func turnOffTwoFactor(c *web.Ctx) (any, error) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeOptional(c, &in); err != nil {
		return nil, err
	}
	_, admin, err := myInfo(c)
	if err != nil {
		return nil, err
	}
	if !admin {
		return nil, web.Fail(http.StatusForbidden, "Only an administrator can turn off two-step sign-in. Ask one to do it for you.")
	}
	if err := reauth(c, in.Password, in.Code); err != nil {
		return nil, err
	}
	if err := c.Call("user.unset_2fa_secret", nil, c.User); err != nil {
		if isDenied(err) {
			return nil, web.Fail(http.StatusForbidden, "Only an administrator can turn off two-step sign-in. Ask one to do it for you.")
		}
		return nil, err
	}
	takePending(c, true)
	return map[string]any{"ok": true}, nil
}
