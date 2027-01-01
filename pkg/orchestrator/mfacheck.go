package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// CheckCredentialMFA runs the O365 MFA gap-matrix (docker/o365_mfa_gap_matrix)
// against one found credential: it confirms whether the credential is real or a
// false positive and whether any channel accepts the password without MFA, then
// writes both verdicts back onto the credential row and records the run in
// mfa_checks. The console output streams into the credential's campaign Console
// (job id 0, a fresh instance id), so it is visible live and in the per-instance
// log. It follows the campaign's pool/host and Tor/profile; with no campaign it
// uses the default pool and any enabled host.
//
// This runs independently of the spray job queue, so it works even when the
// campaign is stopped. checkID is a pending mfa_checks row (see CreateMFACheck).
func (o *Orchestrator) CheckCredentialMFA(ctx context.Context, credID, checkID int64) error {
	cred, err := o.store.GetCredential(credID)
	if err != nil {
		_ = o.store.FinishMFACheck(checkID, spraydb.MFAFailed, false, false, false, "", "credential not found: "+err.Error())
		return err
	}
	campaignID := cred.CampaignID
	var camp *spraydb.Campaign
	if campaignID != 0 {
		camp, _ = o.store.GetCampaign(campaignID)
	}
	// Per-client verdict policy: the credential's client (via its campaign) may
	// mark its O365 tenant's OAuth signal as unreliable, so the check trusts the
	// legacy protocols over OAuth for validity. With no campaign/client, the default
	// policy applies.
	var legacyAuthoritative bool
	if camp != nil && camp.ClientID != 0 {
		if cl, cerr := o.store.GetClient(camp.ClientID); cerr == nil && cl != nil {
			legacyAuthoritative = cl.MFALegacyAuthoritative
		}
	}
	pool := o.resolvePoolMaybe(camp)
	hosts, _ := o.selectHosts(pool)
	if len(hosts) == 0 {
		// Fallback: any enabled host (the pool's include/exclude may be empty or
		// exclude everything, or the campaign may be gone).
		hosts, _ = o.store.ListDockerHosts(true)
	}
	if len(hosts) == 0 {
		msg := "no enabled Docker hosts for the MFA check"
		_ = o.store.FinishMFACheck(checkID, spraydb.MFAFailed, false, false, false, "", msg)
		o.mfaLog(campaignID, "", "[mfa-check] "+msg+"\n")
		return fmt.Errorf("%s", msg)
	}

	instanceID := uuid.NewString()
	_ = o.store.StartMFACheck(checkID, instanceID)

	user := cred.Username
	if cred.Domain != "" {
		user = cred.Username + "@" + cred.Domain
	}
	useTor := pool.UseTor && (camp == nil || camp.Profile == spraydb.ProfileFull)
	params := sprayer.Params{
		Mode:                   sprayer.ModeMFACheck,
		Domain:                 cred.Domain,
		User:                   user,
		Password:               cred.Password,
		InstanceID:             instanceID,
		Version:                o.cfg.Version,
		UseTor:                 useTor,
		Proxy:                  pool.Proxy,
		MFALegacyAuthoritative: legacyAuthoritative,
	}
	sp := sprayer.Get(sprayer.FuncO365MFAGapMatrix)
	if sp == nil {
		msg := "sprayer o365_mfa_gap_matrix not registered"
		_ = o.store.FinishMFACheck(checkID, spraydb.MFAFailed, false, false, false, "", msg)
		return fmt.Errorf("%s", msg)
	}
	plan, err := sp.Plan(params)
	if err != nil {
		_ = o.store.FinishMFACheck(checkID, spraydb.MFAFailed, false, false, false, "", "plan: "+err.Error())
		o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] plan falhou: %v\n", err))
		return err
	}
	imageRef := sprayer.ImageName(sprayer.FuncO365MFAGapMatrix, o.cfg.Version)

	sink := func(stream string, chunk []byte) {
		for _, line := range splitLogLines(string(chunk)) {
			_, _ = o.store.AppendJobLog(0, campaignID, instanceID, stream, line)
		}
	}

	o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] iniciando verificação de MFA para %s (instance %s)\n", user, instanceID))

	var lastErr error
	for _, h := range hosts {
		bctx, bcancel := context.WithTimeout(ctx, 30*time.Minute)
		_, eerr := o.runner.EnsureImage(bctx, h, imageRef, o.cfg.Version)
		bcancel()
		if eerr != nil {
			lastErr = eerr
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] [host %s] falha ao preparar a imagem: %v\n", h.Name, eerr))
			continue
		}
		name := fmt.Sprintf("shadowspray_mfa_%d_%d", checkID, time.Now().UnixNano())
		log.Info("launching mfa-check container", "check", checkID, "credential", credID, "host", h.Name, "image", imageRef)
		res, runErr := o.runner.Run(ctx, h, plan, name, sink)
		if runErr != nil {
			lastErr = runErr
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] [host %s] execução falhou: %v\n", h.Name, runErr))
			continue
		}

		out, perr := sp.Parse(params, res.Collected)
		if perr != nil || out.MFA == nil || len(out.MFA.Report) == 0 {
			// No report produced: the script never got far enough (e.g. an arg/
			// network error). The non-zero exit is expected ONLY for the false-
			// positive abort, which still writes a report; without one it is a
			// genuine failure.
			lastErr = fmt.Errorf("no report produced (exit %d)", res.ExitCode)
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] [host %s] sem relatório (exit %d)\n", h.Name, res.ExitCode))
			continue
		}

		// Merge the per-instance HTTP audit trail (never fatal).
		if n, aerr := mergeAuditDB(o.store, out.AuditDB, instanceID, 0, campaignID, h.ID); aerr != nil {
			log.Debug("mfa audit merge failed", "check", checkID, "err", aerr)
		} else if n > 0 {
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] merged %d audited request(s)\n", n))
		}

		m := out.MFA
		// Write the headline verdict onto the credential row (false_positive /
		// bypass_mfa) and record the run.
		if verr := o.store.SetCredentialMFAVerdict(credID, m.FalsePositive, m.BypassMFA); verr != nil {
			log.Warn("mfa verdict write failed", "credential", credID, "err", verr)
		}
		resultJSON := mfaResultJSON(m)
		_ = o.store.FinishMFACheck(checkID, spraydb.MFACompleted, m.CredentialValid, m.FalsePositive, m.BypassMFA, resultJSON, "")

		switch {
		case m.BypassMFA:
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] \x1b[31mBYPASS DE MFA CONFIRMADO\x1b[0m para %s (%s)\n", user, mfaChannels(m)))
		case m.FalsePositive:
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] \x1b[33mFALSO POSITIVO\x1b[0m: credencial de %s é inválida (%s)\n", user, m.PreflightCode))
		case m.CredentialValid:
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] credencial de %s válida; MFA/CA cobriu todos os recursos testados\n", user))
		default:
			o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] verificação de %s concluída sem veredito conclusivo\n", user))
		}

		// A false-positive flip changes the authoritative e-mail roster (flagged
		// credentials drop out), so reconcile it — but only the affected e-mail's
		// row, not the whole table (a full rebuild per check is O(whole table)).
		if m.FalsePositive {
			if cred, gerr := o.store.GetCredential(credID); gerr == nil {
				if rerr := o.store.ReconcileEmailStatusForUser(cred.Domain, cred.Username); rerr != nil {
					log.Debug("mfa reconcile failed", "check", checkID, "err", rerr)
				}
			} else if _, rerr := o.store.ReconcileEmailStatus(); rerr != nil {
				log.Debug("mfa reconcile failed", "check", checkID, "err", rerr)
			}
		}
		return nil
	}

	msg := "all hosts failed"
	if lastErr != nil {
		msg = lastErr.Error()
	}
	_ = o.store.FinishMFACheck(checkID, spraydb.MFAFailed, false, false, false, "", msg)
	o.mfaLog(campaignID, instanceID, fmt.Sprintf("[mfa-check] falhou: %s\n", msg))
	return lastErr
}

// resolvePoolMaybe returns the campaign's pool, or the default pool when there
// is no campaign (manual check on a credential whose campaign is gone).
func (o *Orchestrator) resolvePoolMaybe(camp *spraydb.Campaign) *spraydb.SprayPool {
	if camp != nil {
		return o.resolvePool(camp)
	}
	if p, err := o.store.EnsureDefaultPool(); err == nil && p != nil {
		return p
	}
	return &spraydb.SprayPool{Name: spraydb.DefaultPoolName, Simultaneous: 1}
}

// mfaLog appends a line to the credential's campaign console under the check's
// instance id (job id 0), so the run is visible live and in the instance log.
func (o *Orchestrator) mfaLog(campaignID int64, instanceID, msg string) {
	_, _ = o.store.AppendJobLog(0, campaignID, instanceID, "system", msg)
}

func mfaChannels(m *sprayer.MFAResult) string {
	parts := make([]string, 0, len(m.TokenGaps)+len(m.LegacyAccepted))
	parts = append(parts, m.TokenGaps...)
	parts = append(parts, m.LegacyAccepted...)
	if len(parts) == 0 {
		return "canal não identificado"
	}
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ", "
		}
		out += p
	}
	return out
}

func mfaResultJSON(m *sprayer.MFAResult) string {
	b, err := json.Marshal(struct {
		CredentialValid bool     `json:"credential_valid"`
		FalsePositive   bool     `json:"false_positive"`
		BypassMFA       bool     `json:"bypass_mfa"`
		TokenGaps       []string `json:"token_gaps"`
		LegacyAccepted  []string `json:"legacy_accepted"`
		PreflightCode   string   `json:"preflight_code"`
	}{
		CredentialValid: m.CredentialValid,
		FalsePositive:   m.FalsePositive,
		BypassMFA:       m.BypassMFA,
		TokenGaps:       m.TokenGaps,
		LegacyAccepted:  m.LegacyAccepted,
		PreflightCode:   m.PreflightCode,
	})
	if err != nil {
		return "{}"
	}
	return string(b)
}
