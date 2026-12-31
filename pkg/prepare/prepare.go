// Package prepare ports o365spray's prepara.py: it turns user/password/credential
// lists into randomized spray blocks (each block becomes one job), normalizing
// usernames to e-mails by domain and skipping combos already covered by the
// database (found credential, non-existent user, already-tried).
package prepare

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
)

var emailRE = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// DefaultLineFmt is the spray line layout.
const DefaultLineFmt = "{email}:{password}"

// SkipFunc decides whether a combo is already covered (dedup). Returns (skip,
// reason, err). Pass nil to disable dedup.
type SkipFunc func(email, password string) (bool, string, error)

// Input describes the material for one campaign preparation.
type Input struct {
	Users     []string // usernames or e-mails
	Passwords []string
	Creds     []string // "email:password" pairs sprayed first
	Domain    string   // the campaign domain applied to every username
	// Domains, when non-empty, uses ALL of these domains (the "all domains"
	// option): one e-mail per (user, domain). It takes precedence over Domain.
	Domains []string
	// ForceDomain controls what happens to a username that ALREADY carries its
	// own domain (e.g. "user@other.com" in the wordlist). When true, that domain
	// is overridden with the campaign domain(s). When false (the default), the
	// username keeps its own domain and only bare usernames take the campaign
	// domain(s).
	ForceDomain bool
	MinLines    int
	MaxLines    int
	LineFmt     string
	// UsersOnly produces username/e-mail blocks with no password dimension
	// (user enumeration): one e-mail per line, no combinations required.
	UsersOnly bool
	// SkipUser (UsersOnly mode) drops e-mails that already have an enumeration
	// verdict from a prior run, so they are not re-tested.
	SkipUser func(email string) (bool, error)
}

// Block is a generated spray file: a slice of lines that becomes one job.
type Block struct {
	Index      int
	TargetFile string
	Lines      []string
}

// Stats summarise a preparation.
type Stats struct {
	Users     int
	Emails    int
	Passwords int
	Combos    int
	Skipped   int
	Written   int
	Blocks    int
	// SkippedReasons breaks Skipped down by the reason the dedup returned
	// (e.g. "credential already found", "already tried", "password-per-user
	// gate"). Enum dedup has a single reason and is counted under Skipped only.
	SkippedReasons map[string]int
}

func isEmail(s string) bool { return emailRE.MatchString(s) }

// dedup lowercases (optionally) and removes duplicates, preserving order.
func dedup(values []string, lower bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || strings.HasPrefix(v, "#") {
			continue
		}
		key := v
		if lower {
			key = strings.ToLower(v)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		if lower {
			out = append(out, key)
		} else {
			out = append(out, v)
		}
	}
	return out
}

// stripWinDomain removes a Windows/AD domain prefix ("CORP\user",
// "contoso.corp\user", or with a forward slash "contoso.corp/user") from a username,
// keeping only the sAMAccountName part after the last separator. (A UPN suffix
// like "user@contoso.corp" is handled separately by the campaign-domain override.)
func stripWinDomain(u string) string {
	if i := strings.LastIndexAny(u, "\\/"); i >= 0 {
		return u[i+1:]
	}
	return u
}

// emailsForUser turns ONE already-cleaned username into the e-mail(s) to spray.
// A bare username always borrows the campaign domain(s) (one e-mail per domain).
// A qualified e-mail keeps its own domain UNLESS force is set, in which case its
// domain is overridden with the campaign domain(s). Returns an empty slice only
// when a bare username has no campaign domain to borrow.
func emailsForUser(u string, domains []string, force bool) []string {
	// Keep the e-mail's own domain when it has one and we are not forcing (or
	// there is no campaign domain to force onto it).
	if isEmail(u) && (!force || len(domains) == 0) {
		return []string{u}
	}
	local := u
	if i := strings.IndexByte(u, '@'); i >= 0 {
		local = u[:i]
	}
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		out = append(out, local+"@"+d)
	}
	return out
}

// normalizeEmails applies the domain rules from prepara.py across the campaign
// domain(s): with more than one domain every username is permuted across all of
// them (the "all domains" option), and force decides whether an already
// qualified e-mail's own domain is overridden (see emailsForUser). A bare
// username with no campaign domain is an error.
func normalizeEmails(users []string, domains []string, force bool) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range users {
		u := stripWinDomain(strings.TrimSpace(raw))
		if u == "" {
			continue
		}
		emails := emailsForUser(u, domains, force)
		if len(emails) == 0 {
			return nil, fmt.Errorf("invalid e-mail (no domain): %q", u)
		}
		for _, email := range emails {
			if !seen[email] {
				seen[email] = true
				out = append(out, email)
			}
		}
	}
	return out, nil
}

// campaignDomains returns the domain list to force on every e-mail: the
// multi-domain set when present, otherwise the single Domain (or none).
func (in Input) campaignDomains() []string {
	if len(in.Domains) > 0 {
		return in.Domains
	}
	if in.Domain != "" {
		return []string{in.Domain}
	}
	return nil
}

// Generate builds the spray blocks. The ordering matches prepara.py: credentials
// first, then for each password every e-mail. Block sizes are random in
// [MinLines, MaxLines]. rnd may be nil (a default source is used).
func Generate(in Input, skip SkipFunc, rnd *rand.Rand) ([]Block, Stats, error) {
	if in.MinLines <= 0 || in.MaxLines <= 0 {
		return nil, Stats{}, fmt.Errorf("min/max lines must be > 0")
	}
	if in.MinLines > in.MaxLines {
		return nil, Stats{}, fmt.Errorf("min-lines cannot exceed max-lines")
	}
	lineFmt := in.LineFmt
	if lineFmt == "" {
		lineFmt = DefaultLineFmt
	}
	if rnd == nil {
		rnd = rand.New(rand.NewSource(1))
	}

	usersRaw := dedup(in.Users, true)
	passwords := dedup(in.Passwords, false)
	creds := dedup(in.Creds, false)

	domains := in.campaignDomains()
	emails, err := normalizeEmails(usersRaw, domains, in.ForceDomain)
	if err != nil {
		return nil, Stats{}, err
	}

	st := Stats{Users: len(usersRaw), Emails: len(emails), Passwords: len(passwords), SkippedReasons: map[string]int{}}
	if in.UsersOnly {
		st.Combos = len(emails)
		if st.Combos == 0 {
			return nil, st, fmt.Errorf("no users to enumerate")
		}
	} else {
		st.Combos = len(emails)*len(passwords) + len(creds)
		if st.Combos == 0 {
			return nil, st, fmt.Errorf("no combinations to generate")
		}
	}

	// File/job name prefix depends on the mode: user enumeration produces
	// "userenum_NNNNNN.txt", everything else "spray_NNNNNN.txt".
	prefix := "spray_"
	if in.UsersOnly {
		prefix = "userenum_"
	}

	var blocks []Block
	var cur []string
	limit := rnd.Intn(in.MaxLines-in.MinLines+1) + in.MinLines

	flush := func() {
		if len(cur) == 0 {
			return
		}
		idx := len(blocks)
		blocks = append(blocks, Block{Index: idx, TargetFile: fmt.Sprintf("%s%06d.txt", prefix, idx+1), Lines: cur})
		cur = nil
		limit = rnd.Intn(in.MaxLines-in.MinLines+1) + in.MinLines
	}

	add := func(email, password string) error {
		// The anti-lockout gate only applies to password attempts, not to
		// user enumeration (which sends no passwords).
		if skip != nil && !in.UsersOnly {
			s, reason, err := skip(email, password)
			if err != nil {
				return err
			}
			if s {
				st.Skipped++
				st.SkippedReasons[reason]++
				return nil
			}
		}
		var line string
		if in.UsersOnly {
			line = email // user enumeration: just the e-mail, no password
		} else {
			line = strings.ReplaceAll(strings.ReplaceAll(lineFmt, "{email}", email), "{password}", password)
		}
		cur = append(cur, line)
		st.Written++
		if len(cur) >= limit {
			flush()
		}
		return nil
	}

	if in.UsersOnly {
		for _, email := range emails {
			if in.SkipUser != nil {
				skip, err := in.SkipUser(email)
				if err != nil {
					return nil, st, err
				}
				if skip {
					st.Skipped++
					continue
				}
			}
			if err := add(email, ""); err != nil {
				return nil, st, err
			}
		}
	} else {
		for _, c := range creds {
			email, password, ok := strings.Cut(c, ":")
			if !ok {
				continue
			}
			email = stripWinDomain(strings.TrimSpace(email))
			if email == "" {
				continue
			}
			// Same domain rules as the user list: a bare username ("jdoe:Pass1")
			// borrows the campaign domain(s); a qualified e-mail keeps its own
			// unless ForceDomain overrides it. A bare username with no campaign
			// domain is skipped.
			for _, ce := range emailsForUser(email, domains, in.ForceDomain) {
				if err := add(ce, password); err != nil {
					return nil, st, err
				}
			}
		}
		for _, pw := range passwords {
			for _, email := range emails {
				if err := add(email, pw); err != nil {
					return nil, st, err
				}
			}
		}
	}
	flush()

	st.Blocks = len(blocks)
	return blocks, st, nil
}
