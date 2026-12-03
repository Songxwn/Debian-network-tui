package main

import (
	"fmt"
	"os"
	"os/user"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/debian-network-tui/debian-network-tui/internal/appconf"
	"github.com/debian-network-tui/debian-network-tui/internal/packages"
	"github.com/debian-network-tui/debian-network-tui/internal/tui"
)

// Set by CI via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "-v" || os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("debian-network-tui", version)
		return
	}

	startupNotice := ""
	if err := requireRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\nRun as root: sudo debian-network-tui\n\n", err)
	} else if missing := packages.MissingRequiredPackages(); len(missing) > 0 {
		fmt.Fprintf(os.Stderr, "Missing packages: %s — installing...\n", strings.Join(missing, ", "))
		if _, _, ierr := packages.AutoInstallRequired(); ierr != nil {
			startupNotice = "Package auto-install failed: " + ierr.Error()
			fmt.Fprintf(os.Stderr, "Warning: package auto-install failed: %v\n", ierr)
		} else {
			startupNotice = "Auto-installed required packages: " + strings.Join(missing, ", ")
		}
	}

	cfgPath := "/etc/network/interfaces"
	if v := os.Getenv("INTERFACES_FILE"); v != "" {
		cfgPath = v
	}

	opts := tui.Options{
		AutoRestartNetworking: appconf.DefaultAutoRestartNetworking,
		StartupNotice:         startupNotice,
	}
	if dir, err := packages.SelfDir(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
	} else if cfg, err := appconf.Load(dir); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
	} else {
		opts.AutoRestartNetworking = cfg.AutoRestartNetworking
	}

	m := tui.New(cfgPath, opts)
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Fatal error: %v\n", err)
		os.Exit(1)
	}
}

func requireRoot() error {
	u, err := user.Current()
	if err != nil {
		return fmt.Errorf("cannot determine current user: %w", err)
	}
	if u.Uid != "0" {
		return fmt.Errorf("not running as root (uid=%s)", u.Uid)
	}
	return nil
}
