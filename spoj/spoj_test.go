package spoj

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte("<html><body>hello</body></html>"))
	}))
	defer srv.Close()

	c := NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "hello") {
		t.Errorf("body = %q, want to contain hello", body)
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("<html><body>recovered</body></html>"))
	}))
	defer srv.Close()

	c := NewClient()
	c.Rate = 0
	c.Retries = 5

	start := time.Now()
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "recovered") {
		t.Errorf("body = %q after retries", body)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestNewClientDefaults(t *testing.T) {
	c := NewClient()
	if c == nil {
		t.Fatal("NewClient returned nil")
	}
	if c.UserAgent == "" {
		t.Error("UserAgent is empty")
	}
	if c.Rate <= 0 {
		t.Error("Rate should be > 0")
	}
}

func TestParseProblemList(t *testing.T) {
	html := `<html><body>
<a href="/problems/PRIME1/en/">PRIME1 - Prime Number Generator</a>
<a href="/problems/NHAY/en/">NHAY - A Needle in the Haystack</a>
</body></html>`
	problems := parseProblemList([]byte(html), "classical", 10)
	if len(problems) != 2 {
		t.Errorf("got %d problems, want 2", len(problems))
	}
	if len(problems) > 0 && problems[0].Code != "PRIME1" {
		t.Errorf("first code = %q, want PRIME1", problems[0].Code)
	}
}

func TestCloudflareDetection(t *testing.T) {
	normal := []byte("<html><body>hello</body></html>")
	if isCloudflareChallenge(normal) {
		t.Error("normal page incorrectly detected as Cloudflare challenge")
	}
	cf := []byte("<title>Just a moment...</title><script>cf-chl-opt</script>")
	if !isCloudflareChallenge(cf) {
		t.Error("Cloudflare challenge not detected")
	}
}

func TestGetNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewClient()
	c.Rate = 0
	c.Retries = 0

	_, err := c.Get(context.Background(), srv.URL)
	if err == nil {
		t.Fatal("expected error for 404, got nil")
	}
}

func TestErrConstants(t *testing.T) {
	if ErrNotFound == nil {
		t.Error("ErrNotFound is nil")
	}
	if ErrCloudflare == nil {
		t.Error("ErrCloudflare is nil")
	}
}
