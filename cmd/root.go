package cmd

import (
	"fmt"
	"os"

	"github.com/helviojunior/shadowspray/internal/ascii"
	"github.com/helviojunior/shadowspray/pkg/datadir"
	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/spf13/cobra"
)

var globalOpts = struct {
	DataDir string
	Home    bool
	Debug   bool
	Verbose int
	Silence bool
}{}

var rootCmd = &cobra.Command{
	Use:   "shadowspray",
	Short: "shadowspray (ShadowSpray - Password Spray Orchestrator) is a stand-alone, encrypted password spray manager",
	Long:  ascii.Logo(),
	Example: `
   - shadowspray create-tls
   - shadowspray create-tls --host files.corp.local --host 10.0.0.5
   - shadowspray create-tls --cert /etc/ssl/my.crt --key /etc/ssl/my.key

   - shadowspray add-user -u admin
   - shadowspray add-user -u bob -p 'S3cret!' --readonly
   - shadowspray add-user -u bob --update
   - shadowspray mfa-qr -u bob

   - shadowspray web
   - shadowspray web -r /data -b 0.0.0.0 -p 8443
   - shadowspray web -r /srv/share --readonly --show-hidden`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		if cmd.CalledAs() != "version" && !globalOpts.Silence {
			fmt.Println(ascii.Logo())
		}
		v := globalOpts.Verbose
		if globalOpts.Debug && v < 2 {
			v = 2
		}
		switch {
		case globalOpts.Silence:
			log.EnableSilence()
		default:
			log.SetVerbosity(v)
			if v > 0 {
				log.Debug("verbose logging enabled", "level", v)
			}
		}
		return nil
	},
}

// dataDir resolves and creates the data directory. Precedence:
// explicit --data-dir > --home (~/.shadowspray) > default (current directory).
func dataDir() (*datadir.Dir, error) {
	path := globalOpts.DataDir
	if path == "" {
		if globalOpts.Home {
			path = datadir.HomeDefault
		} else {
			path = datadir.Default
		}
	}
	d, err := datadir.Resolve(path)
	if err != nil {
		return nil, err
	}
	if err := d.Ensure(); err != nil {
		return nil, err
	}
	return d, nil
}

// Execute runs the CLI.
func Execute() {
	if err := ascii.SetConsoleColors(); err != nil {
		log.Debug("failed to set console colors", "err", err)
	}
	rootCmd.CompletionOptions.DisableDefaultCmd = true
	rootCmd.SilenceErrors = true
	rootCmd.SilenceUsage = true
	if err := rootCmd.Execute(); err != nil {
		log.Error(err.Error())
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringVar(&globalOpts.DataDir, "data-dir", "",
		"Directory for all data (TLS, users, SQLite); default: current directory")
	rootCmd.PersistentFlags().BoolVar(&globalOpts.Home, "home", false,
		"Store data under ~/.shadowspray instead of the current directory")
	rootCmd.PersistentFlags().CountVarP(&globalOpts.Verbose, "verbose", "v", "Verbosity level: -v debug (TLS/HTTP errors, read calls), -vv trace (every request)")
	rootCmd.PersistentFlags().BoolVarP(&globalOpts.Debug, "debug-log", "D", false, "Enable full debug logging (same as -vv)")
	rootCmd.PersistentFlags().BoolVarP(&globalOpts.Silence, "quiet", "q", false, "Silence (almost all) logging")
}
