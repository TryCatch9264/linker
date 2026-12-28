package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/chenhg5/linker/internal/compile"
	"github.com/chenhg5/linker/internal/profile"
)

// A subscription's rule lists are fetched from addresses its provider
// chose. profile.Resolve takes only lists whose address looks public;
// the client for them also checks, as it connects, the address a name
// resolved to, and every redirect: a provider's name or redirect must not
// reach this computer or its network. Lists the person added are fetched
// as before, so a list on the LAN keeps working.

// providerSets are the names of the rule lists of p that come only from
// subscriptions' rules and groups (not the profile's own). Callers hold
// s.mu.
func (s *Service) providerSets(p *profile.Profile) map[string]bool {
	own := map[string]bool{}
	for _, rs := range p.DownloadRuleSets() {
		own[rs.Name] = true
	}
	out := map[string]bool{}
	for _, rs := range s.subSets {
		if !own[rs.Name] {
			out[rs.Name] = true
		}
	}
	return out
}

// downloadList fetches a rule list: a provider's only directly, through
// the client that refuses private addresses (not through Linker's proxy,
// where the core would connect to the address, unchecked); the person's
// directly, then through Linker's proxy.
func (s *Service) downloadList(ctx context.Context, u string, provider bool) ([]byte, error) {
	if provider {
		return s.download(ctx, u, s.publicClient())
	}
	return s.downloadAny(ctx, u)
}

// publicClient is the client for providers' rule lists. In tests that
// give Linker a client of their own (not an *http.Transport), redirects
// are still checked.
func (s *Service) publicClient() *http.Client {
	s.pubOnce.Do(func() {
		c := *s.http
		tr, ok := c.Transport.(*http.Transport)
		if c.Transport == nil {
			tr, ok = http.DefaultTransport.(*http.Transport), true
		}
		if ok {
			tr = tr.Clone()
			tr.Proxy = nil // a proxy would connect for us, unchecked
			d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: publicDialControl}
			tr.DialContext = d.DialContext
			c.Transport = tr
		}
		next := noDowngrade(&c).CheckRedirect
		c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if !profile.PublicListURL(req.URL.String()) {
				return errors.New("redirected to an address that is not public")
			}
			return next(req, via)
		}
		s.pub = &c
	})
	return s.pub
}

// publicDialControl refuses a connection to an address that is not
// public (publicAddr).
func publicDialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("address %q: %w", address, err)
	}
	if !publicAddr(ap.Addr()) {
		return errors.New("the list's address is on this computer or its network")
	}
	return nil
}

// fakeV4 are the core's fake addresses (enhanced mode): a connection
// to one goes through the core, which would connect for us, unchecked.
var fakeV4 = netip.MustParsePrefix(compile.FakeIPv4)

// publicAddr says whether a list may be fetched from a.
func publicAddr(a netip.Addr) bool {
	return profile.PublicAddr(a) && !fakeV4.Contains(a.Unmap())
}
