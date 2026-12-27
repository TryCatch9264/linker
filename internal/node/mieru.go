package node

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	mierutp "github.com/enfein/mieru/v3/apis/trafficpattern"
	mierupb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/proto"
)

// Mieru holds a mieru line's settings (Type mieru). Its user name and
// password are the node's Username and Password; Ports are more server
// ports or ranges ("2000-2010"), all with the same transport.
type Mieru struct {
	// Transport is TCP (the default) or UDP.
	Transport string `yaml:"transport,omitempty" json:"transport,omitempty"`
	// Multiplexing is MULTIPLEXING_OFF, MULTIPLEXING_LOW (mieru's
	// default), MULTIPLEXING_MIDDLE or MULTIPLEXING_HIGH.
	Multiplexing string `yaml:"multiplexing,omitempty" json:"multiplexing,omitempty"`
	// HandshakeMode is HANDSHAKE_STANDARD (the default) or
	// HANDSHAKE_NO_WAIT.
	HandshakeMode string `yaml:"handshake_mode,omitempty" json:"handshake_mode,omitempty"`
	// TrafficPattern is mieru's encoded traffic pattern (base64), as the
	// server's operator gives it: it shapes what the client sends.
	TrafficPattern string `yaml:"traffic_pattern,omitempty" json:"traffic_pattern,omitempty"`
	// MTU is the UDP transport's packet size, 1280 to 1500; 0 is
	// mieru's default (1400).
	MTU int `yaml:"mtu,omitempty" json:"mtu,omitempty"`
	// Unknown keeps keys this version does not know, so saving a profile
	// in an older Linker does not drop a newer one's settings.
	Unknown map[string]any `yaml:",inline" json:"-"`
}

// MieruMultiplexing and MieruHandshakeModes are the values mieru takes.
var (
	MieruMultiplexing   = []string{"MULTIPLEXING_OFF", "MULTIPLEXING_LOW", "MULTIPLEXING_MIDDLE", "MULTIPLEXING_HIGH"}
	MieruHandshakeModes = []string{"HANDSHAKE_STANDARD", "HANDSHAKE_NO_WAIT"}
)

// mieruMaxName is mieru's limit on a user name and a password (bytes).
const mieruMaxName = 64

// validateMieru checks what mieru itself would refuse, so a bad line is
// stopped here, not when the core starts.
func (n *Node) validateMieru(need bool) error {
	if need && (n.Username == "" || n.Password == "") {
		return fmt.Errorf("node %q: mieru needs a username and a password", n.Name)
	}
	if len(n.Username) > mieruMaxName || len(n.Password) > mieruMaxName {
		return fmt.Errorf("node %q: mieru's username and password are at most %d bytes", n.Name, mieruMaxName)
	}
	m := n.Mieru
	if m == nil {
		return nil
	}
	switch strings.ToUpper(m.Transport) {
	case "", "TCP", "UDP":
	default:
		return fmt.Errorf("node %q: mieru transport %q, want TCP or UDP", n.Name, m.Transport)
	}
	if m.Multiplexing != "" && !containsFold(MieruMultiplexing, m.Multiplexing) {
		return fmt.Errorf("node %q: mieru multiplexing %q, want one of %s", n.Name, m.Multiplexing, strings.Join(MieruMultiplexing, ", "))
	}
	if m.HandshakeMode != "" && !containsFold(MieruHandshakeModes, m.HandshakeMode) {
		return fmt.Errorf("node %q: mieru handshake mode %q, want one of %s", n.Name, m.HandshakeMode, strings.Join(MieruHandshakeModes, ", "))
	}
	if m.MTU != 0 && (m.MTU < 1280 || m.MTU > 1500) {
		return fmt.Errorf("node %q: mieru mtu %d, want 1280 to 1500", n.Name, m.MTU)
	}
	if m.TrafficPattern != "" {
		tp, err := mierutp.Decode(m.TrafficPattern)
		if err == nil {
			err = mierutp.Validate(tp)
		}
		if err != nil {
			return fmt.Errorf("node %q: mieru traffic pattern: %v", n.Name, err)
		}
	}
	return nil
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// clashMieru reads mihomo's mieru proxy (type: mieru).
func clashMieru(n *Node, p ClashProxy) {
	n.Type = TypeMieru
	n.Username, n.Password = p.str("username"), p.str("password")
	if pr := p.str("port-range"); pr != "" {
		// mihomo takes a port or a range, not both: the range's first
		// port stands for the line where one port is shown.
		if lo, _, err := PortRange(pr); err == nil && n.Port == 0 {
			n.Port = lo
		}
		n.Ports = []string{pr}
	}
	n.Mieru = mieruOf(p.str("transport"), p.str("multiplexing"), p.str("handshake-mode"), p.str("traffic-pattern"), 0)
}

// mieruOf returns the settings, or nil when every one is the default.
func mieruOf(transport, multiplexing, handshake, pattern string, mtu int) *Mieru {
	m := &Mieru{Transport: strings.ToUpper(transport), Multiplexing: strings.ToUpper(multiplexing),
		HandshakeMode: strings.ToUpper(handshake), TrafficPattern: pattern, MTU: mtu}
	if m.Transport == "TCP" {
		m.Transport = ""
	}
	if m.Transport == "" && m.Multiplexing == "" && m.HandshakeMode == "" && m.TrafficPattern == "" && m.MTU == 0 {
		return nil
	}
	return m
}

// parseMierus reads mieru's simple link, one server of one profile:
// mierus://user:pass@host?profile=name&port=8964&protocol=TCP&port=2000-2010&protocol=TCP
// &mtu=..&multiplexing=..&handshake-mode=..&traffic-pattern=..
// It is mieru's own format (mieru export with --simple, mieru import).
func parseMierus(raw string) (*Node, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("mierus link: not a valid URL")
	}
	n := &Node{Type: TypeMieru, Server: u.Hostname()}
	if u.User != nil {
		n.Username = u.User.Username()
		n.Password, _ = u.User.Password()
	}
	q := u.Query()
	n.Name = firstNonEmpty(fragmentName(u), q.Get("profile"))
	ports, protocols := q["port"], q["protocol"]
	if len(ports) == 0 {
		return nil, fmt.Errorf("mierus link: no port")
	}
	if len(ports) != len(protocols) {
		return nil, fmt.Errorf("mierus link: every port needs its protocol")
	}
	transport := strings.ToUpper(protocols[0])
	for i, p := range ports {
		if !strings.EqualFold(protocols[i], transport) {
			return nil, fmt.Errorf("mierus link: ports with both TCP and UDP; Linker takes one transport per line")
		}
		lo, hi, err := PortRange(p)
		if err != nil {
			return nil, fmt.Errorf("mierus link: %w", err)
		}
		if n.Port == 0 && lo == hi {
			n.Port = lo
			continue
		}
		n.Ports = append(n.Ports, p)
	}
	if n.Port == 0 {
		n.Port, _, _ = PortRange(n.Ports[0])
	}
	mtu := 0
	if v := q.Get("mtu"); v != "" {
		if mtu, err = strconv.Atoi(v); err != nil {
			return nil, fmt.Errorf("mierus link: mtu %q is not a number", v)
		}
	}
	pattern := q.Get("traffic-pattern")
	if pattern != "" {
		// A + in base64 may arrive as a space.
		pattern = strings.ReplaceAll(pattern, " ", "+")
	}
	n.Mieru = mieruOf(transport, q.Get("multiplexing"), q.Get("handshake-mode"), pattern, mtu)
	return n, nil
}

func fragmentName(u *url.URL) string {
	if u.Fragment == "" {
		return ""
	}
	if s, err := url.PathUnescape(u.Fragment); err == nil {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(u.Fragment)
}

// ParseMieruConfig reads mieru's full link, mieru://<base64 of its
// client configuration>, which may hold several profiles, each with
// several servers: one line per server (and per transport). The
// configuration's own ports and settings for the computer it came from
// (SOCKS5 port, logging, ...) are not lines and are ignored.
func ParseMieruConfig(raw string) ([]Node, error) {
	s := strings.TrimSpace(raw)
	if len(s) < len("mieru://") || !strings.EqualFold(s[:len("mieru://")], "mieru://") {
		return nil, fmt.Errorf("not a mieru link")
	}
	b, err := decodeB64(strings.TrimRight(s[len("mieru://"):], "/"))
	if err != nil {
		return nil, fmt.Errorf("mieru link: not base64")
	}
	var cfg mierupb.ClientConfig
	if err := proto.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("mieru link: not a mieru client configuration")
	}
	var out []Node
	for _, p := range cfg.GetProfiles() {
		user := p.GetUser()
		if user.GetPassword() == "" && user.GetHashedPassword() != "" {
			return nil, fmt.Errorf("mieru link: profile %q keeps only a hash of its password; share it with the password", p.GetProfileName())
		}
		var pattern string
		if tp := p.GetTrafficPattern(); tp != nil {
			pattern = mierutp.Encode(tp)
		}
		for _, srv := range p.GetServers() {
			host := firstNonEmpty(srv.GetDomainName(), srv.GetIpAddress())
			byTransport := map[string]*Node{}
			var order []string
			for _, b := range srv.GetPortBindings() {
				tr := b.GetProtocol().String()
				n := byTransport[tr]
				if n == nil {
					n = &Node{Type: TypeMieru, Server: host, Username: user.GetName(), Password: user.GetPassword()}
					n.Mieru = mieruOf(tr, mieruLevel(p), mieruHandshake(p), pattern, int(p.GetMtu()))
					byTransport[tr] = n
					order = append(order, tr)
				}
				switch {
				case b.GetPortRange() != "":
					n.Ports = append(n.Ports, b.GetPortRange())
				case n.Port == 0:
					n.Port = int(b.GetPort())
				default:
					n.Ports = append(n.Ports, strconv.Itoa(int(b.GetPort())))
				}
			}
			for _, tr := range order {
				n := byTransport[tr]
				if n.Port == 0 && len(n.Ports) > 0 {
					n.Port, _, _ = PortRange(n.Ports[0])
				}
				n.Name = p.GetProfileName()
				if len(p.GetServers()) > 1 || len(order) > 1 {
					n.Name += " " + net.JoinHostPort(host, strconv.Itoa(n.Port))
					if len(order) > 1 {
						n.Name += " " + tr
					}
				}
				if n.Name == "" {
					n.Name = net.JoinHostPort(host, strconv.Itoa(n.Port))
				}
				if err := n.Validate(); err != nil {
					return nil, fmt.Errorf("mieru link: %w", err)
				}
				out = append(out, *n)
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("mieru link: no servers")
	}
	return out, nil
}

func mieruLevel(p *mierupb.ClientProfile) string {
	if p.GetMultiplexing() == nil || p.GetMultiplexing().Level == nil {
		return ""
	}
	return p.GetMultiplexing().GetLevel().String()
}

func mieruHandshake(p *mierupb.ClientProfile) string {
	if p.HandshakeMode == nil {
		return ""
	}
	return p.GetHandshakeMode().String()
}

// mieruShareURI writes the node as mieru's simple link (mierus://),
// which mieru, mihomo-based apps and Linker read.
func mieruShareURI(n Node) string {
	m := n.Mieru
	if m == nil {
		m = &Mieru{}
	}
	transport := firstNonEmpty(strings.ToUpper(m.Transport), "TCP")
	q := url.Values{}
	q.Set("profile", firstNonEmpty(n.Name, "linker"))
	if m.MTU != 0 {
		q.Set("mtu", strconv.Itoa(m.MTU))
	}
	if m.Multiplexing != "" {
		q.Set("multiplexing", strings.ToUpper(m.Multiplexing))
	}
	if m.HandshakeMode != "" {
		q.Set("handshake-mode", strings.ToUpper(m.HandshakeMode))
	}
	if m.TrafficPattern != "" {
		q.Set("traffic-pattern", m.TrafficPattern)
	}
	if !mieruPortCovered(n) {
		q.Add("port", strconv.Itoa(n.Port))
		q.Add("protocol", transport)
	}
	for _, p := range n.Ports {
		q.Add("port", p)
		q.Add("protocol", transport)
	}
	host := n.Server
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "mierus://" + url.UserPassword(n.Username, n.Password).String() + "@" + host + "?" + q.Encode()
}

// mieruPortCovered reports whether the node's port is one of its port
// ranges, so it is not listed twice.
func mieruPortCovered(n Node) bool {
	for _, p := range n.Ports {
		if lo, hi, err := PortRange(p); err == nil && n.Port >= lo && n.Port <= hi {
			return true
		}
	}
	return false
}

// mieruClash writes mihomo's mieru proxy. mihomo takes one port or one
// range: a line with more ranges keeps the first that holds its port.
func mieruClash(n Node, p map[string]any) {
	p["type"] = "mieru"
	m := n.Mieru
	if m == nil {
		m = &Mieru{}
	}
	p["transport"] = firstNonEmpty(strings.ToUpper(m.Transport), "TCP")
	p["username"], p["password"] = n.Username, n.Password
	for _, pr := range n.Ports {
		if lo, hi, err := PortRange(pr); err == nil && lo < hi && n.Port >= lo && n.Port <= hi {
			delete(p, "port")
			p["port-range"] = fmt.Sprintf("%d-%d", lo, hi)
			break
		}
	}
	if m.Multiplexing != "" {
		p["multiplexing"] = strings.ToUpper(m.Multiplexing)
	}
	if m.HandshakeMode != "" {
		p["handshake-mode"] = strings.ToUpper(m.HandshakeMode)
	}
	if m.TrafficPattern != "" {
		p["traffic-pattern"] = m.TrafficPattern
	}
	// mieru carries UDP inside its sessions, over either transport.
	p["udp"] = true
}
