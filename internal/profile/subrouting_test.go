package profile

import (
	"reflect"
	"slices"
	"testing"

	"github.com/chenhg5/linker/internal/node"
	"gopkg.in/yaml.v3"
)

const providerConfig = `
proxies:
  - {name: HK 1, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: p}
  - {name: HK 2, type: ss, server: 1.1.1.2, port: 1, cipher: aes-128-gcm, password: p}
  - {name: US 1, type: ss, server: 1.1.1.3, port: 1, cipher: aes-128-gcm, password: p}
proxy-groups:
  - {name: Proxy, type: select, proxies: [Auto, HK 1, HK 2, US 1, DIRECT]}
  - {name: Auto, type: url-test, proxies: [HK 1, HK 2, US 1], url: "http://cp.cloudflare.com", interval: 300}
  - {name: Streaming, type: select, proxies: [US 1, Proxy]}
  - {name: Only US, type: fallback, proxies: [US 1]}
  - {name: Chain, type: relay, proxies: [HK 1, US 1]}
  - {name: Mine, type: select, proxies: [HK 1]}
  - {name: Odd, type: consistent-hashing-thing, proxies: [HK 1]}
  - {name: Providers, type: select, use: [their-provider], proxies: [HK 2]}
rule-providers:
  ads: {type: http, behavior: domain, url: "https://lists.example.com/ads.txt", interval: 86400}
  fast: {type: http, behavior: domain, format: mrs, url: "https://lists.example.com/fast.mrs"}
  same: {type: http, behavior: domain, url: "https://lists.example.com/same.txt"}
  other: {type: http, behavior: domain, url: "https://lists.example.com/other.txt"}
rules:
  - RULE-SET,ads,REJECT
  - RULE-SET,fast,DIRECT
  - RULE-SET,same,Proxy
  - RULE-SET,other,Proxy
  - DOMAIN-SUFFIX,netflix.com,Streaming
  - DOMAIN-SUFFIX,us.example,Only US
  - DOMAIN,chain.example,Chain
  - DOMAIN,mine.example,Mine
  - SUB-RULE,(NETWORK,udp),udp-table
  - IN-NAME,lan,DIRECT
  - NOT-A-RULE
  - GEOIP,CN,DIRECT
  - MATCH,Proxy
`

func providerRouting(t *testing.T) *node.ClashRouting {
	t.Helper()
	res, err := node.ParseSubscription([]byte(providerConfig))
	if err != nil {
		t.Fatal(err)
	}
	if res.Routing == nil || len(res.Nodes) != 3 {
		t.Fatalf("routing %v, %d lines", res.Routing, len(res.Nodes))
	}
	return res.Routing
}

func routingInput(lines map[string]string) SubRoutingInput {
	mine := map[string]bool{"Mine": true}
	sets := map[string]RuleSet{
		"same":  {Name: "same", URL: "https://lists.example.com/same.txt"},
		"other": {Name: "other", URL: "https://elsewhere.example.com/other.txt"},
	}
	return SubRoutingInput{
		Sub:     Subscription{Name: "Air", RulesAndGroups: true},
		Lines:   lines,
		Yours:   func(n string) bool { return mine[n] },
		Others:  func(string) bool { return false },
		RuleSet: func(n string) (RuleSet, bool) { rs, ok := sets[n]; return rs, ok },
	}
}

func TestSubscriptionRouting(t *testing.T) {
	// The person renamed and filtered: HK 2 is out, US 1 is "🇺🇸 US 1".
	lines := map[string]string{"HK 1": "HK 1", "US 1": "🇺🇸 US 1"}
	out := SubscriptionRouting(providerRouting(t), routingInput(lines))

	groups := map[string]Group{}
	var names []string
	for _, g := range out.Groups {
		groups[g.Name] = g
		names = append(names, g.Name)
	}
	if want := []string{"Proxy", "Auto", "Streaming", "Only US", "Odd"}; !slices.Equal(names, want) {
		t.Fatalf("groups %q, want %q", names, want)
	}
	if got := groups["Proxy"].Proxies; !slices.Equal(got, []string{"Auto", "HK 1", "🇺🇸 US 1", "DIRECT"}) {
		t.Fatalf("Proxy members %q", got)
	}
	if a := groups["Auto"]; a.Type != GroupURLTest || a.Interval != "300s" || a.URL != "http://cp.cloudflare.com" {
		t.Fatalf("Auto %+v", a)
	}
	if got := groups["Streaming"].Proxies; !slices.Equal(got, []string{"🇺🇸 US 1", "Proxy"}) {
		t.Fatalf("Streaming members %q", got)
	}
	if g := groups["Odd"]; g.Type != GroupSelect {
		t.Fatalf("Odd %+v", g)
	}

	wantRules := []string{
		"RULE-SET,ads,REJECT",
		"RULE-SET,same,Proxy",
		"DOMAIN-SUFFIX,netflix.com,Streaming",
		"DOMAIN-SUFFIX,us.example,Only US",
		"DOMAIN,chain.example,Chain", // relay left out: the caller sends it to Via
		"DOMAIN,mine.example,Mine",   // the person's own group
		"GEOIP,CN,DIRECT",
	}
	if !slices.Equal(out.Rules, wantRules) {
		t.Fatalf("rules\n%q\nwant\n%q", out.Rules, wantRules)
	}
	// "same" is the person's own list (one address): used, not added.
	if len(out.RuleSets) != 1 || out.RuleSets[0].Name != "ads" || out.RuleSets[0].Interval != "86400s" {
		t.Fatalf("rule sets %+v", out.RuleSets)
	}

	codes := map[string]bool{}
	for _, s := range out.Skipped {
		codes[s.Code+":"+s.Key] = true
		if s.Reason == "" {
			t.Errorf("skip %+v without reason", s)
		}
	}
	for _, want := range []string{
		"rule_provider:fast", "rule_set_taken:other", "relay:Chain", "group_name_taken:Mine",
		"group_type:consistent-hashing-thing", "group_provider:Providers", "group_empty:Providers",
		"rule_provider:other", "sub_rule:", "invalid_rule:", "final:",
	} {
		if !codes[want] {
			t.Errorf("no skip %s in %v", want, codes)
		}
	}
}

// A group whose lines are all filtered out goes, and so do members
// naming it; rules naming it are left for the caller's Via.
func TestSubscriptionRoutingEmptyGroups(t *testing.T) {
	out := SubscriptionRouting(providerRouting(t), routingInput(map[string]string{"HK 1": "HK 1", "HK 2": "HK 2"}))
	for _, g := range out.Groups {
		if g.Name == "Only US" || g.Name == "Streaming" && len(g.Proxies) != 1 {
			t.Fatalf("group %+v", g)
		}
	}
	found := false
	for _, s := range out.Skipped {
		found = found || s.Code == "group_empty" && s.Key == "Only US"
	}
	if !found {
		t.Fatalf("skipped %+v", out.Skipped)
	}
}

// The person's removed groups stay out; a group another subscription
// has takes another name, and its rules and members follow.
func TestSubscriptionRoutingRemovedAndRenamed(t *testing.T) {
	in := routingInput(map[string]string{"HK 1": "HK 1", "HK 2": "HK 2", "US 1": "US 1"})
	in.Sub.SkipGroups = []string{"Streaming"}
	in.Others = func(n string) bool { return n == "Auto" }
	out := SubscriptionRouting(providerRouting(t), in)
	if !reflect.DeepEqual(out.Renamed, map[string]string{"Auto": "Auto 2"}) {
		t.Fatalf("renamed %v", out.Renamed)
	}
	for _, g := range out.Groups {
		if g.Name == "Streaming" {
			t.Fatal("removed group came back")
		}
		if g.Name == "Proxy" && g.Proxies[0] != "Auto 2" {
			t.Fatalf("Proxy members %q", g.Proxies)
		}
	}
	if !slices.Contains(out.Rules, "DOMAIN-SUFFIX,netflix.com,Streaming") {
		t.Fatalf("rules %q", out.Rules) // the caller sends it to Via
	}
	rc := &node.ClashRouting{ProxyGroups: []map[string]any{{"name": "Auto", "type": "select", "proxies": []any{"HK 1"}}},
		Rules: []string{"DOMAIN,a.example,Auto,no-resolve", "IP-CIDR,1.0.0.0/8,Auto,no-resolve"}}
	out = SubscriptionRouting(rc, in)
	if want := []string{"DOMAIN,a.example,Auto 2,no-resolve", "IP-CIDR,1.0.0.0/8,Auto 2,no-resolve"}; !slices.Equal(out.Rules, want) {
		t.Fatalf("rules %q, want %q", out.Rules, want)
	}
}

// The new subscription fields keep through a save.
func TestSubscriptionRoutingFields(t *testing.T) {
	var p Profile
	if err := yaml.Unmarshal([]byte("subscriptions:\n  - {name: Air, url: 'https://a.example/s', rules_and_groups: true, skip_groups: [Ads]}\n"), &p); err != nil {
		t.Fatal(err)
	}
	s := p.Subscriptions[0]
	if !s.RulesAndGroups || !slices.Equal(s.SkipGroups, []string{"Ads"}) {
		t.Fatalf("%+v", s)
	}
}
