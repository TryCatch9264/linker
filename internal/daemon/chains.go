package daemon

import (
	"fmt"
	"slices"
	"strings"

	"github.com/chenhg5/linker/internal/api"
	"github.com/chenhg5/linker/internal/profile"
)

// Chains lists the chained lines in profile order, with what each is
// missing now.
func (s *Service) Chains() (api.ChainList, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := api.ChainList{Chains: []api.Chain{}}
	r, err := s.resolve(s.prof)
	if err != nil {
		// Still list them as written, so they can be fixed.
		for _, c := range s.prof.ChainedLines {
			out.Chains = append(out.Chains, api.Chain{Name: c.Line(), Named: c.Name != "", Entry: c.Entry, Exit: c.Exit})
		}
		return out, nil
	}
	for _, c := range r.ChainStates {
		out.Chains = append(out.Chains, api.Chain{Name: c.Line, Named: c.Name != "", Entry: c.Entry, Exit: c.Exit, Missing: c.Missing})
	}
	return out, nil
}

// SetChain adds a chained line, or changes the one req.Old names. What
// names a chain whose name changes follows the new name. The entry and
// exit must exist now: a name that does not is refused as a typo.
func (s *Service) SetChain(req api.ChainSet) (api.Change, error) {
	c := profile.Chain{Name: strings.TrimSpace(req.Name), Entry: strings.TrimSpace(req.Entry), Exit: strings.TrimSpace(req.Exit)}
	if c.Entry == "" || c.Exit == "" {
		return api.Change{}, errorf(api.CodeBadRequest, "give --entry (a line, group or chain) and --exit (a line)", "a chain needs an entry and an exit")
	}
	if c.Name == profile.ChainName(c.Entry, c.Exit) {
		c.Name = "" // the default name: keep it following the hops
	}
	line := c.Line()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.prof.Clone()
	sm := sum(api.SumChainAdded, "chain %q added: %s → %s", "name", line, "entry", c.Entry, "exit", c.Exit)
	if req.Old == "" {
		if p.ChainIndex(line) >= 0 {
			return api.Change{}, reason(errorf(api.CodeInvalid, "give it another --name, or change that chain with --old", "there is already a chain %q", line), api.ReasonChainExists, "name", line)
		}
		p.ChainedLines = append(p.ChainedLines, c)
	} else {
		i := p.ChainIndex(req.Old)
		if i < 0 {
			return api.Change{}, reason(errorf(api.CodeNotFound, "`linker chain list` shows chains", "no chain %q", req.Old), api.ReasonChainNotFound, "name", req.Old)
		}
		if j := p.ChainIndex(line); j >= 0 && j != i {
			return api.Change{}, reason(errorf(api.CodeInvalid, "give it another --name", "there is already a chain %q", line), api.ReasonChainExists, "name", line)
		}
		c.Unknown = p.ChainedLines[i].Unknown
		p.ChainedLines[i] = c
		if line != req.Old {
			renameRefs(p, map[string]string{req.Old: line})
		}
		sm = sum(api.SumChainChanged, "chain %q: %s → %s", "name", line, "entry", c.Entry, "exit", c.Exit)
	}
	if _, err := s.resolve(p); err != nil {
		return api.Change{}, errorf(api.CodeInvalid, "the entry is a line, group or chain; the exit is a line (`linker node list`)", "%v", err)
	}
	ch, err := s.apply(p, req.DryRun, sm)
	if err == nil && req.Old != "" && line != req.Old && !req.DryRun {
		s.renameSelections(map[string]string{req.Old: line})
	}
	return ch, err
}

// RemoveChain removes a chained line. Groups that list it lose it, as
// with a removed line; anything else that names it (a rule, a listener,
// the global policy, a via, another chain, a network policy) has to be
// changed first.
func (s *Service) RemoveChain(req api.ChainRemove) (api.Change, error) {
	return s.ChangeProfileWithBackup(sum(api.SumChainRemoved, "chain %s removed", "name", req.Name), req.DryRun, func(p *profile.Profile) error {
		i := p.ChainIndex(req.Name)
		if i < 0 {
			return reason(errorf(api.CodeNotFound, "`linker chain list` shows chains", "no chain %q", req.Name), api.ReasonChainNotFound, "name", req.Name)
		}
		var refs []string
		for _, w := range nodeRefs(p, req.Name) {
			if !strings.HasPrefix(w, "group ") && w != "nickname" {
				refs = append(refs, w)
			}
		}
		if len(refs) > 0 {
			e := errorf(api.CodeInvalid, "change or remove these first", "chain %q is still in use (%d reference(s))", req.Name, len(refs))
			e.Details = refs
			return reason(e, api.ReasonChainInUse, "name", req.Name, "count", len(refs))
		}
		p.ChainedLines = slices.Delete(p.ChainedLines, i, i+1)
		if len(p.ChainedLines) == 0 {
			p.ChainedLines = nil
		}
		for g := range p.Groups {
			p.Groups[g].Proxies = slices.DeleteFunc(p.Groups[g].Proxies, func(m string) bool { return m == req.Name })
		}
		delete(p.Nicknames, req.Name)
		return nil
	})
}

// chainRefs lists the chains in p that use name as their entry or exit.
func chainRefs(p *profile.Profile, name string) []string {
	var out []string
	for _, c := range p.ChainedLines {
		switch name {
		case c.Entry:
			out = append(out, fmt.Sprintf("chain %s (entry)", c.Line()))
		case c.Exit:
			out = append(out, fmt.Sprintf("chain %s (exit)", c.Line()))
		}
	}
	return out
}

// renameChainHops points chains at renamed lines and groups. An unnamed
// chain is named after its hops, so its name changes with them: renamed
// gets that change too, for what names the chain.
func renameChainHops(p *profile.Profile, renamed map[string]string) {
	for range len(p.ChainedLines) + 1 { // a chain's entry can be a chain renamed just now
		changed := false
		for i := range p.ChainedLines {
			c := &p.ChainedLines[i]
			old := c.Line()
			if n, ok := renamed[c.Entry]; ok {
				c.Entry, changed = n, true
			}
			if n, ok := renamed[c.Exit]; ok {
				c.Exit, changed = n, true
			}
			if line := c.Line(); line != old {
				renamed[old] = line
			}
		}
		if !changed {
			return
		}
	}
}
