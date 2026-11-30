package orchestrator

import (
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"time"

	_ "modernc.org/sqlite"

	"github.com/helviojunior/shadowspray/pkg/spraydb"
)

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
