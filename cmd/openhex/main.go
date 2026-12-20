// Command openhex serves a friendly, fully local web interface for TrueNAS.
//
//	openhex --truenas wss://192.168.1.10/api/current --fingerprint <sha256>
//	openhex --demo        # try it with a built-in stand-in TrueNAS
//
// OpenHex serves HTTPS. Without --cert and --key it makes its own
// self-signed certificate on first start and keeps it in its state
// directory; plain http:// requests to the same port are redirected to
// https://. Use --http only behind a reverse proxy that serves HTTPS.
package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Aditya190803/openhex/internal/fake"
	"github.com/Aditya190803/openhex/internal/truenas"
	"github.com/Aditya190803/openhex/internal/web"

	// Features register their API routes in init().
	_ "github.com/Aditya190803/openhex/internal/features/apps"
	_ "github.com/Aditya190803/openhex/internal/features/backup"
	_ "github.com/Aditya190803/openhex/internal/features/people"
	_ "github.com/Aditya190803/openhex/internal/features/shares"
	_ "github.com/Aditya190803/openhex/internal/features/storage"
	_ "github.com/Aditya190803/openhex/internal/features/system"
	_ "github.com/Aditya190803/openhex/internal/features/vms"
)

var version = "0.1.0-dev"

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	listen := flag.String("listen", env("OPENHEX_LISTEN", ":8080"), "address to serve the web interface on")
	tnURL := flag.String("truenas", env("OPENHEX_TRUENAS_URL", ""), "TrueNAS API address, e.g. wss://192.168.1.10/api/current (a plain host name or IP also works)")
	fp := flag.String("fingerprint", env("OPENHEX_TRUENAS_FINGERPRINT", ""), "SHA-256 fingerprint of TrueNAS's certificate, to trust its self-signed certificate safely; \"auto\" pins the one TrueNAS presents at start (only for a TrueNAS on the same machine)")
	insecure := flag.Bool("insecure", env("OPENHEX_TRUENAS_INSECURE", "") == "1", "accept any TrueNAS certificate (not recommended)")
	secure := flag.Bool("secure-cookies", env("OPENHEX_SECURE_COOKIES", "") == "1", "mark the sign-in cookie HTTPS-only even on plain HTTP (with --http behind a reverse proxy that serves HTTPS)")
	plainHTTP := flag.Bool("http", env("OPENHEX_HTTP", "") == "1", "serve plain HTTP instead of HTTPS: only behind a reverse proxy that serves HTTPS")
	forceHTTPS := flag.Bool("https", env("OPENHEX_HTTPS", "") == "1", "serve HTTPS in demo mode too (demo mode serves plain HTTP otherwise)")
	certFile := flag.String("cert", env("OPENHEX_TLS_CERT", ""), "HTTPS certificate (PEM file); without it OpenHex makes its own self-signed one")
	keyFile := flag.String("key", env("OPENHEX_TLS_KEY", ""), "private key for --cert (PEM file)")
	stateDir := flag.String("state-dir", env("OPENHEX_STATE_DIR", defaultStateDir()), "folder where OpenHex keeps its self-signed certificate")
	redirect := flag.String("redirect-listen", env("OPENHEX_REDIRECT_LISTEN", ""), "extra plain-HTTP address that only redirects to HTTPS, e.g. :80 (http:// on the main port is redirected anyway)")
	proxies := flag.String("trusted-proxies", env("OPENHEX_TRUSTED_PROXIES", ""), "reverse proxies (addresses or networks, comma-separated) whose X-Forwarded-For and X-Forwarded-Proto headers to believe")
	allowlist := flag.String("truenas-allowlist", env("OPENHEX_TRUENAS_ALLOWLIST", ""), "TrueNAS's \"Allowed IP addresses\" as read at start (comma-separated); the host install sets it, and OpenHex re-reads the list at each sign-in")
	demo := flag.Bool("demo", env("OPENHEX_DEMO", "") == "1", "run against a built-in stand-in TrueNAS (sign in as truenas_admin / demo)")
	demoBig := flag.Bool("demo-big", env("OPENHEX_DEMO_BIG", "") == "1", "like --demo, but the first stand-in TrueNAS is a big, well-used box (many pools, disks, folders, people, apps and alerts)")
	name := flag.String("name", env("OPENHEX_NAME", "This NAS"), "name shown for the TrueNAS box when OpenHex manages more than one")
	more := flag.String("more", env("OPENHEX_MORE_SERVERS", ""), "more TrueNAS boxes to manage, as Name=address or Name=address#fingerprint, separated by ;")
	showFP := flag.Bool("show-fingerprint", false, "print the certificate fingerprint of the TrueNAS address and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	makeCert := flag.String("make-cert", "", "make (or keep) OpenHex's self-signed HTTPS certificate in this folder, print its fingerprint and exit")
	flag.Parse()
	if *demoBig {
		*demo = true
	}

	if *showVersion {
		fmt.Println("openhex", version)
		return
	}
	if *makeCert != "" {
		_, info, warn, err := web.SelfSignedCertificate(*makeCert)
		if err == nil && warn != "" {
			err = errors.New(warn)
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(info.Fingerprint)
		return
	}

	opts := truenas.Options{URL: normalizeURL(*tnURL), Fingerprint: *fp, InsecureSkipVerify: *insecure}
	if strings.EqualFold(opts.Fingerprint, "auto") {
		opts.Fingerprint = ""
		if !*demo && !*showFP && strings.HasPrefix(opts.URL, "wss://") {
			opts.Fingerprint = autoFingerprint(opts.URL)
			if u, err := url.Parse(opts.URL); err == nil {
				if ip, err := netip.ParseAddr(u.Hostname()); u.Hostname() != "host.docker.internal" && (err != nil || !(ip.IsLoopback() || ip.IsPrivate())) {
					log.Printf("WARNING: --fingerprint auto trusts whatever answers at %s; use it only for a TrueNAS on this machine or its own Docker network", u.Host)
				}
			}
		}
	}

	if *showFP {
		if err := printFingerprint(opts.URL); err != nil {
			log.Fatal(err)
		}
		return
	}

	var servers []web.NAS
	if *demo {
		for i, n := range []struct{ name, host string }{{"Home NAS", ""}, {"Office NAS", "office-nas"}} {
			fs := fake.New()
			if n.host != "" {
				fs.Hostname = n.host
			}
			if *demoBig && i == 0 {
				fs.SeedBig()
			}
			ts := httptest.NewServer(fs)
			defer ts.Close()
			servers = append(servers, web.NAS{Name: n.name, Options: truenas.Options{URL: "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/current"}})
		}
		opts = servers[0].Options
		log.Printf("demo mode: two stand-in TrueNAS boxes running; sign in as truenas_admin / demo")
		if *demoBig {
			log.Printf("demo mode: the first box is the big, busy one (--demo-big)")
		}
	} else if opts.URL == "" {
		fmt.Fprintln(os.Stderr, "Set the TrueNAS address with --truenas or OPENHEX_TRUENAS_URL, or try --demo.")
		os.Exit(2)
	} else if strings.HasPrefix(opts.URL, "wss://") && opts.Fingerprint == "" && !opts.InsecureSkipVerify {
		log.Printf("note: TrueNAS uses a self-signed certificate by default. If sign-in fails with a certificate error, run `openhex --show-fingerprint --truenas %s` and pass --fingerprint.", opts.URL)
	}
	if !*demo {
		warnPlainTrueNAS(*name, opts.URL)
	}

	if !*demo {
		servers = []web.NAS{{Name: *name, Options: opts}}
		extra, err := parseServers(*more, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		servers = append(servers, extra...)
		for _, n := range extra {
			warnPlainTrueNAS(n.Name, n.Options.URL)
		}
	}

	trusted, err := parsePrefixes(*proxies)
	if err != nil {
		fmt.Fprintln(os.Stderr, "--trusted-proxies:", err)
		os.Exit(2)
	}

	// HTTPS unless told otherwise. The demo runs on this computer with
	// made-up data, so it stays on plain HTTP unless --https is given.
	useTLS := !*plainHTTP && (!*demo || *forceHTTPS || *certFile != "")
	var tlsConf *tls.Config
	var tlsInfo *web.TLSInfo
	if useTLS {
		tlsConf, tlsInfo, err = serverTLS(*certFile, *keyFile, *stateDir)
		if err != nil {
			log.Fatalf("HTTPS: %v", err)
		}
	} else if *demo && !*plainHTTP {
		log.Printf("demo mode serves plain HTTP; add --https to try HTTPS")
	} else {
		log.Printf("WARNING: serving plain HTTP (--http). Passwords and the sign-in cookie cross the network unencrypted unless a reverse proxy in front of OpenHex serves HTTPS. Never expose this port directly.")
		if !*secure && len(trusted) == 0 {
			log.Printf("WARNING: with --http behind an HTTPS proxy, also set --secure-cookies or --trusted-proxies so the sign-in cookie is marked HTTPS-only")
		}
	}

	handler := web.New(web.Config{TrueNAS: opts, Servers: servers, Demo: *demo, SecureCookies: *secure, Version: version,
		TrustedProxies: trusted, TLS: tlsInfo, Allowlist: splitList(*allowlist)})
	newServer := func(h http.Handler) *http.Server {
		return &http.Server{
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			// Slow bodies (uploads) are bounded by their handlers; idle
			// keep-alive connections are closed after two minutes.
			IdleTimeout: 2 * time.Minute,
			ErrorLog:    log.New(tlsNoise{}, "", 0),
		}
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	var running []*http.Server
	errc := make(chan error, 3)
	serve := func(srv *http.Server, l net.Listener) {
		running = append(running, srv)
		go func() { errc <- srv.Serve(l) }()
	}
	if useTLS {
		tlsL, plainL := web.SplitListener(ln)
		mainSrv := newServer(handler)
		mainSrv.TLSConfig = tlsConf
		serve(mainSrv, tls.NewListener(tlsL, tlsConf))
		serve(newServer(web.RedirectToHTTPS("")), plainL)
		if *redirect != "" {
			rl, err := net.Listen("tcp", *redirect)
			if err != nil {
				log.Fatalf("--redirect-listen: %v", err)
			}
			_, port, _ := net.SplitHostPort(ln.Addr().String())
			serve(newServer(web.RedirectToHTTPS(port)), rl)
			log.Printf("plain HTTP on %s redirects to HTTPS", *redirect)
		}
		log.Printf("OpenHex %s serving HTTPS on %s (http:// on the same port redirects to https://)", version, *listen)
		log.Printf("HTTPS certificate SHA-256 fingerprint: %s", tlsInfo.Fingerprint)
		if tlsInfo.SelfSigned {
			log.Printf("the certificate is self-signed, so browsers warn the first time; compare the fingerprint above with the one the browser shows (also in Settings > About)")
		}
	} else {
		serve(newServer(handler), ln)
		log.Printf("OpenHex %s listening on %s (plain HTTP)", version, *listen)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case <-ctx.Done():
	case err := <-errc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Fatal(err)
		}
	}
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, srv := range running {
		_ = srv.Shutdown(shut)
	}
}

// defaultStateDir is where the self-signed certificate is kept: systemd's
// StateDirectory when OpenHex runs as a service, otherwise the user's
// configuration folder.
func defaultStateDir() string {
	if d := os.Getenv("STATE_DIRECTORY"); d != "" {
		d, _, _ = strings.Cut(d, ":")
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "openhex")
	}
	return ""
}

// serverTLS loads --cert/--key, or OpenHex's own self-signed certificate.
func serverTLS(certFile, keyFile, stateDir string) (*tls.Config, *web.TLSInfo, error) {
	if (certFile == "") != (keyFile == "") {
		return nil, nil, errors.New("set both --cert and --key, or neither")
	}
	if certFile != "" {
		c, info, err := web.LoadCertificate(certFile, keyFile)
		if err != nil {
			return nil, nil, err
		}
		return web.TLSConfig(c), info, nil
	}
	c, info, warn, err := web.SelfSignedCertificate(stateDir)
	if err != nil {
		return nil, nil, err
	}
	if warn != "" {
		log.Printf("WARNING: %s", warn)
	} else {
		log.Printf("using OpenHex's own self-signed certificate from %s", stateDir)
	}
	return web.TLSConfig(c), info, nil
}

// warnPlainTrueNAS warns when OpenHex reaches TrueNAS without encryption:
// people's passwords then cross the network in clear text at each sign-in.
func warnPlainTrueNAS(name, addr string) {
	if !strings.HasPrefix(addr, "ws://") {
		return
	}
	host := addr
	if u, err := url.Parse(addr); err == nil {
		host = u.Hostname()
	}
	if ip, err := netip.ParseAddr(host); (err == nil && ip.IsLoopback()) || host == "localhost" {
		return
	}
	log.Printf("WARNING: %s is reached over ws:// (no encryption): TrueNAS passwords cross the network in clear text at every sign-in. Use wss:// (https://) instead.", name)
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		out = append(out, f)
	}
	return out
}

func parsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range splitList(s) {
		if p, err := netip.ParsePrefix(f); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("%q is not an address or network", f)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// tlsNoise drops the "TLS handshake error" lines browsers cause every time
// someone looks at the self-signed certificate warning; other server errors
// still reach the log.
type tlsNoise struct{}

func (tlsNoise) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "TLS handshake error") {
		return len(p), nil
	}
	log.Print(string(p))
	return len(p), nil
}

// normalizeURL turns "192.168.1.10" or "https://nas.local" into wss://host/api/current.
func normalizeURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "wss://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/api/current"
	}
	return u.String()
}

func printFingerprint(raw string) error {
	fp, err := readFingerprint(raw)
	if err != nil {
		return err
	}
	fmt.Println(fp)
	fmt.Fprintf(os.Stderr, "Compare this with the certificate fingerprint shown on the TrueNAS console before trusting it.\n")
	return nil
}

// readFingerprint connects to the TrueNAS address and returns the SHA-256
// of the certificate it presents (hex).
func readFingerprint(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("set a TrueNAS address with --truenas")
	}
	host := u.Host
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "443")
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", host, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		return "", err
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return "", fmt.Errorf("no certificate")
	}
	sum := sha256.Sum256(certs[0].Raw)
	return hex.EncodeToString(sum[:]), nil
}

// autoFingerprint reads TrueNAS's certificate fingerprint at start and pins
// it (--fingerprint auto). That trusts whatever answers at the address at
// that moment, so it is meant for a TrueNAS on the same machine (the custom
// app reaches its host over Docker's own bridge), not across a network.
func autoFingerprint(raw string) string {
	for i := 0; ; i++ {
		fp, err := readFingerprint(raw)
		if err == nil {
			log.Printf("pinned TrueNAS's certificate as read at start (--fingerprint auto): %s", fp)
			return fp
		}
		if i == 30 {
			log.Fatalf("--fingerprint auto: could not read TrueNAS's certificate at %s: %v", raw, err)
		}
		time.Sleep(2 * time.Second)
	}
}

// parseServers reads "Office=192.168.1.20#AB:CD:..;Backup=nas2.local".
// Each box shares the first box's certificate setting unless it names its
// own fingerprint.
func parseServers(spec string, base truenas.Options) ([]web.NAS, error) {
	var out []web.NAS
	seen := map[string]bool{}
	for _, part := range strings.Split(spec, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, addr, ok := strings.Cut(part, "=")
		name, addr = strings.TrimSpace(name), strings.TrimSpace(addr)
		if !ok || name == "" || addr == "" {
			return nil, fmt.Errorf("--more: %q should look like Name=address", part)
		}
		if seen[name] {
			return nil, fmt.Errorf("--more: the name %q is used twice", name)
		}
		seen[name] = true
		o := truenas.Options{InsecureSkipVerify: base.InsecureSkipVerify}
		addr, fp, _ := strings.Cut(addr, "#")
		o.URL, o.Fingerprint = normalizeURL(addr), strings.TrimSpace(fp)
		out = append(out, web.NAS{Name: name, Options: o})
	}
	return out, nil
}
