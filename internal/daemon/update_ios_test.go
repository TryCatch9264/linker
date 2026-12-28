package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/chenhg5/linker/internal/api"
	"github.com/chenhg5/linker/internal/version"
)

// On iPhone Linker looks for releases, as the setting says, but leaves
// installing to TestFlight. Android's store does both.
func TestUpdateOnPhones(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Write([]byte(`{"tag_name":"v0.8.0","html_url":"https://example/r","assets":[]}`))
	}))
	defer srv.Close()
	old := version.Version
	defer func() { version.Version = old }()
	version.Version = "v0.7.30"
	phone := func(platform string) *Service {
		on := false
		s, err := New(Config{Home: t.TempDir(), Core: fakeCore{on: &on}, Platform: platform, UpdateAPI: srv.URL + "/latest", UpdateSums: srv.URL + "/fallback"})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	s := phone(PlatformIOS)
	info := s.UpdateInfo(context.Background(), false)
	if info.Disabled != "" || !info.Newer || info.Latest != "v0.8.0" || info.Current != "v0.7.30" || !info.Reminders || info.CanInstall || info.Asset != "" {
		t.Fatalf("iPhone: %+v", info)
	}
	n := asked.Load()
	if _, err := s.DownloadUpdate(context.Background()); err == nil || asked.Load() != n {
		t.Fatalf("a download on iPhone: %v", err)
	}

	// Off: only a check asked for looks.
	s = phone(PlatformIOS)
	off := false
	if _, err := s.SetSettings(context.Background(), api.SettingsRequest{UpdateReminders: &off}); err != nil {
		t.Fatal(err)
	}
	n = asked.Load()
	if info = s.UpdateInfo(context.Background(), false); info.Reminders || info.Latest != "" || asked.Load() != n {
		t.Fatalf("reminders off: %+v, asked %d times", info, asked.Load()-n)
	}
	if info = s.UpdateInfo(context.Background(), true); !info.Newer || asked.Load() == n {
		t.Fatalf("a check asked for: %+v", info)
	}

	n = asked.Load()
	if info = phone(PlatformAndroid).UpdateInfo(context.Background(), true); info.Disabled == "" || asked.Load() != n {
		t.Fatalf("Android: %+v", info)
	}
}
