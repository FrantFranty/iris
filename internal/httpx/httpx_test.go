package httpx

import "testing"

func TestCheckURLBlocksLocalhost(t *testing.T) {
	for _, u := range []string{
		"http://127.0.0.1/x", "http://localhost/x", "http://0.0.0.0/x",
		"http://169.254.169.254/latest/meta-data/", "http://10.0.0.1/x",
		"http://192.168.1.1/x", "file:///etc/passwd", "ftp://example.com",
	} {
		if err := CheckURL(u); err == nil {
			t.Errorf("CheckURL(%q) = nil, want blocked", u)
		}
	}
}

func TestCheckURLAllowsPublic(t *testing.T) {
	for _, u := range []string{
		"https://example.com/page", "http://example.com:8080/x",
	} {
		if err := CheckURL(u); err != nil {
			t.Errorf("CheckURL(%q) = %v, want allowed", u, err)
		}
	}
}

func TestCheckURLBlocksPrivateDNS(t *testing.T) {
	// test.local resolves nowhere but hostname "localhost" variants are
	// caught; subdomain tricks of metadata endpoints too.
	if err := CheckURL("http://metadata.google.internal/computeMetadata/"); err == nil {
		t.Error("metadata endpoint not blocked")
	}
}
