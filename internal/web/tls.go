package web

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TLSInfo describes the certificate OpenHex serves, so people can compare
// its fingerprint with what their browser shows.
type TLSInfo struct {
	// Fingerprint is the SHA-256 of the certificate, as colon-separated hex
	// (the form browsers show).
	Fingerprint string    `json:"fingerprint"`
	SelfSigned  bool      `json:"self_signed"`
	Names       []string  `json:"names"`
	NotAfter    time.Time `json:"not_after"`
}

// Fingerprint formats the SHA-256 of a DER certificate the way browsers
// show it (AB:CD:...).
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

func infoFor(cert *x509.Certificate) *TLSInfo {
	names := append([]string{}, cert.DNSNames...)
	for _, ip := range cert.IPAddresses {
		names = append(names, ip.String())
	}
	self := bytes.Equal(cert.RawIssuer, cert.RawSubject) &&
		cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) == nil
	return &TLSInfo{Fingerprint: Fingerprint(cert.Raw), SelfSigned: self, Names: names, NotAfter: cert.NotAfter}
}

// LoadCertificate reads a certificate and key in PEM files (for example one
// that TrueNAS or a certificate authority issued).
func LoadCertificate(certFile, keyFile string) (tls.Certificate, *TLSInfo, error) {
	c, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return c, nil, err
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		return c, nil, err
	}
	c.Leaf = leaf
	return c, infoFor(leaf), nil
}

// certLifetime stays under the 825 days Apple devices accept for a
// certificate someone chose to trust.
const certLifetime = 825 * 24 * time.Hour

// SelfSignedCertificate returns OpenHex's own certificate, kept in dir as
// cert.pem and key.pem. It makes a new one (ECDSA P-256, for the machine's
// host name, host name.local, localhost and the machine's addresses) when
// there is none, when it is about to expire, or when the host name changed.
// If dir cannot be written, the certificate lives only in memory and
// changes at every start; the returned warning says so.
func SelfSignedCertificate(dir string) (tls.Certificate, *TLSInfo, string, error) {
	host, _ := os.Hostname()
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if dir != "" {
		if c, info, err := LoadCertificate(certFile, keyFile); err == nil && stillGood(c.Leaf, host) {
			return c, info, "", nil
		}
	}
	certPEM, keyPEM, err := makeCertificate(host, localAddresses())
	if err != nil {
		return tls.Certificate{}, nil, "", err
	}
	c, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return c, nil, "", err
	}
	c.Leaf, _ = x509.ParseCertificate(c.Certificate[0])
	warn := ""
	if dir == "" {
		warn = "no state directory: the certificate is kept in memory and changes at every start"
	} else if err := saveCertificate(dir, certFile, keyFile, certPEM, keyPEM); err != nil {
		warn = fmt.Sprintf("could not keep the certificate in %s (%v): it changes at every start", dir, err)
	}
	return c, infoFor(c.Leaf), warn, nil
}

func stillGood(cert *x509.Certificate, host string) bool {
	if cert == nil || time.Until(cert.NotAfter) < 30*24*time.Hour {
		return false
	}
	return host == "" || cert.VerifyHostname(host) == nil
}

func saveCertificate(dir, certFile, keyFile string, certPEM, keyPEM []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	write := func(name string, data []byte) error {
		tmp := name + ".new"
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, name)
	}
	if err := write(keyFile, keyPEM); err != nil {
		return err
	}
	return write(certFile, certPEM)
}

// localAddresses lists this machine's own addresses (not link-local ones).
func localAddresses() []net.IP {
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ips
	}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.IsLoopback() || n.IP.IsLinkLocalUnicast() || n.IP.IsMulticast() {
			continue
		}
		ips = append(ips, n.IP)
	}
	return ips
}

func makeCertificate(host string, ips []net.IP) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, err
	}
	names := []string{"localhost"}
	cn := "OpenHex"
	if host != "" && host != "localhost" {
		names = append([]string{host}, names...)
		cn = "OpenHex on " + host
		if !strings.Contains(host, ".") {
			names = append(names, host+".local")
		}
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn, Organization: []string{"OpenHex (self-signed)"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(certLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              names,
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}), nil
}

// TLSConfig is the server TLS setup OpenHex uses (TLS 1.2 and later).
func TLSConfig(c tls.Certificate) *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{c}}
}

// RedirectToHTTPS answers every plain-HTTP request with a redirect to the
// same address over HTTPS. httpsPort is the port HTTPS listens on; leave it
// empty when HTTP and HTTPS share one port (the browser's port is kept).
func RedirectToHTTPS(httpsPort string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if host == "" || strings.ContainsAny(host, "/\\@ ") {
			http.Error(w, "Use https:// to reach OpenHex.", http.StatusBadRequest)
			return
		}
		if httpsPort != "" {
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			} else {
				host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
			}
			if httpsPort != "443" || strings.Contains(host, ":") {
				host = net.JoinHostPort(host, httpsPort)
			}
		}
		code := http.StatusMovedPermanently
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			code = http.StatusPermanentRedirect
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), code)
	})
}

// SplitListener lets HTTPS and plain HTTP share one port: it looks at the
// first byte each browser sends (a TLS handshake starts with 0x16) and hands
// the connection to the matching listener. Serve HTTPS on the first one and
// RedirectToHTTPS on the second, so http://nas:8080 lands on
// https://nas:8080. Closing either listener closes the shared one.
func SplitListener(l net.Listener) (tlsConns, plainConns net.Listener) {
	shared := &splitShared{l: l, done: make(chan struct{})}
	t := &connQueue{shared: shared, ch: make(chan net.Conn)}
	p := &connQueue{shared: shared, ch: make(chan net.Conn)}
	go shared.run(t, p)
	return t, p
}

type splitShared struct {
	l    net.Listener
	done chan struct{}
	once sync.Once
}

func (s *splitShared) close() error {
	var err error
	s.once.Do(func() {
		close(s.done)
		err = s.l.Close()
	})
	return err
}

func (s *splitShared) run(t, p *connQueue) {
	for {
		c, err := s.l.Accept()
		if err != nil {
			select {
			case <-s.done:
				return
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				_ = s.close()
				return
			}
			log.Printf("accept: %v", err)
			time.Sleep(50 * time.Millisecond)
			continue
		}
		go s.sort(c, t, p)
	}
}

// sort reads the first byte (waiting at most 10 s) and queues the
// connection on the matching side.
func (s *splitShared) sort(c net.Conn, t, p *connQueue) {
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	br := bufio.NewReaderSize(c, 1024)
	first, err := br.Peek(1)
	if err != nil {
		c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	q := p
	if first[0] == 0x16 {
		q = t
	}
	select {
	case q.ch <- &peekedConn{Conn: c, r: br}:
	case <-s.done:
		c.Close()
	}
}

type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekedConn) Read(b []byte) (int, error) { return c.r.Read(b) }

type connQueue struct {
	shared *splitShared
	ch     chan net.Conn
}

func (q *connQueue) Accept() (net.Conn, error) {
	select {
	case c := <-q.ch:
		return c, nil
	case <-q.shared.done:
		return nil, net.ErrClosed
	}
}

func (q *connQueue) Close() error   { return q.shared.close() }
func (q *connQueue) Addr() net.Addr { return q.shared.l.Addr() }
