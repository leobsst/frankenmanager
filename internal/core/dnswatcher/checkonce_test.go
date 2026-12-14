package dnswatcher

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/core/dns"
	"github.com/leobsst/frankenmanager/internal/core/env"
	"github.com/leobsst/frankenmanager/internal/core/store"
)

// checkDir is a data directory with the DNS server on and one domain; the
// only LAN IP is lanIP.
func checkDir(t *testing.T, envContent string, lanIP *string) string {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetConfig(env.Parse(envContent)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddDomains([]string{"app.test"}, "8.4"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	oldIP, oldIfaces := dns.LANIP, dns.Interfaces
	dns.LANIP = func() string { return *lanIP }
	dns.Interfaces = func() ([]dns.Address, error) { return nil, nil }
	t.Cleanup(func() { dns.LANIP, dns.Interfaces = oldIP, oldIfaces })
	return dir
}

func TestCheckOnceFollowsTheLANIP(t *testing.T) {
	ip := "192.168.1.30"
	dir := checkDir(t, "DNS_SERVER=true\n", &ip)
	records := filepath.Join(dns.Dir(dir), "hosts")
	var log bytes.Buffer
	first := []string{"192.168.1.30"}

	got, err := CheckOnce(dir, nil, &log)
	if err != nil || !slices.Equal(got, first) {
		t.Fatalf("CheckOnce = %q, %v", got, err)
	}
	data, _ := os.ReadFile(records)
	if string(data) != dns.Records(first, []string{"app.test"}) {
		t.Errorf("records:\n%s", data)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d LAN IP changed: None -> 192\.168\.1\.30, DNS records updated\n$`).Match(log.Bytes()) {
		t.Errorf("log %q", log.String())
	}

	// Same IP: nothing rewritten
	if err := os.Remove(records); err != nil {
		t.Fatal(err)
	}
	if got, _ := CheckOnce(dir, first, &log); !slices.Equal(got, first) {
		t.Errorf("same IP: %q", got)
	}
	if _, err := os.Stat(records); err == nil {
		t.Error("records rewritten for the same IP")
	}

	// No network (switching Wi-Fi to Ethernet): the records stay as they are
	ip = "127.0.0.1"
	log.Reset()
	if got, _ := CheckOnce(dir, first, &log); !slices.Equal(got, first) || log.Len() != 0 {
		t.Errorf("offline: %q, log %q", got, log.String())
	}

	// A new IP: rewritten, old -> new logged
	ip = "10.0.0.7"
	if got, _ := CheckOnce(dir, first, &log); !slices.Equal(got, []string{"10.0.0.7"}) ||
		!strings.Contains(log.String(), "LAN IP changed: 192.168.1.30 -> 10.0.0.7") {
		t.Errorf("changed: %q, log %q", got, log.String())
	}
	data, _ = os.ReadFile(records)
	if !strings.Contains(string(data), "10.0.0.7 app.test") {
		t.Errorf("records:\n%s", data)
	}

	// A second network joined, the default route unchanged: both are served
	dns.Interfaces = func() ([]dns.Address, error) {
		return []dns.Address{{Interface: "en0", IP: "10.0.0.7"}, {Interface: "en5", IP: "192.168.1.31"}}, nil
	}
	both := []string{"10.0.0.7", "192.168.1.31"}
	if got, _ := CheckOnce(dir, []string{"10.0.0.7"}, &log); !slices.Equal(got, both) {
		t.Errorf("second network: %q", got)
	}
	data, _ = os.ReadFile(records)
	if string(data) != dns.Records(both, []string{"app.test"}) {
		t.Errorf("records:\n%s", data)
	}
}

// DNS_IP pins the records: the watcher leaves them alone.
func TestCheckOnceLeavesAFixedDNSIPAlone(t *testing.T) {
	ip := "192.168.1.30"
	dir := checkDir(t, "DNS_SERVER=true\nDNS_IP=192.168.1.10\n", &ip)
	var log bytes.Buffer
	if got, err := CheckOnce(dir, nil, &log); got != nil || err != nil || log.Len() != 0 {
		t.Errorf("CheckOnce = %q, %v, log %q", got, err, log.String())
	}
	if _, err := os.Stat(dns.Dir(dir)); err == nil {
		t.Error("records written")
	}
}

// Stop of a systemd watcher: unit disabled and removed, reported running.
func TestStopSystemd(t *testing.T) {
	w, r, _ := newWatcher(t, "linux", map[string]string{"systemctl": "/usr/bin/systemctl"})
	if err := os.MkdirAll(filepath.Dir(w.UnitPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.UnitPath, []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !w.Stop(t.Context()) {
		t.Error("Stop found nothing")
	}
	if _, err := os.Stat(w.UnitPath); err == nil {
		t.Error("unit left: it would restart the watcher at login")
	}
	want := "systemctl --user disable --now " + SystemdUnit + "|systemctl --user daemon-reload"
	if got := strings.Join(r.Lines(), "|"); got != want {
		t.Errorf("calls = %s", got)
	}
	// No unit left nor loaded: systemctl fails, nothing was running
	r.Handle = func(command.Cmd) (command.Result, error) { return command.Result{ExitCode: 5}, nil }
	if w.Stop(t.Context()) {
		t.Error("second Stop found something")
	}
}

// Run serves the registered domains on the configured address, records the
// devices querying it, and writes them when it stops.
func TestRunServesAndRecordsClients(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(pc.LocalAddr().(*net.UDPAddr).Port)
	_ = pc.Close()

	ip := "192.168.1.30"
	// The upstream is unreachable: nothing leaves the machine
	dir := checkDir(t, "DNS_SERVER=true\nDNS_LISTEN_IP=127.0.0.1\nDNS_PORT="+port+"\nDNS_UPSTREAM=127.0.0.1:9\n", &ip)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, dir, io.Discard) }()

	m := new(mdns.Msg)
	m.SetQuestion("app.test.", mdns.TypeA)
	c := &mdns.Client{Timeout: 300 * time.Millisecond}
	deadline := time.Now().Add(5 * time.Second)
	for {
		r, _, err := c.Exchange(m, "127.0.0.1:"+port)
		if err == nil && len(r.Answer) == 1 && r.Answer[0].(*mdns.A).A.String() == "192.168.1.30" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no answer: %v %v", r, err)
		}
		time.Sleep(50 * time.Millisecond)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	s, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	clients, err := s.DNSClients()
	if err != nil || len(clients) != 1 || clients[0].IP != "127.0.0.1" || clients[0].Queries < 1 {
		t.Errorf("clients = %+v, %v", clients, err)
	}
	if _, err := os.Stat(filepath.Join(dir, pidName)); err == nil {
		t.Error("PID file left")
	}
}
