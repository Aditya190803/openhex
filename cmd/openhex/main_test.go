package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

func TestParsePrefixes(t *testing.T) {
	got, err := parsePrefixes("10.0.0.1, 192.168.1.0/24;fd00::/8")
	if err != nil || len(got) != 3 || got[0].String() != "10.0.0.1/32" || got[1].String() != "192.168.1.0/24" {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := parsePrefixes("nas.local"); err == nil {
		t.Fatal("a host name is not an address")
	}
}

func TestWarnPlainTrueNAS(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	warnPlainTrueNAS("Home", "wss://192.168.1.10/api/current")
	warnPlainTrueNAS("Local", "ws://127.0.0.1/api/current")
	if buf.Len() != 0 {
		t.Fatalf("unexpected warning: %s", buf.String())
	}
	warnPlainTrueNAS("Office", normalizeURL("http://192.168.1.20"))
	if !strings.Contains(buf.String(), "Office is reached over ws://") {
		t.Fatalf("no warning: %q", buf.String())
	}
}

func TestServerTLSNeedsBoth(t *testing.T) {
	if _, _, err := serverTLS("cert.pem", "", t.TempDir()); err == nil {
		t.Fatal("--cert without --key accepted")
	}
	_, info, err := serverTLS("", "", t.TempDir())
	if err != nil || info == nil || !info.SelfSigned {
		t.Fatalf("self-signed: %v %v", info, err)
	}
}
