// Package datadir resolves the on-disk location of the program's state: TLS
// certificate/key, the user database, the sessions and all spray data.
//
// By default everything lives in the CURRENT WORKING DIRECTORY (the execution
// location), so a run is self-contained where it is launched. The --home flag
// switches the default to ~/.shadowspray (%USERPROFILE%\.shadowspray on Windows),
// and --data-dir overrides both with an explicit path.
package datadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Default is the default data directory: the current working directory (the
// execution location). Not the user's home.
const Default = "."

// HomeDefault is the data directory used when --home is given.
const HomeDefault = "~/.shadowspray"

// Dir is a resolved data directory.
type Dir struct {
	Root string
}

// Resolve returns the absolute data directory for path (Default when empty).
func Resolve(path string) (*Dir, error) {
	if path == "" {
		path = Default
	}
	path, err := expandHome(path)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return &Dir{Root: abs}, nil
}

// Ensure creates the data directory (0700) when it does not exist yet.
func (d *Dir) Ensure() error {
	st, err := os.Stat(d.Root)
	if err == nil {
		if !st.IsDir() {
			return fmt.Errorf("data directory %q exists but is not a directory "+
				"(use --data-dir to choose another folder)", d.Root)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.MkdirAll(d.Root, 0o700)
}

// TLSDir is the folder holding the certificate and private key.
func (d *Dir) TLSDir() string { return filepath.Join(d.Root, "tls") }

// CertFile is the PEM certificate path.
func (d *Dir) CertFile() string { return filepath.Join(d.TLSDir(), "cert.pem") }

// KeyFile is the PEM private key path.
func (d *Dir) KeyFile() string { return filepath.Join(d.TLSDir(), "key.pem") }

// UsersFile is the JSON user database path.
func (d *Dir) UsersFile() string { return filepath.Join(d.Root, "users.json") }

// DatabaseFile is the SQLite database: sessions and ShadowSpray state.
func (d *Dir) DatabaseFile() string { return filepath.Join(d.Root, "shadowspray.db") }

// WordlistsDir holds the uploaded/downloaded wordlist files.
func (d *Dir) WordlistsDir() string { return filepath.Join(d.Root, "wordlists") }

// BrandingDir holds uploaded branding files (logo, favicon).
func (d *Dir) BrandingDir() string { return filepath.Join(d.Root, "branding") }

// PadsDir holds the encrypted PastePad contents, one file per pad UUID.
func (d *Dir) PadsDir() string { return filepath.Join(d.Root, "pads") }

// expandHome turns a leading "~" into the user's home directory.
func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, `~\`) {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the home directory (use --data-dir): %w", err)
	}
	return filepath.Join(home, path[1:]), nil
}
