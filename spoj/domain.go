package spoj

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes spoj as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/spoj-cli/spoj"
//
// The init below registers it; the host then dereferences spoj:// URIs by
// routing to the operations Register installs. The same Domain also builds the
// standalone spoj binary (see cli.NewApp).
func init() { kit.Register(Domain{}) }

// Domain is the spoj driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against, and
// the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "spoj",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "spoj",
			Short:  "Browse SPOJ competitive programming problems",
			Long: `spoj reads problem data from SPOJ (spoj.com) and prints it as structured records.

SPOJ is a competitive programming judge hosting thousands of problems. The site
uses Cloudflare; fetches from datacenter IPs may be blocked. Pass --cookie with
a browser session token to bypass the challenge when needed.

Quick start:
  spoj list                          list classical problems
  spoj list --category challenge     list challenge problems
  spoj problem PRIME1                show problem PRIME1
  spoj search "prime"                search problem titles`,
			Site: Host,
			Repo: "https://github.com/tamnd/spoj-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{
		Name:    "list",
		Group:   "discover",
		Summary: "List SPOJ problems in a category",
		Args:    []kit.Arg{{Name: "limit", Help: "max problems", Optional: true}},
	}, listProblems)

	kit.Handle(app, kit.OpMeta{
		Name:     "problem",
		Group:    "read",
		Single:   true,
		Resolver: true,
		URIType:  "problem",
		Summary:  "Show a SPOJ problem by code",
		Args:     []kit.Arg{{Name: "code", Help: "problem code, e.g. PRIME1"}},
	}, getProblem)

	kit.Handle(app, kit.OpMeta{
		Name:    "search",
		Group:   "discover",
		Summary: "Search SPOJ problems by title",
		Args:    []kit.Arg{{Name: "query", Help: "search query"}},
	}, searchProblems)

	// Fallback scaffold op: raw page navigation
	kit.Handle(app, kit.OpMeta{
		Name:     "page",
		Group:    "read",
		Single:   true,
		Resolver: true,
		URIType:  "page",
		Summary:  "Fetch a raw page by path",
		Args:     []kit.Arg{{Name: "ref", Help: "page path or URL"}},
	}, getPage)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- input structs ---

type listInput struct {
	Category string  `kit:"flag" help:"problem category (classical, challenge, partial, tutorial)" default:"classical"`
	Limit    int     `kit:"flag,inherit" help:"max problems" default:"50"`
	Client   *Client `kit:"inject"`
}

type problemInput struct {
	Code   string  `kit:"arg" help:"problem code, e.g. PRIME1"`
	Client *Client `kit:"inject"`
}

type searchInput struct {
	Query  string  `kit:"arg" help:"search query"`
	Limit  int     `kit:"flag,inherit" help:"max results" default:"25"`
	Client *Client `kit:"inject"`
}

type pageRef struct {
	Ref    string  `kit:"arg" help:"page path or URL"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func listProblems(ctx context.Context, in listInput, emit func(Problem) error) error {
	problems, err := in.Client.ListProblems(ctx, in.Category, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, p := range problems {
		if err := emit(p); err != nil {
			return err
		}
	}
	return nil
}

func getProblem(ctx context.Context, in problemInput, emit func(*Problem) error) error {
	p, err := in.Client.GetProblem(ctx, in.Code)
	if err != nil {
		return mapErr(err)
	}
	return emit(p)
}

func searchProblems(ctx context.Context, in searchInput, emit func(Problem) error) error {
	problems, err := in.Client.SearchProblems(ctx, in.Query, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, p := range problems {
		if err := emit(p); err != nil {
			return err
		}
	}
	return nil
}

func getPage(ctx context.Context, in pageRef, emit func(*Page) error) error {
	p, err := in.Client.GetPage(ctx, pagePath(in.Ref))
	if err != nil {
		return mapErr(err)
	}
	return emit(p)
}

// --- Resolver ---

// Classify turns any accepted input into the canonical (type, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	// If it looks like a problem code (uppercase alphanumeric + underscore)
	if isProblemCode(input) {
		return "problem", strings.ToUpper(input), nil
	}
	id = pagePath(input)
	if id == "" {
		return "", "", errs.Usage("unrecognized spoj reference: %q", input)
	}
	return "page", id, nil
}

// Locate returns the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "problem":
		return BaseURL + "/problems/" + strings.ToUpper(id) + "/", nil
	case "page":
		return BaseURL + "/" + strings.Trim(id, "/"), nil
	}
	return "", errs.Usage("spoj has no resource type %q", uriType)
}

// --- helpers ---

func pagePath(input string) string {
	input = strings.TrimSpace(input)
	if u, err := url.Parse(input); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		return strings.Trim(u.Path, "/")
	}
	return strings.Trim(input, "/")
}

// isProblemCode returns true when s looks like a SPOJ problem code.
func isProblemCode(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 1 || len(s) > 20 {
		return false
	}
	for _, r := range s {
		if !((r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) {
		return errs.NotFound("%s", err.Error())
	}
	return err
}
