// Command openhex serves a friendly, fully local web interface for TrueNAS.
//
//	openhex --truenas wss://192.168.1.10/api/current --fingerprint <sha256>
//	openhex --demo        # try it with a built-in stand-in TrueNAS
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
	"net/url"
	"os"
	"os/signal"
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
	fp := flag.String("fingerprint", env("OPENHEX_TRUENAS_FINGERPRINT", ""), "SHA-256 fingerprint of TrueNAS's certificate, to trust its self-signed certificate safely")
	insecure := flag.Bool("insecure", env("OPENHEX_TRUENAS_INSECURE", "") == "1", "accept any TrueNAS certificate (not recommended)")
	secure := flag.Bool("secure-cookies", env("OPENHEX_SECURE_COOKIES", "") == "1", "mark the sign-in cookie HTTPS-only (use when serving OpenHex over HTTPS)")
	demo := flag.Bool("demo", env("OPENHEX_DEMO", "") == "1", "run against a built-in stand-in TrueNAS (sign in as truenas_admin / demo)")
	demoBig := flag.Bool("demo-big", env("OPENHEX_DEMO_BIG", "") == "1", "like --demo, but the first stand-in TrueNAS is a big, well-used box (many pools, disks, folders, people, apps and alerts)")
	name := flag.String("name", env("OPENHEX_NAME", "This NAS"), "name shown for the TrueNAS box when OpenHex manages more than one")
	more := flag.String("more", env("OPENHEX_MORE_SERVERS", ""), "more TrueNAS boxes to manage, as Name=address or Name=address#fingerprint, separated by ;")
	showFP := flag.Bool("show-fingerprint", false, "print the certificate fingerprint of the TrueNAS address and exit")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *demoBig {
		*demo = true
	}

	if *showVersion {
		fmt.Println("openhex", version)
		return
	}

	opts := truenas.Options{URL: normalizeURL(*tnURL), Fingerprint: *fp, InsecureSkipVerify: *insecure}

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
		servers = []web.NAS{{Name: *name, Options: opts}}
		extra, err := parseServers(*more, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		servers = append(servers, extra...)
	}

	srv := &http.Server{
		Addr:              *listen,
		Handler:           web.New(web.Config{TrueNAS: opts, Servers: servers, Demo: *demo, SecureCookies: *secure, Version: version}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	log.Printf("OpenHex %s listening on %s", version, *listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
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
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("set a TrueNAS address with --truenas")
	}
	host := u.Host
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "443")
	}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", host, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		return err
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return fmt.Errorf("no certificate")
	}
	sum := sha256.Sum256(certs[0].Raw)
	fmt.Println(hex.EncodeToString(sum[:]))
	fmt.Fprintf(os.Stderr, "Compare this with the certificate fingerprint shown on the TrueNAS console before trusting it.\n")
	return nil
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
