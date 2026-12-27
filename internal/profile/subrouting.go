package profile

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/chenhg5/linker/internal/node"
)

// SubRouting is what a subscription with rules_and_groups brings besides
// its lines: the provider's policy groups, rules and rule lists, ready to
// lay over a profile as a module. Rules name the groups by their names
// here (Renamed says which changed), the profile's groups or lines,
// DIRECT or REJECT; the caller sends any other policy where the module's
// Via says, as for any module.
type SubRouting struct {
	Groups   []Group
	Rules    []string
	RuleSets []RuleSet
	Skipped  []ModuleSkip
	// Renamed are groups that took another name, because another
	// subscription's group has theirs: provider name -> name here.
	Renamed map[string]string
}

// Sections of a Clash config, as skips name them.
const (
	SectionProxyGroups   = "proxy-groups"
	SectionRules         = "rules"
	SectionRuleProviders = "rule-providers"
)

// SubRoutingInput is what SubscriptionRouting needs to know of the
// profile it will lay over.
type SubRoutingInput struct {
	// Sub is the subscription (its name and SkipGroups).
	Sub Subscription
	// Lines maps a line's name in the subscription (the provider's) to
	// its name in the profile, for the lines the profile keeps.
	Lines map[string]string
	// Yours says whether the person's profile has a group or line of
	// this name: theirs wins.
	Yours func(name string) bool
	// Others says whether another subscription's routing, laid before
	// this one, has a group of this name: this one's takes another.
	Others func(name string) bool
	// RuleSet is the profile's rule list of this name, if any.
	RuleSet func(name string) (RuleSet, bool)
}

// SubscriptionRouting converts a subscription's Clash routing (see
// SubRouting). A group whose members are all gone, a relay, an option
// Linker lacks and a rule it cannot carry are skipped with a reason, as a
// module's parts are; the provider's final rule (MATCH) is never taken:
// the person's own stays.
func SubscriptionRouting(c *node.ClashRouting, in SubRoutingInput) SubRouting {
	var out SubRouting
	if c == nil {
		return out
	}
	skipped := func(section string, line int, code, key string) {
		out.Skipped = append(out.Skipped, skip(section, line, code, key))
	}

	// Rule lists: the provider's http lists. One the person has under the
	// same name is used when it is the same list, else the provider's is
	// left out (and the rules naming it).
	lists := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(c.RuleProviders)) {
		rs, w := clashRuleSet(name, c.RuleProviders[name])
		if w != nil {
			skipped(SectionRuleProviders, 0, "rule_provider", name)
			continue
		}
		if mine, ok := in.RuleSet(name); ok {
			if mine.URL != rs.URL {
				skipped(SectionRuleProviders, 0, "rule_set_taken", name)
				continue
			}
		} else {
			out.RuleSets = append(out.RuleSets, rs)
		}
		lists[name] = true
	}

	// Groups: names first, so members and rules can name any of them.
	removed := map[string]bool{}
	for _, g := range in.Sub.SkipGroups {
		removed[g] = true
	}
	names := map[string]string{} // provider name -> name here, for groups taken
	taken := map[string]bool{}
	var order []string
	for i, g := range c.ProxyGroups {
		name := strings.TrimSpace(fmt.Sprint(g["name"]))
		switch {
		case name == "" || g["name"] == nil:
			skipped(SectionProxyGroups, i+1, "invalid_group", "")
			continue
		case names[name] != "" || slices.Contains(order, name):
			skipped(SectionProxyGroups, i+1, "invalid_group", name)
			continue
		case removed[name]:
			skipped(SectionProxyGroups, i+1, "group_removed", name)
			continue
		case in.Yours(name):
			skipped(SectionProxyGroups, i+1, "group_name_taken", name)
			continue
		case fmt.Sprint(g["type"]) == "relay":
			skipped(SectionProxyGroups, i+1, "relay", name)
			continue
		}
		here := name
		for n := 2; in.Others(here) || in.Yours(here) || taken[here]; n++ {
			here = name + " " + strconv.Itoa(n)
		}
		if here != name {
			if out.Renamed == nil {
				out.Renamed = map[string]string{}
			}
			out.Renamed[name] = here
		}
		names[name] = here
		taken[here] = true
		order = append(order, name)
	}
	byName := map[string]map[string]any{}
	at := map[string]int{}
	for i, g := range c.ProxyGroups {
		name := strings.TrimSpace(fmt.Sprint(g["name"]))
		if _, ok := names[name]; ok {
			if _, dup := byName[name]; !dup {
				byName[name], at[name] = g, i+1
			}
		}
	}
	// A group with no member left is left out, and so are members naming
	// it: repeat until none goes.
	members := map[string][]string{}
	for _, name := range order {
		g := byName[name]
		for _, m := range stringList(node.ClashProxy(g)["proxies"]) {
			members[name] = append(members[name], normalizePolicy(m))
		}
		if len(stringList(node.ClashProxy(g)["use"])) > 0 {
			skipped(SectionProxyGroups, at[name], "group_provider", name)
		}
	}
	live := func(m string) bool {
		if m == PolicyDirect || m == PolicyReject {
			return true
		}
		if _, ok := names[m]; ok {
			return true
		}
		return in.Lines[m] != ""
	}
	for changed := true; changed; {
		changed = false
		for _, name := range order {
			if _, ok := names[name]; !ok {
				continue
			}
			if !slices.ContainsFunc(members[name], live) {
				delete(names, name)
				skipped(SectionProxyGroups, at[name], "group_empty", name)
				changed = true
			}
		}
	}
	for _, name := range order {
		here, ok := names[name]
		if !ok {
			continue
		}
		grp, warns := clashGroup(byName[name])
		grp.Name = here
		if len(warns) > 0 && grp.Type == GroupSelect && fmt.Sprint(byName[name]["type"]) != "select" {
			skipped(SectionProxyGroups, at[name], "group_type", fmt.Sprint(byName[name]["type"]))
		}
		for _, m := range members[name] {
			switch {
			case m == PolicyDirect || m == PolicyReject:
				grp.Proxies = append(grp.Proxies, m)
			case names[m] != "":
				grp.Proxies = append(grp.Proxies, names[m])
			case in.Lines[m] != "":
				grp.Proxies = append(grp.Proxies, in.Lines[m])
			}
		}
		grp.Proxies = slices.Compact(grp.Proxies)
		out.Groups = append(out.Groups, grp)
	}

	// Rules, in order, up to a module's limit.
	for i, line := range c.Rules {
		if len(out.Rules) == MaxModuleRules {
			skipped(SectionRules, 0, "too_many", strconv.Itoa(MaxModuleRules))
			break
		}
		r, err := ParseRule(line)
		if err != nil {
			skipped(SectionRules, i+1, "invalid_rule", "")
			continue
		}
		code, key := "", ""
		r.Walk(func(c Rule) {
			switch {
			case code != "":
			case c.Type == RuleRuleSet && !lists[c.Value]:
				code, key = "rule_provider", c.Value
			case c.Type == RuleInboundName:
				code = "invalid_rule"
			}
		})
		switch {
		case r.Type == RuleMatch:
			code = "final"
		case r.Type == RuleSubRule:
			code = "sub_rule"
		}
		if code != "" {
			skipped(SectionRules, i+1, code, key)
			continue
		}
		if here, ok := names[r.Policy]; ok && here != r.Policy {
			out.Rules = append(out.Rules, withPolicy(r, here))
		} else {
			out.Rules = append(out.Rules, r.Line)
		}
	}
	return out
}

// withPolicy is r's line with another policy.
func withPolicy(r Rule, policy string) string {
	body, nr := strings.CutSuffix(r.Line, ",no-resolve")
	body = strings.TrimSuffix(body, ","+r.Policy)
	line := body + "," + policy
	if nr {
		line += ",no-resolve"
	}
	return line
}
