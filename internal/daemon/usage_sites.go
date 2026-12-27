package daemon

import (
	"net/netip"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/chenhg5/linker/internal/api"
)

// Data usage by site, on iPhone only: a Packet Tunnel is not told which
// app made a connection, so there the site stands in for it. Elsewhere no
// site is written down: the request history stays in memory.

// Limits on what is kept. A day or hour holds up to twice as many sites as
// it keeps; past that the smallest go under usageOther, so a site that
// starts late in the day is not lost to the first ones seen.
const (
	usageDaySites  = 50
	usageHourSites = 25
	usageSiteLines = 8  // lines per site; more go under usageOther
	usageSiteDays  = 31 // days that keep sites (the longest range is 30)
)

// usageSites is bytes [up, down] by site, then by line (a node, DIRECT).
// The site "" is connections to an address without a name.
type usageSites map[string]map[string]*[2]int64

// siteOf is host's site: its registrable domain by the public suffix list
// (www.example.co.uk is example.co.uk), the name itself when it has none
// (localhost), "" for an address or no host.
func siteOf(host string) string {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if _, err := netip.ParseAddr(strings.Trim(name, "[]")); err == nil {
		return ""
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(name); err == nil {
		return d
	}
	return name
}

// countSite adds bytes to the day's and hour's site, by line.
func (u *usageLog) countSite(day, hour, site, via string, up, down int64) {
	if !u.sites || up <= 0 && down <= 0 {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	add := func(buckets map[string]*usageDay, key string, limit int) {
		d := buckets[key]
		if d == nil {
			return // countAt made it
		}
		if d.Sites == nil {
			d.Sites = usageSites{}
		}
		d.Sites.add(site, via, max(up, 0), max(down, 0))
		if len(d.Sites) > 2*limit {
			d.Sites.fold(limit)
		}
	}
	add(u.days, day, usageDaySites)
	add(u.hours, hour, usageHourSites)
	u.dirty = true
}

func (m usageSites) add(site, line string, up, down int64) {
	lines := m[site]
	if lines == nil {
		lines = map[string]*[2]int64{}
		m[site] = lines
	}
	if lines[line] == nil && len(lines) >= usageSiteLines {
		line = usageOther
	}
	v := lines[line]
	if v == nil {
		v = new([2]int64)
		lines[line] = v
	}
	v[0] += up
	v[1] += down
}

// total is a site's bytes over its lines.
func (m usageSites) total(site string) (n [2]int64) {
	for _, v := range m[site] {
		n[0] += v[0]
		n[1] += v[1]
	}
	return n
}

// fold keeps the keep largest sites and puts the others under usageOther.
func (m usageSites) fold(keep int) {
	size := map[string]int64{}
	var names []string
	for s := range m {
		if s != usageOther {
			n := m.total(s)
			size[s] = n[0] + n[1]
			names = append(names, s)
		}
	}
	if len(names) <= keep {
		return
	}
	sort.Slice(names, func(i, j int) bool {
		if size[names[i]] != size[names[j]] {
			return size[names[i]] > size[names[j]]
		}
		return names[i] < names[j]
	})
	for _, s := range names[keep:] {
		for line, v := range m[s] {
			m.add(usageOther, line, v[0], v[1])
		}
		delete(m, s)
	}
}

// totals is the bytes by site, as the other dimensions keep them.
func (m usageSites) totals() map[string]*[2]int64 {
	out := make(map[string]*[2]int64, len(m))
	for s := range m {
		n := m.total(s)
		out[s] = &n
	}
	return out
}

// pruneSites drops sites older than usageSiteDays; u.mu is held.
func (u *usageLog) pruneSites(now time.Time) {
	cut := now.AddDate(0, 0, -usageSiteDays+1).Format(time.DateOnly)
	for d, day := range u.days {
		if d < cut {
			day.Sites = nil
		}
	}
}

// siteLines says, for each item of a series by site, which lines carried
// it in the buckets keys. Sites that are no item of their own add to other.
func siteLines(items []api.UsageSeriesItem, src map[string]*usageDay, keys []string) {
	own := map[string]int{}
	other := -1
	for i, it := range items {
		if it.Other {
			other = i
		} else {
			own[it.Name] = i
		}
	}
	sums := make([]map[string]*[2]int64, len(items))
	for _, k := range keys {
		if src[k] == nil {
			continue
		}
		for site, lines := range src[k].Sites {
			i, ok := own[site]
			if !ok {
				if i = other; i < 0 {
					continue
				}
			}
			if sums[i] == nil {
				sums[i] = map[string]*[2]int64{}
			}
			merge(sums[i], lines)
		}
	}
	for i := range items {
		items[i].Lines = usageItems(sums[i])
	}
}
