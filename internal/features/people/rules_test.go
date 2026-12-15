package people

import (
	"strings"
	"testing"
	"time"
)

func TestCheckUsername(t *testing.T) {
	taken := func(n string) string {
		if n == "jamie" {
			return "taken"
		}
		return ""
	}
	good := []string{"anna", "_svc", "a.b-c_d", "Anna2", strings.Repeat("a", 32)}
	bad := []string{"", "-x", ".x", "1abc", "has space", "zoë", "a/b", strings.Repeat("a", 33), "jamie"}
	for _, n := range good {
		if msg := CheckUsername(n, taken); msg != "" {
			t.Errorf("%q: unexpected problem %q", n, msg)
		}
	}
	for _, n := range bad {
		if CheckUsername(n, taken) == "" {
			t.Errorf("%q: accepted", n)
		}
	}
}

func TestSuggestUsername(t *testing.T) {
	taken := map[string]bool{"jamie": true, "jamier": true}
	isTaken := func(s string) bool { return taken[s] }
	cases := map[string]string{
		"Zoë van Dijk":     "zoe",
		"Jamie Rivera":     "jamie.rivera",
		"  ":               "",
		"José":             "jose",
		"2Pac Shakur":      "u2pac",
		"Ærøskøbing Smith": "aeroskobing",
		"李":                "",
	}
	for in, want := range cases {
		if got := SuggestUsername(in, isTaken); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := SuggestUsername("Jamie", isTaken); got != "jamie2" {
		t.Errorf("numbered suggestion: %q", got)
	}
	for in := range cases {
		if s := SuggestUsername(in, isTaken); s != "" && CheckUsername(s, nil) != "" {
			t.Errorf("suggestion %q for %q breaks the rules", s, in)
		}
	}
}

func TestCheckFullNameEmailPassword(t *testing.T) {
	if CheckFullName("Ann:B") == "" || CheckFullName("") == "" || CheckFullName("a\nb") == "" || CheckFullName("Ann B") != "" {
		t.Error("full name rules")
	}
	if CheckEmail("") != "" || CheckEmail("a@b.co") != "" || CheckEmail("nope") == "" || CheckEmail("a@b") == "" || CheckEmail("Ann <a@b.co>") == "" {
		t.Error("email rules")
	}
	if CheckPassword("short", "") == "" || CheckPassword("password", "") == "" || CheckPassword("annabelle", "annabelle") == "" ||
		CheckPassword(" padded pass ", "") == "" || CheckPassword("correct horse battery", "ann") != "" {
		t.Error("password rules")
	}
	if CheckGroupName("family", nil) != "" || CheckGroupName("1st.floor", nil) != "" || CheckGroupName("-x", nil) == "" || CheckGroupName("a b", nil) == "" {
		t.Error("group rules")
	}
}

func TestCleanSSHKeys(t *testing.T) {
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGq1x2y3z4w5v6u7t8s9r0q1p2o3n4m5l6k7j8i9h0g anna@laptop"
	got, msg := CleanSSHKeys("\r\n  " + key + "  \n\n# comment\n")
	if msg != "" || got != key {
		t.Fatalf("got %q %q", got, msg)
	}
	if _, msg := CleanSSHKeys("hello world"); msg == "" {
		t.Error("accepted junk")
	}
	if _, msg := CleanSSHKeys("-----BEGIN OPENSSH PRIVATE KEY-----"); !strings.Contains(msg, "private") {
		t.Error("private key not called out")
	}
	if got, msg := CleanSSHKeys(""); got != "" || msg != "" {
		t.Error("empty should clear")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 test vector (SHA1, secret "12345678901234567890").
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	code, err := TOTP(secret, 8, 30, time.Unix(59, 0))
	if err != nil || code != "94287082" {
		t.Fatalf("got %q %v", code, err)
	}
	now := time.Unix(1111111109, 0)
	if c, _ := TOTP(secret, 8, 30, now); c != "07081804" {
		t.Fatalf("vector 2: %q", c)
	}
	six, _ := TOTP(secret, 6, 30, now)
	if !VerifyTOTP(secret, six, 6, 30, now) || !VerifyTOTP(strings.ToLower(secret), " "+six+" ", 6, 30, now.Add(25*time.Second)) {
		t.Error("valid code refused")
	}
	if VerifyTOTP(secret, six, 6, 30, now.Add(5*time.Minute)) || VerifyTOTP(secret, "", 6, 30, now) || VerifyTOTP("!!", six, 6, 30, now) {
		t.Error("bad code accepted")
	}
	if SecretFromURI("otpauth://totp/TrueNAS:a%40b?secret=abc234&issuer=TrueNAS") != "ABC234" || SecretFromURI("https://x?secret=a") != "" {
		t.Error("secret from uri")
	}
}

func TestShareAccess(t *testing.T) {
	s := func(v string) *string { return &v }
	id := Identity{Username: "anna", UID: 3001, GIDs: []int{3001, 3005}, GroupNames: []string{"anna", "family"}}
	everyone := []ShareACE{{Perm: "FULL", Type: "ALLOWED", SID: s(sidEveryone)}}
	if ShareAccess(id, everyone) != "FULL" {
		t.Error("everyone")
	}
	byGroup := []ShareACE{{Perm: "READ", Type: "ALLOWED", Who: s(`TRUENAS\family`)}}
	if ShareAccess(id, byGroup) != "READ" {
		t.Error("group by name")
	}
	byUID := []ShareACE{{Perm: "CHANGE", Type: "ALLOWED"}}
	byUID[0].WhoID = &struct {
		Type string `json:"id_type"`
		ID   int    `json:"id"`
	}{"USER", 3001}
	if ShareAccess(id, byUID) != "CHANGE" {
		t.Error("user by uid")
	}
	denied := append(append([]ShareACE{}, everyone...), ShareACE{Perm: "FULL", Type: "DENIED", Who: s("anna")})
	if ShareAccess(id, denied) != "" {
		t.Error("deny should win")
	}
	other := []ShareACE{{Perm: "FULL", Type: "ALLOWED", Who: s("bob")}}
	if ShareAccess(id, other) != "" {
		t.Error("someone else's entry matched")
	}
	best := []ShareACE{{Perm: "READ", Type: "ALLOWED", SID: s(sidEveryone)}, {Perm: "FULL", Type: "ALLOWED", Who: s("family")}}
	if ShareAccess(id, best) != "FULL" {
		t.Error("highest permission")
	}
}
