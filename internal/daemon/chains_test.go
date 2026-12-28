package daemon

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chenhg5/linker/internal/api"
	"github.com/chenhg5/linker/internal/profile"
)

// chainService has subscription Air (whose lines serve sets), a line of
// the profile's own (Home) and groups Proxy (all lines) and Entry.
func chainService(t *testing.T) (*Service, func(...string)) {
	t.Helper()
	var mu sync.Mutex
	lines := []string{"HK-1", "JP-1"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Write([]byte(providerYAML(lines...)))
	}))
	t.Cleanup(srv.Close)
	s, _ := newHistService(t)
	var req api.SubscriptionAdd
	req.Name, req.URL, req.Group, req.Update = "Air", srv.URL, "Proxy", true
	if _, err := s.AddSubscription(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	cur := s.GetProfile(true)
	y := "proxies:\n" + strings.Replace(trojanLine("Home", 20443, "mine"), "sni: example.com", "tls: {enabled: true, sni: example.com}", 1) +
		subscriptionsBlock(t, cur.YAML) + `groups:
  - {name: Proxy, type: select, proxies: [Home], use: [Air]}
  - {name: Entry, type: select, proxies: [HK-1, Home]}
rules:
  - MATCH,Proxy
`
	if _, err := s.PutProfile(api.Profile{YAML: y, Revision: cur.Revision}); err != nil {
		t.Fatalf("%v\n%s", err, y)
	}
	serve := func(names ...string) {
		mu.Lock()
		lines = names
		mu.Unlock()
		if _, err := s.UpdateSubscriptions(context.Background(), []string{"Air"}); err != nil {
			t.Fatal(err)
		}
	}
	return s, serve
}

func chainsOf(t *testing.T, s *Service) map[string]api.Chain {
	t.Helper()
	l, err := s.Chains()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]api.Chain{}
	for _, c := range l.Chains {
		out[c.Name] = c
	}
	return out
}

func TestChainedLinesService(t *testing.T) {
	s, serve := chainService(t)
	must := func(_ api.Change, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Typos are refused, and dry runs change nothing.
	for _, req := range []api.ChainSet{{Entry: "Nope", Exit: "JP-1"}, {Entry: "Entry", Exit: "Nope"}, {Entry: "Home", Exit: "Proxy"}} {
		if _, err := s.SetChain(req); err == nil {
			t.Errorf("%+v accepted", req)
		}
	}
	must(s.SetChain(api.ChainSet{Entry: "Entry", Exit: "JP-1", DryRun: true}))
	if len(chainsOf(t, s)) != 0 {
		t.Fatal("dry run saved a chain")
	}
	must(s.SetChain(api.ChainSet{Entry: "Entry", Exit: "JP-1"}))
	must(s.SetChain(api.ChainSet{Name: "Far", Entry: "Entry → JP-1", Exit: "Home"}))
	if _, err := s.SetChain(api.ChainSet{Entry: "Entry", Exit: "JP-1"}); err == nil {
		t.Error("a second chain of the same name")
	}
	if _, err := s.SetChain(api.ChainSet{Old: "Far", Name: "Far", Entry: "Far", Exit: "Home"}); err == nil {
		t.Error("a chain through itself")
	}
	must(s.SetGroup(api.GroupSet{Group: profile.Group{Name: "Chains", Type: profile.GroupSelect, Proxies: []string{"Far", "Entry → JP-1"}}}))

	// Lines lists them as chains; they can't be shared as servers.
	nodes, err := s.Nodes(false)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(nodes.Nodes, func(n api.NodeInfo) bool { return n.Name == "Far" })
	if i < 0 || nodes.Nodes[i].Source != "chain" || nodes.Nodes[i].Chain == nil || nodes.Nodes[i].Chain.Exit != "Home" || nodes.Nodes[i].Via != "Entry → JP-1" {
		t.Fatalf("Far in the node list: %+v", nodes.Nodes)
	}
	if _, err := s.NodeShare("Far", false); err == nil || !strings.Contains(err.Error(), "chained line") {
		t.Errorf("share a chain: %v", err)
	}
	if res, err := s.NodesExport(api.NodesExport{Format: "clash"}, false); err != nil || strings.Contains(res.Content, "Far") {
		t.Errorf("export: %v", err)
	}

	// The group a chain enters by can't go while the chain uses it; a
	// renamed group is followed, and so is the unnamed chain's name.
	if _, err := s.RemoveGroup(api.GroupRemove{Name: "Entry"}); err == nil || !strings.Contains(strings.Join(err.(*api.Error).Details, ";"), "chain Entry → JP-1 (entry)") {
		t.Errorf("remove the entry group: %v", err)
	}
	must(s.SetGroup(api.GroupSet{OldName: "Entry", Group: profile.Group{Name: "In", Type: profile.GroupSelect, Proxies: []string{"HK-1", "Home"}}}))
	cs := chainsOf(t, s)
	if c := cs["In → JP-1"]; c.Entry != "In" || cs["Far"].Entry != "In → JP-1" {
		t.Fatalf("after renaming the entry group: %+v", cs)
	}
	if m := groupMembers(s, "Chains"); !slices.Contains(m, "In → JP-1") {
		t.Errorf("group lost the renamed chain: %v", m)
	}

	// A subscription update drops the exit: the profile still loads, the
	// chain (and the one through it) is unavailable; it's back with it.
	serve("HK-1")
	cs = chainsOf(t, s)
	if cs["In → JP-1"].Missing != "JP-1" || cs["Far"].Missing != "In → JP-1" {
		t.Fatalf("after JP-1 went: %+v", cs)
	}
	if _, err := s.resolve(s.prof); err != nil {
		t.Fatalf("the profile no longer resolves: %v", err)
	}
	serve("HK-1", "JP-1")
	if cs = chainsOf(t, s); cs["Far"].Missing != "" || cs["In → JP-1"].Missing != "" {
		t.Fatalf("after JP-1 came back: %+v", cs)
	}

	// Rename, then remove: refused while another chain enters by it;
	// groups that list it just lose it.
	must(s.SetChain(api.ChainSet{Old: "In → JP-1", Name: "Tokyo", Entry: "In", Exit: "JP-1"}))
	if cs = chainsOf(t, s); cs["Far"].Entry != "Tokyo" || !cs["Tokyo"].Named {
		t.Fatalf("after the rename: %+v", cs)
	}
	if _, err := s.RemoveChain(api.ChainRemove{Name: "Tokyo"}); err == nil {
		t.Error("removed a chain another one enters by")
	}
	must(s.RemoveChain(api.ChainRemove{Name: "Far"}))
	must(s.RemoveChain(api.ChainRemove{Name: "Tokyo"}))
	if m := groupMembers(s, "Chains"); len(m) != 0 || len(chainsOf(t, s)) != 0 {
		t.Errorf("after removing: group %v, chains %v", m, chainsOf(t, s))
	}
	if _, err := s.RemoveChain(api.ChainRemove{Name: "Tokyo"}); err == nil {
		t.Error("removed a chain that is not there")
	}
}

func groupMembers(s *Service, name string) []string {
	for _, g := range s.GroupConfig().Groups {
		if g.Name == name {
			return g.Proxies
		}
	}
	return nil
}

// Picks of chains follow their renames: a chain renamed by itself, and
// an unnamed chain renamed with the group it enters by.
func TestChainRenamesMovePicks(t *testing.T) {
	s, _ := chainService(t)
	must := func(_ api.Change, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.SetChain(api.ChainSet{Entry: "Entry", Exit: "JP-1"}))
	must(s.SetGroup(api.GroupSet{Group: profile.Group{Name: "Pick", Type: profile.GroupSelect, Proxies: []string{"Home", "Entry → JP-1"}}}))
	must(s.Select(api.SelectRequest{Group: "Pick", Member: "Entry → JP-1"}))
	picked := func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.st.Selected["Pick"]
	}
	must(s.SetGroup(api.GroupSet{OldName: "Entry", Group: profile.Group{Name: "In", Type: profile.GroupSelect, Proxies: []string{"HK-1", "Home"}}}))
	if got := picked(); got != "In → JP-1" {
		t.Fatalf("after renaming the entry group the pick is %q", got)
	}
	must(s.SetChain(api.ChainSet{Old: "In → JP-1", Name: "Tokyo", Entry: "In", Exit: "JP-1"}))
	if got := picked(); got != "Tokyo" {
		t.Fatalf("after renaming the chain the pick is %q", got)
	}
}

// Renames map each chain's hops once, from what they were.
func TestRenameChainHopsOnce(t *testing.T) {
	p := &profile.Profile{ChainedLines: []profile.Chain{
		{Entry: "JP 1", Exit: "US 1"},
		{Name: "Swap", Entry: "A", Exit: "B"},
		{Entry: "JP 1 → US 1", Exit: "B"}, // through the first, unnamed
	}}
	renamed := map[string]string{"JP 1": "JP 2", "JP 2": "JP 3", "A": "B", "B": "A"}
	renameChainHops(p, renamed)
	got := []string{}
	for _, c := range p.ChainedLines {
		got = append(got, c.Entry+"|"+c.Exit)
	}
	want := []string{"JP 2|US 1", "B|A", "JP 2 → US 1|A"}
	if !slices.Equal(got, want) {
		t.Fatalf("hops %q, want %q", got, want)
	}
	if renamed["JP 1 → US 1"] != "JP 2 → US 1" || renamed["JP 1 → US 1 → B"] != "JP 2 → US 1 → A" {
		t.Fatalf("renamed %v", renamed)
	}
}

// An unavailable chain can be renamed; one a sub-rule table names is in
// use; node list takes source chain.
func TestChainUnavailableAndRefs(t *testing.T) {
	s, serve := chainService(t)
	must := func(_ api.Change, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.SetChain(api.ChainSet{Name: "Tok", Entry: "Entry", Exit: "JP-1"}))
	must(s.SetGroup(api.GroupSet{Group: profile.Group{Name: "Pick", Type: profile.GroupSelect, Proxies: []string{"Home", "Tok"}}}))
	serve("HK-1")
	must(s.SetChain(api.ChainSet{Old: "Tok", Name: "Tokyo", Entry: "Entry", Exit: "JP-1"}))
	if cs := chainsOf(t, s); cs["Tokyo"].Missing != "JP-1" {
		t.Fatalf("chains %+v", cs)
	}
	serve("HK-1", "JP-1")

	cur := s.GetProfile(true)
	y := strings.Replace(cur.YAML, "rules:\n", "sub_rules:\n  web:\n    - DOMAIN,a.example,Tokyo\nrules:\n", 1)
	if _, err := s.PutProfile(api.Profile{YAML: y, Revision: cur.Revision}); err != nil {
		t.Fatalf("%v\n%s", err, y)
	}
	_, err := s.RemoveChain(api.ChainRemove{Name: "Tokyo"})
	var e *api.Error
	if !errors.As(err, &e) || e.ReasonCode != api.ReasonChainInUse || !strings.Contains(strings.Join(e.Details, ";"), "sub-rule web") {
		t.Fatalf("remove a chain a sub-rule names: %v", err)
	}

	list, err := s.Nodes(false)
	if err != nil {
		t.Fatal(err)
	}
	only, err := s.filterNodes(list, url.Values{"source": {"chain"}})
	if err != nil || len(only.Nodes) != 1 || only.Nodes[0].Name != "Tokyo" {
		t.Fatalf("source chain: %+v, %v", only, err)
	}
}
