package spraydb

import "testing"

// TestClientLegacyAuthoritativeRoundtrip verifies the per-client MFA verdict
// policy flag survives create, read-by-guid/id and update.
func TestClientLegacyAuthoritativeRoundtrip(t *testing.T) {
	s := openTest(t)

	c := &Client{Name: "Acme", Domains: []string{"acme.com"}, MFALegacyAuthoritative: true}
	if err := s.CreateClient(c); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := s.GetClientByGUID(c.GUID)
	if err != nil {
		t.Fatalf("get by guid: %v", err)
	}
	if !got.MFALegacyAuthoritative {
		t.Error("MFALegacyAuthoritative not persisted on create")
	}

	byID, err := s.GetClient(c.ID)
	if err != nil {
		t.Fatalf("get by id: %v", err)
	}
	if !byID.MFALegacyAuthoritative {
		t.Error("MFALegacyAuthoritative not read by id")
	}

	// A default client has it off.
	d := &Client{Name: "Default", Domains: []string{"d.com"}}
	if err := s.CreateClient(d); err != nil {
		t.Fatalf("create default: %v", err)
	}
	if dd, _ := s.GetClient(d.ID); dd.MFALegacyAuthoritative {
		t.Error("MFALegacyAuthoritative should default to false")
	}

	// Toggle it off via update.
	got.MFALegacyAuthoritative = false
	if err := s.UpdateClient(got); err != nil {
		t.Fatalf("update: %v", err)
	}
	if after, _ := s.GetClientByGUID(c.GUID); after.MFALegacyAuthoritative {
		t.Error("MFALegacyAuthoritative not cleared on update")
	}
}
