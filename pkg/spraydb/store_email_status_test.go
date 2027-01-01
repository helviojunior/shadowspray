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

func TestReconcileEmailStatusForUser(t *testing.T) {
	s := openTest(t)
	base := time.Now().Add(-time.Hour)
	at := func(d time.Duration) time.Time { return base.Add(d) }

	// alice: a found credential (Valid) plus a later spray attempt proving the
	// account exists. bob: enum-only, a separate e-mail that must stay untouched.
	must(t, s.InsertCredential(&Credential{Domain: "acme.com", Username: "alice", Password: "P@ss", IP: "1.1.1.1", CreatedAt: at(2 * time.Minute)}))
	must(t, s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "alice", Password: "P@ss", Status: StatusInvalid, CreatedAt: at(3 * time.Minute)}))
	must(t, s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "bob", Status: StatusUserExist, Method: "onedrive", CreatedAt: at(1 * time.Minute)}))

	if _, err := s.ReconcileEmailStatus(); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got := byEmail(t, s)["alice@acme.com"]; got == nil || got.Status != StatusValid {
		t.Fatalf("alice should start Valid, got %+v", got)
	}

	// Flag alice's credential false positive, then reconcile ONLY her e-mail.
	var aliceID int64
	creds, err := s.ListCredentials(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range creds {
		if c.Username == "alice" {
			aliceID = c.ID
		}
	}
	must(t, s.SetCredentialFalsePositive(aliceID, true))
	if err := s.ReconcileEmailStatusForUser("acme.com", "alice"); err != nil {
		t.Fatalf("per-user reconcile: %v", err)
	}

	m := byEmail(t, s)
	// alice's Valid credential dropped out; she now derives from the spray attempt.
	if a := m["alice@acme.com"]; a == nil || a.Status != StatusUserExist || a.Source != SourceSpray {
		t.Fatalf("alice after FP: got %+v, want (User exists, spray)", a)
	}
	// bob's row is left entirely untouched by the per-user reconcile.
	if b := m["bob@acme.com"]; b == nil || b.Status != StatusUserExist || b.Source != SourceEnum {
		t.Fatalf("bob must be untouched, got %+v", b)
	}

	// The per-user row is identical to what a full rebuild produces.
	wantAlice := *m["alice@acme.com"]
	if _, err := s.ReconcileEmailStatus(); err != nil {
		t.Fatal(err)
	}
	if a := byEmail(t, s)["alice@acme.com"]; a == nil || a.Status != wantAlice.Status || a.Source != wantAlice.Source {
		t.Fatalf("per-user vs full diverged for alice: %+v vs %+v", a, wantAlice)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
