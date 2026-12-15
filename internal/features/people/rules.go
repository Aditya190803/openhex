package people

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// This file holds the pure rules of the people area: what a valid username,
// full name, password, group name and SSH key look like (the same rules
// TrueNAS applies, explained in plain words), two-step sign-in codes, and
// who can open which shared folder.

// Username rules from TrueNAS (api/base/types/user.py validate_name): 1 to 32
// characters from the POSIX portable set, starting with a letter or "_".
var usernameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// Group names may also start with a digit or "." (GROUP_VALID_START).
var groupNameRE = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)

// CheckUsername explains what is wrong with a new username, or returns "".
// taken reports whether a user or group already has the name.
func CheckUsername(name string, taken func(string) string) string {
	switch {
	case name == "":
		return "Choose a username."
	case len(name) > 32:
		return "Keep the username to 32 characters or fewer."
	case name[0] == '-' || name[0] == '.':
		return "A username can't start with - or a dot."
	case name[0] >= '0' && name[0] <= '9':
		return "A username must start with a letter."
	case !usernameRE.MatchString(name):
		return "Use only letters, numbers and _ . - in a username, with no spaces."
	}
	if taken != nil {
		if what := taken(name); what != "" {
			return what
		}
	}
	return ""
}

// SuggestUsername turns a full name into a username that follows the rules:
// "Zoë van Dijk" -> "zoe". If the first name is taken it tries the first name
// with the last name's initial, then the full name, then adds numbers.
func SuggestUsername(fullName string, isTaken func(string) bool) string {
	words := []string{}
	for _, w := range strings.Fields(fullName) {
		if s := asciiWord(w); s != "" {
			words = append(words, s)
		}
	}
	if len(words) == 0 {
		return ""
	}
	cands := []string{words[0]}
	if len(words) > 1 {
		last := words[len(words)-1]
		cands = append(cands, words[0]+last[:1], words[0]+"."+last)
	}
	for i := range cands {
		if len(cands[i]) > 32 {
			cands[i] = cands[i][:32]
		}
		if cands[i][0] >= '0' && cands[i][0] <= '9' {
			cands[i] = "u" + cands[i]
		}
	}
	for _, c := range cands {
		if isTaken == nil || !isTaken(c) {
			return c
		}
	}
	base := cands[0]
	if len(base) > 29 {
		base = base[:29]
	}
	for n := 2; n < 1000; n++ {
		c := fmt.Sprintf("%s%d", base, n)
		if !isTaken(c) {
			return c
		}
	}
	return ""
}

// asciiWord lowercases a word and drops accents and anything not allowed.
func asciiWord(w string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(w) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		default:
			for from, to := range accents {
				if strings.ContainsRune(from, r) {
					b.WriteString(to)
					break
				}
			}
		}
	}
	return b.String()
}

// accents maps common accented letters to plain ones (no x/text dependency).
var accents = map[string]string{
	"àáâãäåāăą": "a", "æ": "ae", "çćĉċč": "c", "ďđð": "d", "èéêëēĕėęě": "e", "ĝğġģ": "g", "ĥħ": "h",
	"ìíîïĩīĭįı": "i", "ĵ": "j", "ķ": "k", "ĺļľŀł": "l", "ñńņňŉ": "n", "òóôõöøōŏő": "o", "œ": "oe",
	"ŕŗř": "r", "śŝşšș": "s", "ß": "ss", "ţťŧț": "t", "þ": "th", "ùúûüũūŭůűų": "u", "ŵ": "w",
	"ýÿŷ": "y", "źżž": "z",
}

// CheckFullName mirrors TrueNAS: required, at most 120 characters, no ":" or line breaks.
func CheckFullName(name string) string {
	switch {
	case strings.TrimSpace(name) == "":
		return "Enter the person's name."
	case len(name) > 120:
		return "Keep the name to 120 characters or fewer."
	case strings.ContainsAny(name, ":\n\r"):
		return "The name can't contain a colon (:) or a line break."
	}
	return ""
}

// CheckEmail accepts an empty address or one plain address.
func CheckEmail(email string) string {
	if email == "" {
		return ""
	}
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || !strings.Contains(email[strings.LastIndex(email, "@")+1:], ".") {
		return "That email address doesn't look right. It should look like name@example.com."
	}
	return ""
}

var commonPasswords = map[string]bool{
	"password": true, "password1": true, "password123": true, "12345678": true, "123456789": true,
	"1234567890": true, "qwertyuiop": true, "qwerty123": true, "iloveyou": true, "11111111": true,
	"truenas": true, "truenas123": true, "openhex": true, "letmein1": true, "welcome1": true,
	"admin123": true, "changeme": true, "abc12345": true, "00000000": true, "football": true,
}

// CheckPassword returns why a new password can't be used, or "".
func CheckPassword(pw, username string) string {
	switch {
	case pw == "":
		return "Enter a password."
	case len([]rune(pw)) < 8:
		return "Use at least 8 characters for the password."
	case len(pw) > 256:
		return "That password is too long."
	case strings.TrimSpace(pw) != pw:
		return "The password can't start or end with a space."
	case commonPasswords[strings.ToLower(pw)]:
		return "That password is one of the first ones people try when guessing. Pick another, or press Generate one."
	case username != "" && strings.EqualFold(pw, username):
		return "The password can't be the same as the username."
	}
	return ""
}

// CheckGroupName explains what is wrong with a new group name, or returns "".
func CheckGroupName(name string, taken func(string) string) string {
	switch {
	case name == "":
		return "Give the group a name."
	case len(name) > 32:
		return "Keep the group name to 32 characters or fewer."
	case name[0] == '-':
		return "A group name can't start with -."
	case !groupNameRE.MatchString(name):
		return "Use only letters, numbers and _ . - in a group name, with no spaces."
	}
	if taken != nil {
		if what := taken(name); what != "" {
			return what
		}
	}
	return ""
}

var sshKeyTypes = []string{"ssh-rsa", "ssh-ed25519", "ssh-dss", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384",
	"ecdsa-sha2-nistp521", "sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com"}

// CleanSSHKeys tidies pasted public keys (one per line) and checks that each
// line looks like an OpenSSH public key. TrueNAS checks them fully.
func CleanSSHKeys(in string) (string, string) {
	lines := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(in, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if strings.Contains(l, "PRIVATE KEY") {
			return "", "That is a private key. Paste the public key instead (the file that ends in .pub). Never share the private key."
		}
		f := strings.Fields(l)
		ok := false
		for i := 0; i < len(f)-1 && i < 4 && !ok; i++ { // options may come first
			for _, t := range sshKeyTypes {
				if f[i] == t && len(f[i+1]) >= 40 {
					ok = true
				}
			}
		}
		if !ok {
			return "", "That doesn't look like an SSH public key. It should start with ssh-ed25519, ssh-rsa or ecdsa-, followed by a long code."
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n"), ""
}

// ---- two-step sign-in ----

// SecretFromURI pulls the base32 secret out of an otpauth:// provisioning URI.
func SecretFromURI(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "otpauth" {
		return ""
	}
	return strings.ToUpper(u.Query().Get("secret"))
}

func decodeSecret(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(secret))
	s = strings.TrimRight(s, "=")
	return base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
}

// TOTP computes the RFC 6238 code for a time, as authenticator apps do.
func TOTP(secret string, digits, interval int, t time.Time) (string, error) {
	key, err := decodeSecret(secret)
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("bad secret")
	}
	if digits < 6 || digits > 8 {
		digits = 6
	}
	if interval <= 0 {
		interval = 30
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(t.Unix()/int64(interval)))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, v%mod), nil
}

// VerifyTOTP accepts the code for now and one step either side, to allow
// for a phone clock that is slightly off.
func VerifyTOTP(secret, code string, digits, interval int, now time.Time) bool {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if interval <= 0 {
		interval = 30
	}
	for _, step := range []int{0, -1, 1} {
		want, err := TOTP(secret, digits, interval, now.Add(time.Duration(step*interval)*time.Second))
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

// ---- shared folder access ----

// ShareACE is one entry of an SMB share's access list (sharing.smb.getacl).
type ShareACE struct {
	Perm  string  `json:"ae_perm"` // FULL, CHANGE, READ
	Type  string  `json:"ae_type"` // ALLOWED, DENIED
	SID   *string `json:"ae_who_sid"`
	WhoID *struct {
		Type string `json:"id_type"` // USER, GROUP
		ID   int    `json:"id"`
	} `json:"ae_who_id"`
	Who *string `json:"ae_who_str"`
}

// Identity is what decides whether a share's access list includes someone.
type Identity struct {
	Username   string
	UID        int
	SID        string
	GIDs       []int
	GroupNames []string
	GroupSIDs  []string
}

const (
	sidEveryone     = "S-1-1-0"
	sidBuiltinUsers = "S-1-5-32-545"
)

var permRank = map[string]int{"READ": 1, "CHANGE": 2, "FULL": 3}

// ShareAccess works out what the access list of one share lets a person do:
// "" (nothing), "READ", "CHANGE" or "FULL". A matching DENIED entry wins.
// This is only the share's own list; folder permissions can narrow it further.
func ShareAccess(id Identity, acl []ShareACE) string {
	best := ""
	for _, e := range acl {
		if !id.matches(e) {
			continue
		}
		if strings.EqualFold(e.Type, "DENIED") {
			return ""
		}
		p := strings.ToUpper(e.Perm)
		if permRank[p] > permRank[best] {
			best = p
		}
	}
	return best
}

func (id Identity) matches(e ShareACE) bool {
	if e.SID != nil && *e.SID != "" {
		s := strings.ToUpper(*e.SID)
		if s == sidEveryone || s == sidBuiltinUsers || (id.SID != "" && s == strings.ToUpper(id.SID)) {
			return true
		}
		for _, g := range id.GroupSIDs {
			if s == strings.ToUpper(g) {
				return true
			}
		}
	}
	if e.WhoID != nil {
		switch strings.ToUpper(e.WhoID.Type) {
		case "USER":
			if e.WhoID.ID == id.UID {
				return true
			}
		case "GROUP":
			for _, g := range id.GIDs {
				if g == e.WhoID.ID {
					return true
				}
			}
		}
	}
	if e.Who != nil && *e.Who != "" {
		w := *e.Who
		if i := strings.LastIndexAny(w, `\/`); i >= 0 {
			w = w[i+1:]
		}
		if strings.EqualFold(w, "everyone") || strings.EqualFold(w, id.Username) {
			return true
		}
		for _, g := range id.GroupNames {
			if strings.EqualFold(w, g) {
				return true
			}
		}
	}
	return false
}
