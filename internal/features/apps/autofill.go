package apps

// Filling in the install answers people should never have to type: keys and
// passwords the app makes up for itself, the address the app is opened at,
// the admin user name, the person's email, database names. What is left is
// what only the person can know (a key from another service, a domain name),
// and that is the short `ask` list the install sheet shows.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// What OpenHex fills in for a field (Field.Auto).
const (
	AutoSecret   = "secret"   // a key or password the app makes up for itself
	AutoURL      = "url"      // the app's own web address, http://nas:port
	AutoHost     = "host"     // the NAS's address, without scheme or port
	AutoHostPort = "hostport" // the NAS's address and the app's port, without scheme
	AutoUser     = "user"     // the first admin's user name
	AutoEmail    = "email"    // the signed-in person's email
	AutoName     = "name"     // a name only the app uses (database, runner, job): the app's name
)

// secretSpec says how to make up a value that the schema accepts.
type secretSpec struct {
	Format string // chars, hex, base64, laravel
	Len    int    // characters (chars, hex)
	Bytes  int    // random bytes (base64, laravel)
	Prefix string // a literal prefix, such as "sk-"
	// Mixed: the value must hold upper and lower case letters, a digit and a symbol.
	Mixed bool
	// NoPad: base64 without the trailing "=".
	NoPad bool
}

var mixedRE = regexp.MustCompile(`(?i)(special char|neither a letter nor a digit|symbol|non-alphanumeric|uppercase, lowercase)`)
var noPadRE = regexp.MustCompile("(?i)remove (any )?(the )?trailing `?=`?")
var notGeneratedRE = regexp.MustCompile(`(?i)(argon2|bcrypt|\bphc\b|password hash|\bhash of\b|public key|private key|pem\b|-----begin)`)

var (
	// Names of values that come from another service or from the person.
	externalNameRE = regexp.MustCompile(`(?i)(tmdb|debrid|tailscale|plex|immich|firefly|seerr|radarr|sonarr|lidarr|readarr|prowlarr|igdb|twitch|spotify|google|openai|anthropic|openrouter|groq|grok|mistral|dashscope|zai_|hf_|hugging|truenas|cloudflare|factorio|myjd|soulseek|hardcover|mobygames|retroachievements|steamgriddb|omni|onepassword|stalwart|minio|aistor|pangolin|newt_(id|secret)|wallet|licen[cs]e|pairing|claim|adoption|peer_code|setup_key|tunnel|mesh_token|registration|runner_uuid|oauth|client_id|client_secret|bitcoind_rpc|smtp|imap|default_host|iconik|auth_key|agent_token|service_account|credentials|firefly|jellyfin_api|emby|navidrome_|discord|telegram|slack|github|gitlab|aws_|s3_|b2_|dropbox|steam|nvidia|vapid)`)
	// Descriptions that say the value comes from somewhere else.
	externalDescRE = regexp.MustCompile(`(?i)(\byour (own )?[\w.-]+( [\w.-]+)? (account|api key|token|key|license|licence|user(name)?)\b|\byour (private|personal)\b|provided by|as provided|issued by|\bcreate (one|this|it|a key|a token|an? [\w-]+( [\w-]+)?) (in|at|under|on|from)\b|\bgenerate (it|one|an? [\w-]+( [\w-]+)?) (in|at|on|from|for)\b|\bfound (under|in)\b|\bget (one|a license|your|it|an? (free )?(key|token|license))\b|\bobtain\b|\bcopy (the|it|this)\b|\bit shows\b|of the [\w.-]+ (instance|server|manager) to\b|of the [\w.-]+ to connect to\b|\b(server|instance|service) to connect to\b|\bto connect to (the|your|an?) [\w.-]+ (server|instance)|connects? this\b|instance to use\b|\b(login|log in|sign in) to [\w ]*instance\b|\bsign up\b|\bpublic ip\b|\bddns\b|\bexternal ip\b|\bpaste\b|\bcontent of the\b)`)
	// Descriptions that say how to make the value up: it is the app's own.
	ownHintRE = regexp.MustCompile(`(?i)(random|openssl rand|\bgenerate (a|one|with|using|it with)\b|at least \d+ characters|exactly \d+ characters|\d+[- ]character|\bclients? (must )?(send|use)\b|\bheader\b)`)
	// Tokens and API keys usually come from another service; these are the app's own.
	tokenNameRE    = regexp.MustCompile(`(?i)(token|api_?key)$`)
	ownTokenNameRE = regexp.MustCompile(`(?i)^(admin_token|gateway_token|gateway_key|login_token|bootstrap_token|terminal_api_key|setup_token|viewer_token)$`)
	selfDescRE     = regexp.MustCompile(`(?i)(will be accessible|be accessible (from|at)|\byou open\b|\busers open\b|\bpeople open\b|\baccessed (by|at|from)\b|you use to (access|reach|open)|to reach [\w-]+\b|where [\w-]+ will be)`)
	// Names of keys and passwords an app uses for itself.
	ownNameRE = regexp.MustCompile(`(?i)(password|passwd|_pass$|^pass$|secret|salt|seed|pepper|encrypt|app_key|master_key|session_key|sig_key|signing|jwt|hmac|cookie|passkey|admin_token|gateway_(key|token)|login_token|companion_key|files_key|bootstrap_token|terminal_api_key|access_token_salt|data_key|private_key|api_key|_key$|_token$)`)

	selfURLRE  = regexp.MustCompile(`(?i)^((app|base|public|site|root|frontend|backend|api|external|server|nextauth|server_public|web_public|web|admin|proxy|console|application)_?ur[il]|baseurl)$`)
	urlsDictRE = regexp.MustCompile(`(?i)(^|\.)urls\.(frontend|backend|admin|app_bundle|api|web)$`)
	hostNameRE = regexp.MustCompile(`(?i)^(hostname|host|server_name|web_host|webserver_hostname|public_host|central_fqdn|lan_ip|server_ip|host_ip|nas_ip)$`)
	userNameRE = regexp.MustCompile(`(?i)^(default_|initial_|bootstrap_|basic_auth_|first_|dashboard_|web_|ui_|login_)?(admin_?(user(name)?|name)|user(name)?|auth_user|root_user|superuser)$`)
	emailRE    = regexp.MustCompile(`(?i)(^|_)e?mail$`)
	dbNameRE   = regexp.MustCompile(`(?i)^(database|db_name|database_name|db)$`)
	ownNameKRE = regexp.MustCompile(`(?i)^(runner|agent|job|device|node|instance|myjd)_name$`)

	// The value must be served over HTTPS behind a proxy or be a real domain name.
	needsHTTPSRE  = regexp.MustCompile(`(?i)(must be https|protocol must (be )?https|exact https origin|https address of your reverse proxy|the https address of|only https)`)
	needsDomainRE = regexp.MustCompile(`(?i)(fully qualified domain|\bfqdn\b|the domain name|a domain name|must be a domain|must be different from)`)
	orIPRE        = regexp.MustCompile(`(?i)(or (an? )?ip\b|or ip address|or the ip|hostname or ip|ip or)`)
	noSchemeRE    = regexp.MustCompile(`(?i)(without (the )?(http|protocol|scheme)|do not include (the )?(http|protocol|scheme)|not include http|only host:port|without http)`)
	noPortRE      = regexp.MustCompile(`(?i)(or the port|no port|without (the )?port|not include .*port)`)
	hostPortRE    = regexp.MustCompile(`(?i)(host:port|hostname:port|ip:port)`)
	trailSlashRE  = regexp.MustCompile(`(?i)(with a trailing slash|must end with (a )?/|end with a slash)`)

	opensslHexRE = regexp.MustCompile(`(?i)openssl rand -hex (\d+)`)
	opensslB64RE = regexp.MustCompile(`(?i)openssl rand -base64 (\d+)`)
	bytesB64RE   = regexp.MustCompile(`(?i)(\d+)[- ]?(random )?bytes?\b[^.]*base64|base64[^.]*\b(\d+)[- ]?(random )?bytes?\b`)
	hexLenRE     = regexp.MustCompile(`(?i)(\d+)[- ]character hex`)
	atLeastRE    = regexp.MustCompile(`(?i)at least (\d+) characters`)
	exactlyRE    = regexp.MustCompile(`(?i)exactly (\d+) characters`)
	prefixRE     = regexp.MustCompile(`^\^([A-Za-z0-9_-]+)(\.|\[|\(|\\)`)
	linkRE       = regexp.MustCompile(`https?://[^\s<>()"'` + "`" + `]+`)
	exampleRE    = regexp.MustCompile(`(?i)(example\.|server\.ip|server-ip|your[.-]|\b(192\.168|10\.\d+|172\.(1[6-9]|2\d|3[01]))\.|localhost|truenas\.local|\.lan\b|\.home\b|hostname:port|sub\.domain|domain\.(tld|com))`)
)

func lastSeg(p string) string { return p[strings.LastIndex(p, ".")+1:] }

// otherServerRE finds "the address of the Tdarr server", "your Plex instance".
var otherServerRE = regexp.MustCompile(`(?i)(?:(?:address|ip(?: address)?|url|host(?:name)?|port(?: number)?) of (?:the|your)|\byour) ([\w.-]+(?: [\w.-]+)?) (?:server|instance)\b`)

func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return -1
	}, s)
}

// isExternal reports whether a field's value comes from another service or a
// person, going by its name, label and description.
func isExternal(q Question, p string) bool {
	name := lastSeg(p)
	desc := plainText(q.Description)
	label := q.Label
	if externalNameRE.MatchString(name) || externalDescRE.MatchString(desc) {
		return true
	}
	// A dict named after another service: mqtt.user, smtp.password.
	if parts := strings.Split(p, "."); len(parts) > 2 {
		for _, seg := range parts[1 : len(parts)-1] {
			if seg == "credentials" {
				continue // the app's own root credentials, as AIStor keeps them
			}
			if externalNameRE.MatchString(seg) || regexp.MustCompile(`(?i)^(mqtt|ldap|smtp|email|mail|oidc|sso|s3|upstream|remote|usenet|nntp|indexer|proxy)$`).MatchString(seg) {
				return true
			}
		}
	}
	// "the address of the Tdarr server" is another app; "the base URL of the
	// Omnom instance" in Omnom's own form is not.
	app := squash(strings.Split(p, ".")[0])
	for _, m := range otherServerRE.FindAllStringSubmatch(desc, -1) {
		other := squash(m[1])
		if other != "" && app != "" && !strings.Contains(other, app) && !strings.Contains(app, other) {
			return true
		}
	}
	// "Factorio.com Username", "Your Soulseek network username" (but "Your
	// server admin password" and "Your local IP address" are this app's and this NAS's).
	if regexp.MustCompile(`(?i)\.(com|org|io|net)\b`).MatchString(label) {
		return true
	}
	low := strings.ToLower(desc)
	if strings.HasPrefix(low, "your ") && !regexp.MustCompile(`(?i)(password|passwd|pass$)`).MatchString(name) &&
		!regexp.MustCompile(`(?i)(local|private|lan)\b`).MatchString(low) {
		return true
	}
	return false
}

// classify decides what OpenHex fills in for a required field with no
// default, or "" when the person must answer it.
func classify(q Question, fl *Field) string {
	name := lastSeg(fl.Path)
	desc := plainText(q.Description)
	s := q.Schema
	if fl.Kind == "select" || fl.Kind == "toggle" || fl.Kind == "number" || fl.Kind == "list" {
		return ""
	}
	if s.Type != "string" && s.Type != "uri" && s.Type != "text" && s.Type != "ipaddr" {
		return ""
	}
	switch {
	case emailRE.MatchString(name):
		return AutoEmail
	case selfURLRE.MatchString(name) || urlsDictRE.MatchString(fl.Path) ||
		regexp.MustCompile(`(?i)^(url|uri|address|domain_name|web_address)$`).MatchString(name) && selfDescRE.MatchString(desc):
		if isExternal(q, fl.Path) || needsHTTPSRE.MatchString(desc) || needsDomainRE.MatchString(desc) && !orIPRE.MatchString(desc) {
			return ""
		}
		if noSchemeRE.MatchString(desc) {
			if noPortRE.MatchString(desc) {
				return AutoHost
			}
			return AutoHostPort
		}
		return AutoURL
	case hostNameRE.MatchString(name):
		if isExternal(q, fl.Path) || needsDomainRE.MatchString(desc) {
			return ""
		}
		if hostPortRE.MatchString(desc) {
			return AutoHostPort
		}
		return AutoHost
	case userNameRE.MatchString(name) || name == "access_key" && regexp.MustCompile(`(?i)(account|user)`).MatchString(q.Label):
		if isExternal(q, fl.Path) {
			return ""
		}
		return AutoUser
	case dbNameRE.MatchString(name) || ownNameKRE.MatchString(name):
		return AutoName
	}
	if !s.Private || s.Type != "string" {
		return ""
	}
	if notGeneratedRE.MatchString(desc) || strings.Contains(strings.ToLower(name), "hash") {
		return "" // a hash or key pair of something only the person has
	}
	if isExternal(q, fl.Path) && !(ownHintRE.MatchString(desc) && !externalDescRE.MatchString(desc) && !externalNameRE.MatchString(name)) {
		return ""
	}
	if !ownNameRE.MatchString(name) && !ownHintRE.MatchString(desc) {
		return ""
	}
	if tokenNameRE.MatchString(name) && !ownTokenNameRE.MatchString(name) && !ownHintRE.MatchString(desc) &&
		!regexp.MustCompile(`(?i)(master|encryption|secret|app|session|sig|files|companion|private|signing)_?key$`).MatchString(name) {
		return "" // a token or API key, most likely issued by another service
	}
	spec, ok := specFor(q, *fl)
	if !ok {
		return ""
	}
	fl.spec = spec
	return AutoSecret
}

// specFor works out a format that fits the schema and checks a sample against it.
func specFor(q Question, fl Field) (secretSpec, bool) {
	desc := plainText(q.Description)
	s := q.Schema
	minL, maxL := 0, 0
	if s.MinLength != nil {
		minL = *s.MinLength
	}
	if s.MaxLength != nil {
		maxL = *s.MaxLength
	}
	pat := strings.TrimSpace(s.ValidChars)
	exact, least := 0, 0
	if m := exactlyRE.FindStringSubmatch(desc); m != nil {
		exact, _ = strconv.Atoi(m[1])
	} else if m := atLeastRE.FindStringSubmatch(desc); m != nil {
		least, _ = strconv.Atoi(m[1])
	}
	prefix := ""
	if m := prefixRE.FindStringSubmatch(pat); m != nil {
		prefix = m[1]
	} else if m := regexp.MustCompile(`(?i)beginning with ([A-Za-z0-9_-]+-)`).FindStringSubmatch(desc); m != nil {
		prefix = m[1]
	}
	var cands []secretSpec
	mixed, noPad := mixedRE.MatchString(desc), noPadRE.MatchString(desc)
	add := func(sp secretSpec) { sp.Prefix, sp.Mixed, sp.NoPad = prefix, mixed, noPad; cands = append(cands, sp) }
	lower := strings.ToLower(desc + " " + pat)
	// What the description or valid_chars ask for, most specific first.
	if strings.Contains(lower, "base64:") {
		add(secretSpec{Format: "laravel", Bytes: 32})
	}
	if m := opensslHexRE.FindStringSubmatch(desc); m != nil {
		n, _ := strconv.Atoi(m[1])
		add(secretSpec{Format: "hex", Len: 2 * n})
	}
	if m := hexLenRE.FindStringSubmatch(desc); m != nil {
		n, _ := strconv.Atoi(m[1])
		add(secretSpec{Format: "hex", Len: n})
	}
	b64 := 0
	if m := opensslB64RE.FindStringSubmatch(desc); m != nil {
		b64, _ = strconv.Atoi(m[1])
	} else if m := bytesB64RE.FindStringSubmatch(desc); m != nil {
		x := m[1]
		if x == "" {
			x = m[3]
		}
		b64, _ = strconv.Atoi(x)
	} else if strings.Contains(pat, "{43}=") {
		b64 = 32
	}
	if b64 > 0 {
		for _, n := range []int{b64, 32, 24, 16} {
			add(secretSpec{Format: "base64", Bytes: n})
		}
	}
	if regexp.MustCompile(`^\^?\[(0-9a-f|a-f0-9|0-9a-fA-F|a-fA-F0-9|0-9A-Fa-f)\]`).MatchString(pat) || strings.Contains(lower, "hexadecimal") || strings.Contains(lower, "hex string") {
		n := 64
		if m := regexp.MustCompile(`\{(\d+)(,\d*)?\}`).FindStringSubmatch(pat); m != nil {
			n, _ = strconv.Atoi(m[1])
		}
		add(secretSpec{Format: "hex", Len: n})
	}
	// Plain letters and digits of a length that fits.
	n := 32
	if least > n {
		n = least
	}
	if exact > 0 {
		n = exact
	}
	if minL > n {
		n = minL
	}
	if maxL > 0 && n > maxL {
		n = maxL
	}
	if prefix != "" && maxL > 0 && n+len(prefix) > maxL {
		n = maxL - len(prefix)
	}
	add(secretSpec{Format: "chars", Len: n})
	add(secretSpec{Format: "hex", Len: n})
	for _, sp := range cands {
		if v := makeSecret(sp); fits(v, minL, maxL, pat) {
			return sp, true
		}
	}
	return secretSpec{}, false
}

func fits(v string, minL, maxL int, pat string) bool {
	if len(v) < minL || (maxL > 0 && len(v) > maxL) || len(v) < 12 {
		return false
	}
	if pat != "" {
		re, err := regexp.Compile(pat)
		if err != nil {
			// Go has no look-ahead; "^((?!@).)*$" only forbids characters,
			// which plain letters and digits never hold.
			return strings.Contains(pat, "(?!") && regexp.MustCompile(`^[A-Za-z0-9]+$`).MatchString(v)
		}
		return re.MatchString(v)
	}
	return true
}

// makeSecret makes up a value in the given format.
func makeSecret(sp secretSpec) string {
	switch sp.Format {
	case "hex":
		return sp.Prefix + randomHex(sp.Len)
	case "base64":
		if sp.NoPad {
			return sp.Prefix + base64.RawStdEncoding.EncodeToString(randomBytes(sp.Bytes))
		}
		return sp.Prefix + base64.StdEncoding.EncodeToString(randomBytes(sp.Bytes))
	case "laravel":
		return sp.Prefix + "base64:" + base64.StdEncoding.EncodeToString(randomBytes(sp.Bytes))
	}
	n := sp.Len
	if n <= 0 {
		n = 24
	}
	if sp.Mixed && n > 8 {
		// Upper and lower case, a digit and a symbol that needs no escaping.
		return sp.Prefix + RandomSecret(n-4) + "Kq7-"
	}
	return sp.Prefix + RandomSecret(n)
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func randomHex(n int) string {
	return hex.EncodeToString(randomBytes((n + 1) / 2))[:n]
}

// keepAfter reports whether a generated value is one the person needs later
// (to sign in, or to keep safe), so it is shown once after the install.
// Passwords apps use between their own parts (databases, caches, sessions) are not.
var internalRE = regexp.MustCompile(`(?i)^(db|database|redis|postgres|pg|pg_db|mongo|mongo_db|mariadb|mysql|valkey|meili|meilisearch|elastic|rabbitmq|clickhouse|minio)_|jwt|secret|salt|session|cookie|hmac|signing|sig_|nextauth|pepper|seed|app_id|app_key|companion|rpc_|ice_|pusher`)
var keepRE = regexp.MustCompile(`(?i)(keep a copy|back it up|back up|somewhere safe|cannot be recovered|can't be read|unrecoverable|cannot be decrypted|without it)`)
var signInRE = regexp.MustCompile(`(?i)(admin|root|superuser|login|web_?pass|dash|viewer|user|basic_auth|^password$|auth_pass|_pass$|sync_password|server_password|rcon|token|api_key|passkey|master_key|access_key|secret_key$)`)

func keepAfter(q Question, p string) bool {
	name := lastSeg(p)
	if keepRE.MatchString(plainText(q.Description)) {
		return true
	}
	if internalRE.MatchString(name) && !regexp.MustCompile(`(?i)(admin|root_|superuser|login|access_key)`).MatchString(name) {
		return false
	}
	return signInRE.MatchString(name) || strings.HasSuffix(strings.ToLower(name), "password")
}

// fieldLink is the first address in a description that is not an example,
// such as where to get a key.
func fieldLink(desc string) string {
	for _, m := range linkRE.FindAllString(desc, -1) {
		m = strings.TrimRight(m, ".,;:)")
		if !exampleRE.MatchString(m) && !strings.Contains(m, "github.com/truenas/apps/issues") {
			return m
		}
	}
	return ""
}

// ---- filling in ----

// AutoContext is what OpenHex knows about this NAS and person.
type AutoContext struct {
	Host    string // the NAS's address, as people reach it
	AppName string // the name the app is installed under
	Email   string // the signed-in person's email, if TrueNAS has one
}

// portFor finds the port a web address field should use: the port field that
// shares its keyword (frontend, backend, admin...), else the web port.
func portFor(f *Form, p string) int {
	ports := []*Field{}
	each(f, func(fl *Field) {
		if fl.Kind == "number" && strings.HasSuffix(fl.Path, "port_number") {
			ports = append(ports, fl)
		}
	})
	if len(ports) == 0 {
		return 0
	}
	seg := func(fl *Field) string {
		parts := strings.Split(fl.Path, ".")
		if len(parts) >= 2 {
			return strings.ToLower(parts[len(parts)-2])
		}
		return ""
	}
	val := func(fl *Field) int {
		switch v := fl.Default.(type) {
		case float64:
			return int(v)
		case int:
			return v
		case int64:
			return int(v)
		}
		return 0
	}
	name := strings.ToLower(lastSeg(p))
	key := ""
	for _, k := range []string{"frontend", "backend", "admin", "proxy", "app_bundle", "server", "api", "console", "web"} {
		if strings.HasPrefix(name, k) || name == k {
			key = k
			break
		}
	}
	tryKey := func(k string) *Field {
		for _, fl := range ports {
			if s := seg(fl); s == k+"_port" || s == k+"_web_port" || strings.HasPrefix(s, k+"_") {
				return fl
			}
		}
		return nil
	}
	if key != "" && key != "server" {
		if fl := tryKey(key); fl != nil {
			return val(fl)
		}
		if key == "api" {
			if fl := tryKey("backend"); fl != nil {
				return val(fl)
			}
		}
	}
	if key == "server" {
		if fl := tryKey("server"); fl != nil && strings.Contains(name, "public") {
			return val(fl)
		}
	}
	for _, want := range []string{"web_port", "webui_port", "http_port", "ui_port", "frontend_port", "app_port"} {
		for _, fl := range ports {
			if seg(fl) == want {
				return val(fl)
			}
		}
	}
	for _, fl := range ports {
		if s := seg(fl); strings.Contains(s, "web") || (strings.Contains(s, "http") && !strings.Contains(s, "https")) {
			return val(fl)
		}
	}
	return val(ports[0])
}

// WebPort is the port people open the app at.
func WebPort(f *Form) int { return portFor(f, "web_url") }

func each(f *Form, fn func(*Field)) {
	for i := range f.Main {
		fn(&f.Main[i])
	}
	for g := range f.Advanced {
		for i := range f.Advanced[g].Fields {
			fn(&f.Advanced[g].Fields[i])
		}
	}
}

func hostForURL(h string) string {
	if strings.Contains(h, ":") {
		return "[" + h + "]"
	}
	return h
}

// SelfURL is the address the app will be opened at.
func SelfURL(host string, port int) string {
	if host == "" {
		return ""
	}
	if port == 0 || port == 80 {
		return "http://" + hostForURL(host)
	}
	return fmt.Sprintf("http://%s:%d", hostForURL(host), port)
}

// dbSafe turns an app name into a database or user name (letters, digits, _).
func dbSafe(s string) string {
	s = strings.ReplaceAll(s, "-", "_")
	if s == "" {
		return "app"
	}
	return s
}

// autoValue is the value OpenHex fills in for a non-secret automatic field,
// or "" when it cannot (the person is then asked).
func autoValue(f *Form, fl *Field, ac AutoContext) string {
	var v string
	switch fl.Auto {
	case AutoURL:
		v = SelfURL(ac.Host, portFor(f, fl.Path))
		if v != "" && trailSlashRE.MatchString(fl.Help) {
			v += "/"
		}
	case AutoHost:
		v = ac.Host
	case AutoHostPort:
		if ac.Host != "" {
			if p := portFor(f, fl.Path); p != 0 {
				v = net.JoinHostPort(ac.Host, strconv.Itoa(p))
			} else {
				v = ac.Host
			}
		}
	case AutoUser:
		v = "admin"
		if strings.Contains(strings.ToLower(fl.Help+" "+fl.Label), "display name") {
			v = "Admin"
		}
	case AutoEmail:
		v = ac.Email
	case AutoName:
		v = dbSafe(ac.AppName)
	}
	if v == "" {
		return ""
	}
	if _, msg := normalize(*fl, v); msg != "" {
		return ""
	}
	return v
}

// Autofill sets the defaults of automatic fields for this NAS and person.
// Fields it cannot fill (no email known, a value the schema refuses) lose
// their Auto mark and are asked. It runs after ApplyContext picked free ports.
func Autofill(f *Form, ac AutoContext) {
	each(f, func(fl *Field) {
		switch fl.Auto {
		case "", AutoSecret:
			return
		}
		if v := autoValue(f, fl, ac); v != "" {
			fl.Default = v
			fl.Filled = true
		} else {
			fl.Filled = false
		}
	})
}

// KeepUntouched drops answers that are only the filled-in value the form
// showed, so a changed port also moves the address. shown holds the form the
// person saw (before their answers); fresh is the same form after their
// answered ports are applied.
func KeepUntouched(shown Form, answers map[string]any) {
	each(&shown, func(fl *Field) {
		if !fl.Filled {
			return
		}
		if v, ok := answers[fl.Path]; ok && fmt.Sprint(v) == fmt.Sprint(fl.Default) {
			delete(answers, fl.Path)
		}
	})
}

// UsePorts puts the person's answered ports into the form's defaults, so
// automatic addresses use them.
func UsePorts(f *Form, answers map[string]any) {
	each(f, func(fl *Field) {
		if fl.Kind != "number" || !strings.HasSuffix(fl.Path, "port_number") {
			return
		}
		if v, ok := answers[fl.Path]; ok && v != nil {
			if n, msg := normalize(*fl, v); msg == "" && n != nil {
				fl.Default = float64(n.(int64))
			}
		}
	})
}

// ---- what the install sheet asks ----

// AskItem is one question the install sheet shows.
type AskItem struct {
	Path     string   `json:"path"`
	Label    string   `json:"label"`
	Help     string   `json:"help,omitempty"`
	Link     string   `json:"link,omitempty"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Options  []Option `json:"options,omitempty"`
	MinLen   *int     `json:"min_length,omitempty"`
	MaxLen   *int     `json:"max_length,omitempty"`
	Pattern  string   `json:"pattern,omitempty"`
	PatErr   string   `json:"pattern_error,omitempty"`
	ShowIf   []Cond   `json:"show_if,omitempty"`
}

var noiseLineRE = regexp.MustCompile("(?i)(openssl|same as ['`\"]?--|^example|^examples|^for example:?$|^- )")

// plainHelp shortens a schema description to a line or two people can use.
func plainHelp(fl Field) string {
	var keep []string
	for _, l := range strings.Split(fl.Help, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || noiseLineRE.MatchString(l) {
			continue
		}
		keep = append(keep, l)
		if len(strings.Join(keep, " ")) > 160 {
			break
		}
	}
	return strings.Join(keep, " ")
}

// friendlyLabel makes schema labels read like a question to a person.
func friendlyLabel(fl Field) string {
	if fl.Auto == AutoEmail {
		return "Your email address"
	}
	l := fl.Label
	if i := strings.LastIndex(l, ": "); i >= 0 && i < len(l)-2 {
		l = l[i+2:]
	}
	return l
}

// Ask lists the fields the person must answer: required, with no default,
// not filled in by OpenHex, and shown with the defaults or once another
// question is answered. These are exactly the answers BuildValues refuses
// to go without.
func Ask(f Form) []AskItem {
	out := []AskItem{}
	eff := f.effective()
	need := func(fl Field) bool {
		return fl.Required && isEmpty(fl.Default) && !fl.AutoSecret && fl.Kind != "toggle" && fl.Kind != "list" && !emptyChoice(fl)
	}
	asked := map[string]bool{}
	for _, fl := range f.allFields() {
		if need(fl) {
			asked[fl.Path] = true
		}
	}
	for _, fl := range f.allFields() {
		if !need(fl) {
			continue
		}
		if !shown(fl.ShowIf, eff) {
			dep := false
			for _, c := range fl.ShowIf {
				dep = dep || asked[c.Path]
			}
			if !dep {
				continue
			}
		}
		help := plainHelp(fl)
		if fl.Auto == AutoEmail {
			help = "For the app's first admin account."
		}
		out = append(out, AskItem{Path: fl.Path, Label: friendlyLabel(fl), Help: help, Link: fieldLink(fl.Help),
			Kind: fl.Kind, Required: true, Options: fl.Options, MinLen: fl.MinLen, MaxLen: fl.MaxLen,
			Pattern: fl.Pattern, PatErr: fl.PatErr, ShowIf: fl.ShowIf})
	}
	return out
}

// generateSecret makes the value for an automatic secret field.
func generateSecret(fl Field) string {
	if fl.spec.Format == "" {
		return RandomSecret(24)
	}
	return makeSecret(fl.spec)
}

// emptyChoice: a select whose choices include "" (such as "Disabled").
func emptyChoice(fl Field) bool {
	if fl.Kind != "select" {
		return false
	}
	for _, o := range fl.Options {
		if o.Value == "" {
			return true
		}
	}
	return false
}
