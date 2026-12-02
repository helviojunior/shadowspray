package prepare

import (
	"math/rand"
	"strings"
	"testing"
)

func allLines(blocks []Block) []string {
	var out []string
	for _, b := range blocks {
		out = append(out, b.Lines...)
	}
	return out
}

func TestGenerateOrderAndSplit(t *testing.T) {
	in := Input{
		Users:     []string{"bob", "Alice", "bob"}, // dedup + lowercase
		Passwords: []string{"P1", "P2"},
		Domain:    "acme.com",
		MinLines:  1, MaxLines: 2,
	}
	blocks, st, err := Generate(in, nil, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatal(err)
	}
	if st.Emails != 2 || st.Passwords != 2 || st.Combos != 4 || st.Written != 4 {
		t.Fatalf("stats wrong: %+v", st)
	}
	lines := allLines(blocks)
	// Password outer, email inner.
	want := []string{"bob@acme.com:P1", "alice@acme.com:P1", "bob@acme.com:P2", "alice@acme.com:P2"}
	for i, w := range want {
		if lines[i] != w {
			t.Fatalf("line %d = %q, want %q", i, lines[i], w)
		}
	}
	// Block sizes within [min,max] and filenames sequential.
	for i, b := range blocks {
		if len(b.Lines) < 1 || len(b.Lines) > 2 {
			t.Fatalf("block %d size %d out of range", i, len(b.Lines))
		}
		if b.TargetFile != padName(i+1) {
			t.Fatalf("block %d name %q", i, b.TargetFile)
		}
	}
}

func padName(n int) string {
	s := "000000" + itoa(n)
	return "spray_" + s[len(s)-6:] + ".txt"
}
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestGenerateCredsFirstAndSkip(t *testing.T) {
	in := Input{
		Users:     []string{"bob", "ghost"},
		Passwords: []string{"P1"},
		Creds:     []string{"vip@acme.com:Known1"},
		Domain:    "acme.com",
		MinLines:  10, MaxLines: 10,
	}
	skip := func(email, password string) (bool, string, error) {
		if strings.HasPrefix(email, "ghost@") {
			return true, "user does not exist", nil
		}
		return false, "", nil
	}
	blocks, st, err := Generate(in, skip, rand.New(rand.NewSource(2)))
	if err != nil {
		t.Fatal(err)
	}
	lines := allLines(blocks)
	if lines[0] != "vip@acme.com:Known1" {
		t.Fatalf("creds not first: %v", lines)
	}
	if st.Skipped != 1 { // ghost skipped
		t.Fatalf("expected 1 skipped, got %d", st.Skipped)
	}
	// Written: vip + bob (ghost skipped) = 2
	if st.Written != 2 {
		t.Fatalf("expected 2 written, got %d", st.Written)
	}
}

func TestNormalizeErrors(t *testing.T) {
	// Non-email user without a domain is an error.
	if _, _, err := Generate(Input{Users: []string{"bob"}, Passwords: []string{"P"}, MinLines: 1, MaxLines: 1}, nil, nil); err == nil {
		t.Fatal("expected error for user without domain")
	}
	// min > max.
	if _, _, err := Generate(Input{Users: []string{"a@b.com"}, Passwords: []string{"P"}, MinLines: 5, MaxLines: 1}, nil, nil); err == nil {
		t.Fatal("expected min>max error")
	}
}

func TestEmailDomainOverride(t *testing.T) {
	blocks, _, err := Generate(Input{
		Users: []string{"user@old.com"}, Passwords: []string{"P"}, Domain: "new.com", MinLines: 1, MaxLines: 1,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if blocks[0].Lines[0] != "user@new.com:P" {
		t.Fatalf("domain not overridden: %v", blocks[0].Lines)
	}
}

func TestStripWindowsDomainPrefix(t *testing.T) {
	// Spray: "CORP\user" and "corp.local\user@old.com" both reduce to the bare
	// username under the campaign domain.
	blocks, _, err := Generate(Input{
		Users:     []string{"viveo.corp\\p.alexandre", "viveo.corp\\jdoe@old.com"},
		Passwords: []string{"P"}, Domain: "viveo.com.br", MinLines: 10, MaxLines: 10,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := blocks[0].Lines
	want := map[string]bool{"p.alexandre@viveo.com.br:P": true, "jdoe@viveo.com.br:P": true}
	for _, l := range got {
		if !want[l] {
			t.Fatalf("unexpected line (domain prefix not stripped?): %q in %v", l, got)
		}
	}
	// User enumeration: same stripping, one e-mail per line.
	eb, _, err := Generate(Input{
		Users: []string{"VIVEO.CORP\\ghost"}, Domain: "viveo.com.br", MinLines: 10, MaxLines: 10, UsersOnly: true,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if eb[0].Lines[0] != "ghost@viveo.com.br" {
		t.Fatalf("enum prefix not stripped: %v", eb[0].Lines)
	}
}

// TestAllDomains checks that Domains permutes every username across all of the
// given domains (the "all domains" option), for spray, credential stuffing and
// user enumeration.
func TestAllDomains(t *testing.T) {
	doms := []string{"a.com", "b.com"}

	// Spray: each (user, domain) crossed with each password.
	blocks, st, err := Generate(Input{
		Users: []string{"jdoe", "user@old.com"}, Passwords: []string{"P1"},
		Domains: doms, MinLines: 100, MaxLines: 100,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, l := range blocks[0].Lines {
		got[l] = true
	}
	for _, want := range []string{"jdoe@a.com:P1", "jdoe@b.com:P1", "user@a.com:P1", "user@b.com:P1"} {
		if !got[want] {
			t.Fatalf("missing spray line %q in %v", want, got)
		}
	}
	if st.Written != 4 {
		t.Fatalf("expected 4 written, got %d", st.Written)
	}

	// Credential stuffing: a bare username expands across all domains; an already
	// qualified e-mail is kept as-is.
	cb, _, err := Generate(Input{
		Creds: []string{"bob:Pw", "amy@keep.com:Pw2"}, Domains: doms, MinLines: 100, MaxLines: 100,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	cgot := map[string]bool{}
	for _, l := range cb[0].Lines {
		cgot[l] = true
	}
	for _, want := range []string{"bob@a.com:Pw", "bob@b.com:Pw", "amy@keep.com:Pw2"} {
		if !cgot[want] {
			t.Fatalf("missing cred line %q in %v", want, cgot)
		}
	}

	// User enumeration: one e-mail per (user, domain), no password dimension.
	eb, _, err := Generate(Input{
		Users: []string{"ghost"}, Domains: doms, MinLines: 100, MaxLines: 100, UsersOnly: true,
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	egot := map[string]bool{}
	for _, l := range eb[0].Lines {
		egot[l] = true
	}
	for _, want := range []string{"ghost@a.com", "ghost@b.com"} {
		if !egot[want] {
			t.Fatalf("missing enum line %q in %v", want, egot)
		}
	}
}
