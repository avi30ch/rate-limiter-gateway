package auth

import (
	"net/http"
	"testing"
)

func TestHashKeyStable(t *testing.T) {
	a := HashKey("demo-api-key")
	b := HashKey("demo-api-key")
	if a != b {
		t.Fatalf("hash should be stable, got %s vs %s", a, b)
	}
	if len(a) != 64 {
		t.Fatalf("expected sha256 hex length 64, got %d", len(a))
	}
	if HashKey("other") == a {
		t.Fatal("different keys should not collide")
	}
}

func TestExtractAPIKey(t *testing.T) {
	r, _ := http.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-API-Key", "abc")
	if got := ExtractAPIKey(r); got != "abc" {
		t.Fatalf("got %q", got)
	}

	r2, _ := http.NewRequest(http.MethodGet, "/", nil)
	r2.Header.Set("Authorization", "Bearer xyz")
	if got := ExtractAPIKey(r2); got != "xyz" {
		t.Fatalf("got %q", got)
	}

	r3, _ := http.NewRequest(http.MethodGet, "/", nil)
	if got := ExtractAPIKey(r3); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}
