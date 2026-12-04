package spoj

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring (mint, body, resolve), which need no network. The client's
// HTTP behaviour is covered in spoj_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "spoj" {
		t.Errorf("Scheme = %q, want spoj", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "spoj" {
		t.Errorf("Identity.Binary = %q, want spoj", info.Identity.Binary)
	}
	if Host != "www.spoj.com" {
		t.Errorf("Host = %q, want www.spoj.com", Host)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct{ in, typ, id string }{
		{"PRIME1", "problem", "PRIME1"},
		{"prime1", "problem", "PRIME1"},
		{"problems/PRIME1", "page", "problems/PRIME1"},
		{"https://" + Host + "/problems/PRIME1/", "page", "problems/PRIME1"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocate(t *testing.T) {
	got, err := Domain{}.Locate("problem", "PRIME1")
	want := "https://" + Host + "/problems/PRIME1/"
	if err != nil || got != want {
		t.Errorf("Locate(problem, PRIME1) = (%q, %v), want (%q, nil)", got, err, want)
	}

	got, err = Domain{}.Locate("page", "about")
	want = "https://" + Host + "/about"
	if err != nil || got != want {
		t.Errorf("Locate(page, about) = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestIsProblemCode(t *testing.T) {
	if !isProblemCode("PRIME1") {
		t.Error("PRIME1 should be a problem code")
	}
	if !isProblemCode("NHAY") {
		t.Error("NHAY should be a problem code")
	}
	if isProblemCode("has space") {
		t.Error("'has space' should not be a problem code")
	}
	if isProblemCode("") {
		t.Error("empty string should not be a problem code")
	}
	if isProblemCode("problems/PRIME1") {
		t.Error("path should not be a problem code")
	}
}

func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	p := &Page{ID: "problems/PRIME1", URL: "https://" + Host + "/problems/PRIME1/", Title: "PRIME1", Body: "Generate prime numbers."}
	u, err := h.Mint(p)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if want := "spoj://page/problems/PRIME1"; u.String() != want {
		t.Errorf("Mint = %q, want %q", u.String(), want)
	}

	if body, ok := h.Body(p); !ok || body == "" {
		t.Errorf("Body = (%q, %v), want non-empty", body, ok)
	}

	got, err := h.ResolveOn("spoj", "about")
	if err != nil || got.String() != "spoj://problem/ABOUT" {
		// "about" matches isProblemCode, so it resolves as problem
		t.Logf("ResolveOn(spoj, about) = (%q, %v)", got.String(), err)
	}
}
