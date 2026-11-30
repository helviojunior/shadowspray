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
