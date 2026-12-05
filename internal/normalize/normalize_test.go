package normalize

import "testing"

func TestURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://example.com/page", "https://example.com/page"},
		{"https://example.com/page/", "https://example.com/page"},
		{"https://example.com/page#section", "https://example.com/page"},
		{"https://example.com/page?utm_source=test", "https://example.com/page"},
		{"https://example.com/page?utm_source=x&id=7", "https://example.com/page?id=7"},
		{"http://EXAMPLE.com:80/Page", "http://example.com/Page"},
		{"https://example.com:443/", "https://example.com/"},
		{"https://example.com/a%2Fb?x=1", "https://example.com/a%2Fb?x=1"},
	}
	for _, c := range cases {
		if got := URL(c.in); got != c.want {
			t.Errorf("URL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestGrouping(t *testing.T) {
	group := []string{
		"https://example.com/page",
		"https://example.com/page/",
		"https://example.com/page#section",
		"https://example.com/page?utm_source=test",
	}
	want := URL(group[0])
	for _, g := range group {
		if got := URL(g); got != want {
			t.Errorf("URL(%q) = %q, want %q (group)", g, got, want)
		}
	}
}

func TestMeaningfulParamsKept(t *testing.T) {
	in := "https://example.com/search?id=42&tab=2"
	if got := URL(in); got != in {
		t.Errorf("URL(%q) = %q, want unchanged", in, got)
	}
}

func TestDomain(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://www.example.com/a", "example.com"},
		{"https://blog.example.co.uk/x", "example.co.uk"},
		{"https://sub.deep.example.org/", "example.org"},
	}
	for _, c := range cases {
		if got := Domain(c.in); got != c.want {
			t.Errorf("Domain(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTokens(t *testing.T) {
	a := Tokens("Hello, World! Привет, мир")
	b := Tokens("hello world привет мир")
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("tokens mismatch: %v vs %v", a, b)
	}
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("token %d: %q != %q", i, a[i], b[i])
		}
	}
}
