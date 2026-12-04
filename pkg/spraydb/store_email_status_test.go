package spraydb

import (
	"testing"
	"time"
)

// byEmail indexes a reconciled roster for assertions.
func byEmail(t *testing.T, s *Store) map[string]*EmailStatus {
	t.Helper()
	list, err := s.ListEmailStatus(EmailStatusFilter{})
	if err != nil {
		t.Fatalf("list email status: %v", err)
	}
	m := map[string]*EmailStatus{}
	for _, e := range list {
		m[e.Email] = e
	}
	return m
}

func TestReconcileEmailStatusPrecedence(t *testing.T) {
	s := openTest(t)
	base := time.Now().Add(-time.Hour)
	at := func(d time.Duration) time.Time { return base.Add(d) }

	// enum-only: enumeration decides existence.
	must(t, s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "enumyes", Status: StatusUserExist, Method: "onedrive", CreatedAt: at(1 * time.Minute)}))
	must(t, s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "enumno", Status: StatusUserNotExist, Method: "onedrive", CreatedAt: at(1 * time.Minute)}))

	// spray OVERRIDES enum: enum said "does not exist", spray proves it exists.
	must(t, s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "override", Status: StatusUserNotExist, Method: "onedrive", CreatedAt: at(1 * time.Minute)}))
	must(t, s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "override", Password: "x", Status: StatusInvalid, Method: "", CreatedAt: at(2 * time.Minute)}))

	// credential is final/authoritative even with a later "locked" attempt.
	must(t, s.InsertCredential(&Credential{Domain: "acme.com", Username: "owned", Password: "P@ss", IP: "1.2.3.4", CreatedAt: at(2 * time.Minute)}))
	must(t, s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "owned", Password: "y", Status: StatusLocked, Method: "", CreatedAt: at(5 * time.Minute)}))

	n, err := s.ReconcileEmailStatus()
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if n != 4 {
		t.Fatalf("want 4 e-mails, got %d", n)
	}

	m := byEmail(t, s)
	check := func(email, wantStatus, wantSource string) {
		e := m[email]
		if e == nil {
			t.Fatalf("%s missing from roster", email)
		}
		if e.Status != wantStatus || e.Source != wantSource {
			t.Fatalf("%s: got (%s,%s) want (%s,%s)", email, e.Status, e.Source, wantStatus, wantSource)
		}
	}
	check("enumyes@acme.com", StatusUserExist, SourceEnum)
	check("enumno@acme.com", StatusUserNotExist, SourceEnum)
	check("override@acme.com", StatusUserExist, SourceSpray)
	check("owned@acme.com", StatusValid, SourceCredential)
	if pw := m["owned@acme.com"].Password; pw != "P@ss" {
		t.Fatalf("owned password not carried: %q", pw)
	}

	// Rebuild is idempotent (DELETE + rebuild), not cumulative.
	n2, err := s.ReconcileEmailStatus()
	if err != nil {
		t.Fatalf("reconcile 2: %v", err)
	}
	if n2 != 4 {
		t.Fatalf("second reconcile want 4, got %d", n2)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
