// Package spoj is the library behind the spoj command line: the HTTP client,
// request shaping, and typed data models for SPOJ (Sphere Online Judge).
//
// SPOJ (spoj.com) is a competitive programming judge hosting thousands of
// problems. The site is protected by Cloudflare; plain HTTP GET requests from
// datacenter IPs are typically blocked. This client targets the www.spoj.com
// endpoints and handles the scraping best-effort. The --cookie flag can be
// used to pass a browser session cookie to bypass Cloudflare when needed.
package spoj

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DefaultUserAgent mimics a real browser, which is necessary for SPOJ.
const DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

// Host is the SPOJ hostname.
const Host = "www.spoj.com"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// ErrNotFound is returned when a problem page does not exist.
var ErrNotFound = errors.New("not found")

// ErrCloudflare is returned when Cloudflare blocks the request.
var ErrCloudflare = errors.New("blocked by Cloudflare: run spoj with --cookie to pass a browser session")

// Problem represents a SPOJ problem.
type Problem struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Category string `json:"category"`
	URL      string `json:"url"`
	Author   string `json:"author"`
	Tags     string `json:"tags"`
	Body     string `json:"body,omitempty" kit:"body"`
}

// Page is the record type used for raw page navigation (scaffold fallback).
type Page struct {
	ID    string `json:"id" kit:"id"`
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty" kit:"body"`
}

// Client talks to SPOJ over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	Cookie    string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with sensible defaults.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		UserAgent: DefaultUserAgent,
		Rate:      500 * time.Millisecond,
		Retries:   3,
	}
}

// GetProblem fetches a problem by its code (e.g. "PRIME1").
func (c *Client) GetProblem(ctx context.Context, code string) (*Problem, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	u := BaseURL + "/problems/" + url.PathEscape(code) + "/"
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, fmt.Errorf("problem %q: %w", code, err)
	}
	return parseProblem(code, u, body), nil
}

// ListProblems returns problem stubs from a category listing page.
// category is one of: classical, challenge, partial, tutorial. Default: classical.
func (c *Client) ListProblems(ctx context.Context, category string, limit int) ([]Problem, error) {
	if category == "" {
		category = "classical"
	}
	if limit <= 0 {
		limit = 50
	}
	u := fmt.Sprintf("%s/problems/%s/", BaseURL, url.PathEscape(category))
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", category, err)
	}
	return parseProblemList(body, category, limit), nil
}

// SearchProblems searches for problems matching query in their title.
func (c *Client) SearchProblems(ctx context.Context, query string, limit int) ([]Problem, error) {
	if limit <= 0 {
		limit = 25
	}
	u := fmt.Sprintf("%s/problems/classical/sort=0,start=0/", BaseURL)
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, fmt.Errorf("search %q: %w", query, err)
	}
	all := parseProblemList(body, "classical", 1000)
	q := strings.ToLower(query)
	var out []Problem
	for _, p := range all {
		if strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(strings.ToLower(p.Code), q) {
			out = append(out, p)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// GetPage fetches one raw page by path (scaffold fallback).
func (c *Client) GetPage(ctx context.Context, path string) (*Page, error) {
	path = strings.Trim(path, "/")
	u := BaseURL + "/" + path
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	return &Page{ID: path, URL: u, Title: path, Body: pageText(body)}, nil
}

// PageLinks fetches a page and returns linked pages as stubs.
func (c *Client) PageLinks(ctx context.Context, path string, limit int) ([]*Page, error) {
	path = strings.Trim(path, "/")
	body, err := c.Get(ctx, BaseURL+"/"+path)
	if err != nil {
		return nil, err
	}
	var out []*Page
	seen := map[string]bool{}
	for _, p := range linkPaths(body) {
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, &Page{ID: p, URL: BaseURL + "/" + p})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Get fetches url and returns the body.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	if c.Cookie != "" {
		req.Header.Set("Cookie", c.Cookie)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, false, ErrNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, true, fmt.Errorf("http 429")
	}
	if resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, true, err
	}
	// Cloudflare challenge page detection
	if isCloudflareChallenge(b) {
		return nil, false, ErrCloudflare
	}
	return b, false, nil
}

func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

// isCloudflareChallenge detects Cloudflare challenge pages.
func isCloudflareChallenge(body []byte) bool {
	s := string(body)
	return strings.Contains(s, "challenges.cloudflare.com") ||
		strings.Contains(s, "Just a moment...") ||
		strings.Contains(s, "cf-chl-opt")
}

var (
	hrefRE  = regexp.MustCompile(`href="(/[^":#?]+)"`)
	tagRE   = regexp.MustCompile(`<[^>]+>`)
	titleRE = regexp.MustCompile(`<title[^>]*>([^<]+)</title>`)
	// SPOJ problem list: table rows with problem links
	probRowRE = regexp.MustCompile(`/problems/([A-Z0-9_]+)/[^"]*"[^>]*>([^<]+)<`)
	probNameRE = regexp.MustCompile(`<h2[^>]*class="problem-name"[^>]*>(.*?)</h2>`)
	probTagsRE = regexp.MustCompile(`<[^>]*class="[^"]*tag[^"]*"[^>]*>([^<]+)<`)
)

// parseProblemList extracts problem stubs from a SPOJ category listing page.
func parseProblemList(body []byte, category string, limit int) []Problem {
	s := string(body)
	var out []Problem
	seen := map[string]bool{}
	for _, m := range probRowRE.FindAllStringSubmatch(s, -1) {
		code := m[1]
		name := strings.TrimSpace(m[2])
		if code == "" || seen[code] || name == "" {
			continue
		}
		seen[code] = true
		out = append(out, Problem{
			Code:     code,
			Name:     name,
			Category: category,
			URL:      BaseURL + "/problems/" + code + "/",
		})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// parseProblem extracts problem details from a SPOJ problem page.
func parseProblem(code, u string, body []byte) *Problem {
	s := string(body)
	p := &Problem{
		Code: code,
		URL:  u,
	}
	if m := probNameRE.FindStringSubmatch(s); len(m) > 1 {
		p.Name = strings.TrimSpace(stripTags(m[1]))
	}
	if p.Name == "" {
		if m := titleRE.FindStringSubmatch(s); len(m) > 1 {
			p.Name = strings.TrimSpace(m[1])
		}
	}
	var tags []string
	for _, m := range probTagsRE.FindAllStringSubmatch(s, -1) {
		t := strings.TrimSpace(m[1])
		if t != "" {
			tags = append(tags, t)
		}
	}
	p.Tags = strings.Join(tags, ", ")
	p.Body = pageText(body)
	return p
}

func linkPaths(body []byte) []string {
	var out []string
	for _, m := range hrefRE.FindAllSubmatch(body, -1) {
		if p := strings.Trim(string(m[1]), "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func pageText(body []byte) string {
	s := strings.Join(strings.Fields(tagRE.ReplaceAllString(string(body), " ")), " ")
	if len(s) > 500 {
		s = s[:500]
	}
	return s
}

func stripTags(s string) string {
	return strings.Join(strings.Fields(tagRE.ReplaceAllString(s, " ")), " ")
}
