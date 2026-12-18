package daemon

import (
	"context"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leobsst/frankenmanager/internal/core/access"
	"github.com/leobsst/frankenmanager/internal/core/env"
)

// Turning the dashboard off closes the access on 127.0.0.1, the daemon going
// on; turning it on opens it again.
func TestDashboardSwitch(t *testing.T) {
	delay := localCloseDelay
	localCloseDelay = 0
	t.Cleanup(func() { localCloseDelay = delay })

	listen := func(addr string) net.Listener {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		return ln
	}
	local := listen("127.0.0.1:0")
	addr := local.Addr().String()
	var disabled atomic.Bool
	s := New(nil, "secret", 0, "1.2.3")
	s.LoadAccess = func() (AccessConfig, error) {
		return AccessConfig{Mode: access.Local, Disabled: disabled.Load()}, nil
	}
	s.OpenLocal = func() (net.Listener, net.Listener, error) { return listen(addr), nil, nil }

	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- s.Serve(ctx, nil, local, nil) }()
	waitFor := func(open bool) {
		t.Helper()
		for range 200 {
			if ready, is := s.local.state(); ready && is == open {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("open = %v expected", open)
	}
	answers := func() bool {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			_ = conn.Close()
		}
		return err == nil
	}

	waitFor(true)
	disabled.Store(true)
	s.ReloadAccess()
	waitFor(false)
	if answers() {
		t.Error("still listening once turned off")
	}
	disabled.Store(false)
	s.ReloadAccess()
	waitFor(true)
	if !answers() {
		t.Error("not listening once turned back on")
	}

	cancel()
	if err := <-ended; err != nil {
		t.Errorf("Serve ended: %v", err)
	}
}

// A device of the remote access cannot turn off the dashboard it uses.
func TestRemoteCannotTurnDashboardOff(t *testing.T) {
	off, on := "false", "true"
	addr := netip.MustParseAddr("192.168.1.5")
	if cutsRemote(AccessConfig{}, addr, env.DashboardEnabledKey, &off) == "" {
		t.Error("turned off remotely")
	}
	for _, v := range []*string{&on, nil} {
		if why := cutsRemote(AccessConfig{}, addr, env.DashboardEnabledKey, v); why != "" {
			t.Errorf("refused: %s", why)
		}
	}
}
