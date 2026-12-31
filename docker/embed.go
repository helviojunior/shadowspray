// Package dockerassets embeds the sprayer container build contexts so the
// backend can build the image on any Docker host (local or remote) through the
// Docker API, without the host needing the files on disk.
package dockerassets

import "embed"

// TrevorSpray is the TrevorSpray image build context (Dockerfile + scripts).
//
//go:embed trevorspray
var TrevorSpray embed.FS

// TrevorSprayRoot is the subdirectory holding the build context inside the FS.
const TrevorSprayRoot = "trevorspray"

// O365MFAGapMatrix is the O365 MFA gap-matrix image build context (Dockerfile +
// the o365_mfa_gap_matrix.py script + the shared audit shim/helpers).
//
//go:embed o365_mfa_gap_matrix
var O365MFAGapMatrix embed.FS

// O365MFAGapMatrixRoot is the subdirectory holding that build context.
const O365MFAGapMatrixRoot = "o365_mfa_gap_matrix"
