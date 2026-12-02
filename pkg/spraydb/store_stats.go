package spraydb

import "time"

// GlobalJobStats counts all jobs by status across every campaign.
func (s *Store) GlobalJobStats() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT status, COUNT(*) FROM jobs GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

// DayCount is a per-day count (date in YYYY-MM-DD).
type DayCount struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// CredentialsByDay returns the number of credentials found per day over the
// last n days (gaps filled with zero, oldest first).
func (s *Store) CredentialsByDay(days int) ([]DayCount, error) {
	return s.countByDay(days,
		`SELECT strftime('%Y-%m-%d', created_at, 'unixepoch') AS d, COUNT(*)
		 FROM credentials WHERE created_at >= ? GROUP BY d`)
}

// ExistentUsersByDay returns the number of confirmed (existent) users per day
// over the last n days (distinct username@domain), gaps filled with zero.
func (s *Store) ExistentUsersByDay(days int) ([]DayCount, error) {
	return s.countByDay(days,
		`SELECT strftime('%Y-%m-%d', created_at, 'unixepoch') AS d,
		        COUNT(DISTINCT username || '@' || domain)
		 FROM tried_logins WHERE status='`+StatusUserExist+`' AND created_at >= ? GROUP BY d`)
}

// ExistentUsersTotal counts all distinct confirmed (existent) users.
func (s *Store) ExistentUsersTotal() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(DISTINCT username || '@' || domain)
		FROM tried_logins WHERE status=?`, StatusUserExist).Scan(&n)
	return n, err
}

// TriedUsersTotal counts all distinct tested users (distinct username@domain),
// regardless of outcome.
func (s *Store) TriedUsersTotal() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(DISTINCT username || '@' || domain)
		FROM tried_logins`).Scan(&n)
	return n, err
}

// countByDay runs a "SELECT day, count ... WHERE created_at >= ? GROUP BY d"
// query and fills the last n days (oldest first) with zero where absent.
func (s *Store) countByDay(days int, query string) ([]DayCount, error) {
	if days <= 0 {
		days = 14
	}
	since := time.Now().AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)
	rows, err := s.db.Query(query, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var d string
		var n int
		if err := rows.Scan(&d, &n); err != nil {
			return nil, err
		}
		counts[d] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]DayCount, 0, days)
	for i := 0; i < days; i++ {
		d := since.AddDate(0, 0, i).Format("2006-01-02")
		out = append(out, DayCount{Date: d, Count: counts[d]})
	}
	return out, nil
}
