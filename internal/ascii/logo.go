package ascii

import (
	"fmt"
	"strings"

	"github.com/helviojunior/shadowspray/internal/version"
)

// logoArt is the coloured "ShadowSpray" banner (white SHADOW + red SPRAY). ANSI
// SGR escapes are written with a
// bare "[0..." for source legibility; the ESC byte is substituted in by the
// package-level logo var below.
const logoArt = ` [0;97m█[0;37m▀▀[0;97m▀▀[0;37m █   [0;97m█[0;37m ▄▀[0;97m▀▀▄[0;37m ▓[0;97m▀▀▄[0;37m  ▄[0;97m▀▀▄[0;37m  ▓  [0;97m▀▄[0m [0;97m█[0;31m▀▀[0;91m▀[0;97m▀[0;37m [0;31m▓[0;91m▀[0;97m▀▄[0;37m  [0;31m█▀[0;91m▀[0;97m▀▄[0;37m [0;31m▄▀[0;91m▀[0;97m▀▄[0;37m [0;31m█[0;37m   [0;97m█[0m
 [0;97m▀[0;37m▀▀[0;97m▀[0;37m▄ ▓[0;90m▀[0;37m▀[0;97m▀[0;97;47m▀[0;37m ▓[0;90m▄[0;37m▄▄[0;97;47m▀[0;37m ▒   [0;97;47m▀[0;37m ▒   [0;97;47m▀[0;37m ▒ ▄ [0;97;47m▀[0m [0;91m▀[0;31m▀▀[0;91m▀[0;37m▄ [0;31m▒[0;90m▄[0;31m▄[0;90;47m▄[0;91m▀[0;37m [0;31m▓[0;90m▄[0;31m▄▄[0;91m▀[0;37m [0;31m▓[0;90m▄[0;31m▄▄[0;91;41m▀[0;37m  [0;90m▀[0;31m▀[0;91m▀[0;91;41m▀[0m
 [0;90m▄[0;37m▄▄▄▀ ▒   █ ▒   █ ░▄▄▄▀ ▀▄▄▄▀ [0;90m▀[0;37m▄▀▄▀[0m [0;90m▄[0;31m▄▄▄▀[0;37m [0;31m░[0;37m     [0;31m▒[0;37m   [0;31m█[0;37m [0;31m▒[0;37m   [0;31m█[0;37m [0;31m▓▄▄[0;90m▄▀[0m
`

// logo is logoArt with real ESC bytes substituted for the bare "[0" markers.
var logo = strings.ReplaceAll(logoArt, "[0", "\x1b[0")

// Logo returns the banner including the current version. The version/author
// line is right-aligned to the subtitle width.
func Logo() string {
	subtitle := fmt.Sprintf("Password Spray Manager - v%s", version.Version)
	if pad := 66 - len([]rune(subtitle)); pad > 0 {
		subtitle = strings.Repeat(" ", pad) + subtitle
	}

	author := "by Helvio Junior (m4v3r1ck)"
	if pad := 66 - len([]rune(author)); pad > 0 {
		author = strings.Repeat(" ", pad) + author
	}

	return "\n" + logo + "\n\033[91m" + subtitle + "\033[0m\n" + author + "\n"
}

// LogoHelp prefixes a help/long text with the banner.
func LogoHelp(s string) string {
	return Logo() + "\n" + s
}
