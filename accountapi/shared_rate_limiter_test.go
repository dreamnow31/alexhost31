package accountapi

import (
	"bytes"
	"testing"
)

func TestSharedRateLimiterSubjectHashIsKeyedAndScoped(t *testing.T) {
	store := &PostgresStore{}
	first, err := NewSharedRateLimiter(store, bytes.Repeat([]byte{1}, 32))
	if err != nil { t.Fatal(err) }
	second, err := NewSharedRateLimiter(store, bytes.Repeat([]byte{2}, 32))
	if err != nil { t.Fatal(err) }

	a, err := first.subjectHash("customer-login", "192.0.2.10")
	if err != nil { t.Fatal(err) }
	again, err := first.subjectHash("customer-login", "192.0.2.10")
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(a, again) { t.Fatal("same key, scope and subject must produce a stable digest") }

	otherKey, err := second.subjectHash("customer-login", "192.0.2.10")
	if err != nil { t.Fatal(err) }
	if bytes.Equal(a, otherKey) { t.Fatal("different HMAC keys must produce different digests") }

	otherScope, err := first.subjectHash("admin-login", "192.0.2.10")
	if err != nil { t.Fatal(err) }
	if bytes.Equal(a, otherScope) { t.Fatal("different scopes must be cryptographically separated") }
}

func TestNewSharedRateLimiterRequiresStrongKey(t *testing.T) {
	if _, err := NewSharedRateLimiter(&PostgresStore{}, make([]byte, 31)); err == nil {
		t.Fatal("expected short HMAC key to be rejected")
	}
	if _, err := NewSharedRateLimiter(nil, make([]byte, 32)); err == nil {
		t.Fatal("expected nil store to be rejected")
	}
}

func TestSharedRateLimiterRejectsInvalidSubjects(t *testing.T) {
	limiter, err := NewSharedRateLimiter(&PostgresStore{}, make([]byte, 32))
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct{ scope, subject string }{
		{"", "192.0.2.1"}, {"x", ""}, {string(make([]byte, 49)), "192.0.2.1"},
		{"login", string(make([]byte, 513))},
	} {
		if _, err := limiter.subjectHash(tc.scope, tc.subject); err == nil {
			t.Errorf("expected invalid input rejected: scope length %d, subject length %d", len(tc.scope), len(tc.subject))
		}
	}
}
