package daemon

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chenhg5/linker/internal/core"
)

func TestSiteOf(t *testing.T) {
	for host, want := range map[string]string{
		"www.youtube.com":              "youtube.com",
		"rr3---sn-abc.googlevideo.com": "googlevideo.com",
		"API.Example.co.uk.":           "example.co.uk",
		"a.b.example.com.cn":           "example.com.cn",
		"someone.github.io":            "someone.github.io", // a public suffix: each is its own site
		"localhost":                    "localhost",
		"203.0.113.5":                  "",
		"2001:db8::1":                  "",
		"[2001:db8::1]":                "",
		"":                             "",
	} {
		if got := siteOf(host); got != want {
			t.Errorf("siteOf(%q) = %q, want %q", host, got, want)
		}
	}
	if r := toRequest(core.Connection{Host: "www.youtube.com"}, true); r.Site != "youtube.com" {
		t.Errorf("request site = %q", r.Site)
	}
}

func newSiteLog(t *testing.T) (*usageLog, string) {
	path := filepath.Join(t.TempDir(), "stats.json")
	u := &usageLog{noLocals: true, sites: true}
	u.load(path)
	return u, path
}

func (u *usageLog) countBoth(day, hour, site, via string, up, down int64) {
	u.countAt(day, hour, usageOther, via, up, down)
	u.countSite(day, hour, site, via, up, down)
}

func TestUsageSeriesBySite(t *testing.T) {
	u, path := newSiteLog(t)
	now := time.Now()
	day, hour := now.Format(time.DateOnly), now.Format(usageHourLayout)
	u.countBoth(day, hour, "youtube.com", "jp-1", 10, 1000)
	u.countBoth(day, hour, "youtube.com", "DIRECT", 1, 50)
	u.countBoth(day, hour, "example.cn", "DIRECT", 2, 300)
	u.countBoth(day, hour, "", "jp-1", 3, 20)
	u.countBoth(day, hour, "small.example", "DIRECT", 0, 5)
	u.save()
	re := &usageLog{noLocals: true, sites: true} // it survives a restart
	re.load(path)
	for _, rng := range []string{"today", "7d", "30d"} {
		s := re.series(now, "site", rng, 3, nil)
		if len(s.Items) != 4 || s.Down != 1375 || s.Up != 16 {
			t.Fatalf("%s: %d items, %d/%d", rng, len(s.Items), s.Up, s.Down)
		}
		yt := s.Items[0]
		if yt.Name != "youtube.com" || yt.Down != 1050 || len(yt.Lines) != 2 || yt.Lines[0].Name != "jp-1" || yt.Lines[0].Down != 1000 || yt.Lines[1].Name != "DIRECT" || yt.Lines[1].Down != 50 {
			t.Fatalf("%s: youtube.com = %+v", rng, yt)
		}
		if s.Items[2].Name != "" || s.Items[2].Other { // addresses without a name
			t.Fatalf("%s: addresses = %+v", rng, s.Items[2])
		}
		// Past top: under Other, with its lines.
		if o := s.Items[3]; !o.Other || o.Down != 5 || len(o.Lines) != 1 || o.Lines[0].Name != "DIRECT" {
			t.Fatalf("%s: other = %+v", rng, o)
		}
	}
	// The other dimensions carry no lines.
	if s := re.series(now, "line", "7d", 10, nil); s.Items[0].Lines != nil {
		t.Fatalf("by line has lines: %+v", s.Items[0])
	}
}

// A day keeps the largest sites: one that starts late is not lost to the
// many small ones before it, no byte is lost, and the file stays small.
func TestUsageSiteLimits(t *testing.T) {
	u, path := newSiteLog(t)
	now := time.Now()
	for d := 0; d < usageDays; d++ {
		at := now.AddDate(0, 0, -d)
		day, hour := at.Format(time.DateOnly), at.Format(usageHourLayout)
		for i := 0; i < 1000; i++ {
			u.countBoth(day, hour, fmt.Sprintf("site-%018d.example", i), fmt.Sprintf("line %d", i%3), 0, 1)
		}
		u.countBoth(day, hour, "late.example", "line 1", 0, 1_000_000)
		for i := 0; i < 1000; i++ {
			u.countBoth(day, hour, fmt.Sprintf("more-%018d.example", i), "DIRECT", 0, 1)
			u.countBoth(day, hour, "late.example", fmt.Sprintf("line %d", i), 0, 1)
		}
	}
	today := u.days[now.Format(time.DateOnly)]
	if n := len(today.Sites); n > 2*usageDaySites+1 {
		t.Errorf("a day holds %d sites", n)
	}
	if n := len(today.Sites["late.example"]); n > usageSiteLines+1 {
		t.Errorf("a site holds %d lines", n)
	}
	s := u.series(now, "site", "today", 1, nil)
	if s.Items[0].Name != "late.example" || s.Items[0].Down != 1_001_000 || s.Down != 1_003_000 {
		t.Errorf("late site = %s %d of %d", s.Items[0].Name, s.Items[0].Down, s.Down)
	}
	u.save()
	if old := u.days[now.AddDate(0, 0, -usageSiteDays).Format(time.DateOnly)]; old == nil || old.Sites != nil {
		t.Errorf("a day past %d keeps its totals and no sites: %+v", usageSiteDays, old)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > 512<<10 {
		t.Errorf("stats.json is %d bytes", st.Size())
	}
	if m := st.Mode().Perm(); m&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("stats.json has mode %v", m)
	}
}

// Only the iPhone app writes sites down; elsewhere the history stays in
// memory and by=site says so.
func TestSitesCountedOnIPhoneOnly(t *testing.T) {
	for platform, want := range map[string]bool{"": false, PlatformAndroid: false, PlatformIOS: true} {
		on := false
		s, err := New(Config{Home: t.TempDir(), Core: fakeCore{on: &on}, Platform: platform})
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		day, hour := now.Format(time.DateOnly), now.Format(usageHourLayout)
		s.usage.countBoth(day, hour, "example.com", "DIRECT", 1, 2)
		if got := s.usage.days[day].Sites != nil; got != want {
			t.Errorf("platform %q: sites kept = %v, want %v", platform, got, want)
		}
		if _, err := s.UsageSeries(url.Values{"by": {"site"}}); (err == nil) != want {
			t.Errorf("platform %q: by=site: %v", platform, err)
		}
	}
}
