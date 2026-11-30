package spraydb

import (
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

// --- Docker hosts ---------------------------------------------------------

// CreateDockerHost inserts a host.
func (s *Store) CreateDockerHost(h *DockerHost) error {
	if h.GUID == "" {
		h.GUID = uuid.NewString()
	}
	if h.CreatedAt.IsZero() {
		h.CreatedAt = time.Now()
	}
	if h.Status == "" {
		h.Status = HostUnknown
	}
	res, err := s.db.Exec(`INSERT INTO docker_hosts
		(guid, name, kind, endpoint, tls_ca, tls_cert, tls_key, enabled, status,
		 version, image_ready, last_check, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		h.GUID, h.Name, h.Kind, h.Endpoint, h.TLSCA, h.TLSCert, h.TLSKey,
		b2i(h.Enabled), h.Status, h.Version, b2i(h.ImageReady), nullUnix(h.LastCheck), h.CreatedAt.Unix())
	if err != nil {
		return err
	}
	h.ID, _ = res.LastInsertId()
	return nil
}

// EnsureDefaultHost creates a local "Localhost" Docker host (socket/DOCKER_HOST,
// enabled) when no host exists yet, so a fresh install can run without manual
// setup. Returns whether one was created.
func (s *Store) EnsureDefaultHost() (bool, error) {
	hosts, err := s.ListDockerHosts(false)
	if err != nil {
		return false, err
	}
	if len(hosts) > 0 {
		return false, nil
	}
	h := &DockerHost{Name: "Localhost", Kind: HostLocal, Endpoint: "", Enabled: true}
	if err := s.CreateDockerHost(h); err != nil {
		return false, err
	}
	return true, nil
}

const hostCols = `id, guid, name, kind, endpoint, tls_ca, tls_cert, tls_key,
	enabled, status, version, image_ready, last_check, created_at`

func scanHost(sc interface{ Scan(...any) error }) (*DockerHost, error) {
	var h DockerHost
	var ca, cert, key, ver sql.NullString
	var enabled, ready int
	var lastCheck sql.NullInt64
	var created int64
	err := sc.Scan(&h.ID, &h.GUID, &h.Name, &h.Kind, &h.Endpoint, &ca, &cert, &key,
		&enabled, &h.Status, &ver, &ready, &lastCheck, &created)
	if err != nil {
		return nil, err
	}
	h.TLSCA, h.TLSCert, h.TLSKey, h.Version = ca.String, cert.String, key.String, ver.String
	h.Enabled, h.ImageReady = enabled != 0, ready != 0
	h.LastCheck = fromUnix(lastCheck)
	h.CreatedAt = time.Unix(created, 0)
	return &h, nil
}

// ListDockerHosts returns all hosts; enabledOnly restricts to enabled ones.
func (s *Store) ListDockerHosts(enabledOnly bool) ([]*DockerHost, error) {
	q := `SELECT ` + hostCols + ` FROM docker_hosts`
	if enabledOnly {
		q += ` WHERE enabled=1`
	}
	q += ` ORDER BY name`
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*DockerHost
	for rows.Next() {
		h, err := scanHost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// GetDockerHostByGUID returns a host by GUID.
func (s *Store) GetDockerHostByGUID(guid string) (*DockerHost, error) {
	row := s.db.QueryRow(`SELECT `+hostCols+` FROM docker_hosts WHERE guid=?`, guid)
	h, err := scanHost(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return h, err
}

// UpdateDockerHost updates a host's configuration (by GUID).
func (s *Store) UpdateDockerHost(h *DockerHost) error {
	_, err := s.db.Exec(`UPDATE docker_hosts SET name=?, kind=?, endpoint=?,
		tls_ca=?, tls_cert=?, tls_key=?, enabled=? WHERE guid=?`,
		h.Name, h.Kind, h.Endpoint, h.TLSCA, h.TLSCert, h.TLSKey, b2i(h.Enabled), h.GUID)
	return err
}

// UpdateDockerHostHealth records a health-check result.
func (s *Store) UpdateDockerHostHealth(id int64, status, version string, imageReady bool) error {
	_, err := s.db.Exec(`UPDATE docker_hosts SET status=?, version=?, image_ready=?, last_check=? WHERE id=?`,
		status, version, b2i(imageReady), time.Now().Unix(), id)
	return err
}

// DeleteDockerHost removes a host by GUID.
func (s *Store) DeleteDockerHost(guid string) error {
	_, err := s.db.Exec(`DELETE FROM docker_hosts WHERE guid=?`, guid)
	return err
}

// --- Spray pools ----------------------------------------------------------

// CreateSprayPool inserts a pool.
func (s *Store) CreateSprayPool(p *SprayPool) error {
	if p.GUID == "" {
		p.GUID = uuid.NewString()
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now()
	}
	res, err := s.db.Exec(`INSERT INTO spray_pools
		(guid, name, simultaneous, delay_min_ms, delay_max_ms, use_tor, proxy,
		 include_hosts, exclude_hosts, spray_min_lines, spray_max_lines,
		 enum_min_lines, enum_max_lines, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.GUID, p.Name, p.Simultaneous, p.DelayMinMS, p.DelayMaxMS, b2i(p.UseTor),
		p.Proxy, p.IncludeHosts, p.ExcludeHosts,
		p.SprayMinLines, p.SprayMaxLines, p.EnumMinLines, p.EnumMaxLines,
		p.CreatedAt.Unix())
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

const poolCols = `id, guid, name, simultaneous, delay_min_ms, delay_max_ms,
	use_tor, proxy, include_hosts, exclude_hosts,
	spray_min_lines, spray_max_lines, enum_min_lines, enum_max_lines, created_at`

func scanPool(sc interface{ Scan(...any) error }) (*SprayPool, error) {
	var p SprayPool
	var proxy, inc, exc sql.NullString
	var useTor int
	var created int64
	err := sc.Scan(&p.ID, &p.GUID, &p.Name, &p.Simultaneous, &p.DelayMinMS,
		&p.DelayMaxMS, &useTor, &proxy, &inc, &exc,
		&p.SprayMinLines, &p.SprayMaxLines, &p.EnumMinLines, &p.EnumMaxLines, &created)
	if err != nil {
		return nil, err
	}
	p.UseTor = useTor != 0
	p.Proxy, p.IncludeHosts, p.ExcludeHosts = proxy.String, inc.String, exc.String
	p.CreatedAt = time.Unix(created, 0)
	return &p, nil
}

// ListSprayPools returns all pools.
func (s *Store) ListSprayPools() ([]*SprayPool, error) {
	rows, err := s.db.Query(`SELECT ` + poolCols + ` FROM spray_pools ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*SprayPool
	for rows.Next() {
		p, err := scanPool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetSprayPool returns a pool by id.
func (s *Store) GetSprayPool(id int64) (*SprayPool, error) {
	row := s.db.QueryRow(`SELECT `+poolCols+` FROM spray_pools WHERE id=?`, id)
	p, err := scanPool(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// GetSprayPoolByGUID returns a pool by GUID.
func (s *Store) GetSprayPoolByGUID(guid string) (*SprayPool, error) {
	row := s.db.QueryRow(`SELECT `+poolCols+` FROM spray_pools WHERE guid=?`, guid)
	p, err := scanPool(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return p, err
}

// UpdateSprayPool updates a pool (by GUID).
func (s *Store) UpdateSprayPool(p *SprayPool) error {
	_, err := s.db.Exec(`UPDATE spray_pools SET name=?, simultaneous=?, delay_min_ms=?,
		delay_max_ms=?, use_tor=?, proxy=?, include_hosts=?, exclude_hosts=?,
		spray_min_lines=?, spray_max_lines=?, enum_min_lines=?, enum_max_lines=? WHERE guid=?`,
		p.Name, p.Simultaneous, p.DelayMinMS, p.DelayMaxMS, b2i(p.UseTor), p.Proxy,
		p.IncludeHosts, p.ExcludeHosts,
		p.SprayMinLines, p.SprayMaxLines, p.EnumMinLines, p.EnumMaxLines, p.GUID)
	return err
}

// DeleteSprayPool removes a pool by GUID.
func (s *Store) DeleteSprayPool(guid string) error {
	_, err := s.db.Exec(`DELETE FROM spray_pools WHERE guid=?`, guid)
	return err
}

// DefaultPoolName is the auto-created worker pool used when a campaign has no
// explicit pool. A worker only ever runs attached to a real pool — there is no
// implicit pool — so this row is ensured to exist.
const DefaultPoolName = "default"

// EnsureDefaultPool creates the default worker pool when no pool exists, and
// returns it. Params: 1 simultaneous container, 50/50 lines per docker for both
// spray and user enumeration.
func (s *Store) EnsureDefaultPool() (*SprayPool, error) {
	pools, err := s.ListSprayPools()
	if err != nil {
		return nil, err
	}
	if len(pools) > 0 {
		// Prefer an existing pool literally named "default"; otherwise the first.
		for _, p := range pools {
			if p.Name == DefaultPoolName {
				return p, nil
			}
		}
		return pools[0], nil
	}
	p := &SprayPool{
		Name: DefaultPoolName, Simultaneous: 1,
		DelayMinMS: 100, DelayMaxMS: 500, UseTor: true,
		SprayMinLines: 50, SprayMaxLines: 50, EnumMinLines: 50, EnumMaxLines: 50,
	}
	if err := s.CreateSprayPool(p); err != nil {
		return nil, err
	}
	return p, nil
}

// --- Settings -------------------------------------------------------------

// SetSetting stores a key/value setting.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO app_settings (key, value, updated_at)
		VALUES (?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		key, value, time.Now().Unix())
	return err
}

// GetSetting returns a setting value and whether it was present.
func (s *Store) GetSetting(key string) (string, bool, error) {
	var v sql.NullString
	err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v.String, true, nil
}
