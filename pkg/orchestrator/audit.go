package orchestrator

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// enrichTenantFromAudit mines the per-instance audit DB for the azmap.dev tenant
// lookup response and fills the tenant's related domains (and tenant id / name /
// brand) from its authoritative JSON. TrevorSpray does not print the related
// domains to its text log, so parseTenant cannot see them — they only exist in
// that HTTP response, which the audit shim captured.
func enrichTenantFromAudit(out *sprayer.Outcome) {
	if out == nil || out.Tenant == nil || len(out.AuditDB) == 0 {
		return
	}
	tmp, err := os.CreateTemp("", "ss-tenant-*.db")
	if err != nil {
		return
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.Write(out.AuditDB); err != nil {
		tmp.Close()
		return
	}
	tmp.Close()

	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return
	}
	defer db.Close()

	t := out.Tenant

	// 1) azmap tenant lookup — authoritative tenant id / name / brand / related.
	var azPayload sql.NullString
	if err := db.QueryRow(`SELECT resp_payload FROM calls
		WHERE url LIKE '%azmap.dev%' AND resp_payload IS NOT NULL AND resp_payload<>''
		ORDER BY id DESC LIMIT 1`).Scan(&azPayload); err == nil && azPayload.Valid {
		var data struct {
			TenantID       string   `json:"tenant_id"`
			TenantName     string   `json:"tenant_name"`
			BrandName      string   `json:"brand_name"`
			RelatedDomains []string `json:"related_domains"`
		}
		if json.Unmarshal([]byte(azPayload.String), &data) == nil {
			if data.TenantID != "" {
				t.TenantID = data.TenantID
			}
			if data.TenantName != "" {
				t.TenantName = data.TenantName
			}
			if data.BrandName != "" {
				t.Brand = data.BrandName
			}
			set := map[string]struct{}{}
			for _, d := range existingDomains(t.RelatedDomains) {
				set[d] = struct{}{}
			}
			for _, d := range data.RelatedDomains {
				d = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(d, ".")))
				if d != "" && d != strings.ToLower(t.Domain) && !sprayer.IsNoiseDomain(d) {
					set[d] = struct{}{}
				}
			}
			out2 := make([]string, 0, len(set))
			for d := range set {
				out2 = append(out2, d)
			}
			sort.Strings(out2)
			if b, err := json.Marshal(out2); err == nil {
				t.RelatedDomains = string(b)
			}
		}
	}

	// 2) getuserrealm — authoritative namespace type / federation brand / STS
	//    (AuthURL is present only for Federated tenants; Managed clears it).
	var realmPayload sql.NullString
	if err := db.QueryRow(`SELECT resp_payload FROM calls
		WHERE url LIKE '%getuserrealm%' AND resp_payload IS NOT NULL AND resp_payload<>''
		ORDER BY id DESC LIMIT 1`).Scan(&realmPayload); err == nil && realmPayload.Valid {
		var r struct {
			NameSpaceType       string `json:"NameSpaceType"`
			FederationBrandName string `json:"FederationBrandName"`
			AuthURL             string `json:"AuthURL"`
			STSAuthURL          string `json:"STSAuthURL"`
		}
		if json.Unmarshal([]byte(realmPayload.String), &r) == nil {
			if r.NameSpaceType != "" {
				t.NamespaceType = r.NameSpaceType
			}
			if r.FederationBrandName != "" && t.Brand == "" {
				t.Brand = r.FederationBrandName
			}
			t.AuthURL = r.AuthURL // authoritative: empty for Managed, set for Federated
			if r.STSAuthURL != "" {
				t.STS = r.STSAuthURL
			} else {
				t.STS = r.AuthURL
			}
		}
	}
}

// existingDomains parses a RelatedDomains JSON-array string into a slice.
func existingDomains(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var a []string
	if json.Unmarshal([]byte(s), &a) == nil {
		return a
	}
	return nil
}

// mergeAuditDB reads the per-instance audit SQLite produced inside the container
// (table `calls`) and merges every row into the local external_calls trail,
// stamping campaign/job/host and keying idempotency on (instance_id, src_rowid).
func mergeAuditDB(store *spraydb.Store, auditBytes []byte, instanceID string, jobID, campaignID, hostID int64) (int, error) {
	if len(auditBytes) == 0 {
		return 0, nil
	}
	tmp, err := os.CreateTemp("", "ss-audit-*.db")
	if err != nil {
		return 0, err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.Write(auditBytes); err != nil {
		tmp.Close()
		return 0, err
	}
	tmp.Close()

	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, err
	}
	defer db.Close()

	rows, err := db.Query(`SELECT id, created_at, instance_id, provider, context, method,
		url, remote_ip, status_code, duration_ms, req_headers, req_payload, resp_payload, error
		FROM calls ORDER BY id ASC`)
	if err != nil {
		// A container that made no audited calls may have no table yet.
		return 0, nil
	}
	defer rows.Close()

	merged := 0
	for rows.Next() {
		var id int64
		var created sql.NullInt64
		var inst, provider, context, method, url, remoteIP sql.NullString
		var reqH, reqP, respP, errMsg sql.NullString
		var status, dur sql.NullInt64
		if err := rows.Scan(&id, &created, &inst, &provider, &context, &method, &url,
			&remoteIP, &status, &dur, &reqH, &reqP, &respP, &errMsg); err != nil {
			return merged, err
		}
		ec := &spraydb.ExternalCall{
			InstanceID:  pickInstance(inst.String, instanceID),
			HostID:      hostID,
			CampaignID:  campaignID,
			JobID:       jobID,
			Provider:    provider.String,
			Context:     context.String,
			Method:      method.String,
			URL:         url.String,
			RemoteIP:    remoteIP.String,
			StatusCode:  int(status.Int64),
			DurationMS:  int(dur.Int64),
			ReqHeaders:  reqH.String,
			ReqPayload:  reqP.String,
			RespPayload: respP.String,
			Error:       errMsg.String,
			SrcRowID:    strconv.FormatInt(id, 10),
		}
		if created.Valid {
			ec.CreatedAt = time.Unix(created.Int64, 0)
		}
		ins, err := store.InsertExternalCall(ec)
		if err != nil {
			return merged, fmt.Errorf("merge audit row %d: %w", id, err)
		}
		if ins {
			merged++
		}
	}
	return merged, rows.Err()
}

func pickInstance(fromDB, fallback string) string {
	if fromDB != "" {
		return fromDB
	}
	return fallback
}
