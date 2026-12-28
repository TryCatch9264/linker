package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A provider's list is not fetched from this computer or its network: not
// a name resolving to a loopback address (checked as the connection is
// made), not a redirect to one; the person's own lists still are.
func TestProviderListsOnlyPublic(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("DOMAIN,example.com\n"))
	}))
	defer local.Close()
	off := false
	s, err := New(Config{Home: t.TempDir(), Core: fakeCore{on: &off}, SystemProxy: nopProxy{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// The dial check: localhost passes the URL check's own test here, as a
	// name resolving to 127.0.0.1 would.
	u := strings.Replace(local.URL, "127.0.0.1", "localhost", 1)
	if _, err := s.downloadList(ctx, u, true); err == nil || !strings.Contains(err.Error(), "on this computer or its network") {
		t.Fatalf("provider list from localhost: %v", err)
	}
	if b, err := s.downloadList(ctx, local.URL, false); err != nil || !strings.Contains(string(b), "example.com") {
		t.Fatalf("own list from this computer: %q, %v", b, err)
	}

	// The redirect check: a public address that sends the client home.
	redir := s.publicClient().CheckRedirect
	for _, to := range []string{"http://192.168.1.1/x", "https://127.0.0.1.nip.io.localhost/x", "https://[64:ff9b::7f00:1]/", "https://intranet/"} {
		req, _ := http.NewRequest(http.MethodGet, to, nil)
		prev, _ := http.NewRequest(http.MethodGet, "http://lists.example.com/a", nil)
		if err := redir(req, []*http.Request{prev}); err == nil {
			t.Errorf("redirect to %s allowed", to)
		}
	}
	req, _ := http.NewRequest(http.MethodGet, "https://cdn.example.net/a", nil)
	prev, _ := http.NewRequest(http.MethodGet, "https://lists.example.com/a", nil)
	if err := redir(req, []*http.Request{prev}); err != nil {
		t.Errorf("public redirect refused: %v", err)
	}
	prev, _ = http.NewRequest(http.MethodGet, "https://lists.example.com/a", nil)
	req, _ = http.NewRequest(http.MethodGet, "http://cdn.example.net/a", nil)
	if err := redir(req, []*http.Request{prev}); err == nil {
		t.Error("https to http allowed")
	}
}
