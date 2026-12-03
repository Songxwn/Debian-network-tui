package packages

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DebFindResult holds discovered local .deb packages beside the binary.
type DebFindResult struct {
	Dir       string
	Ifenslave []string // absolute paths
	VLAN      []string
	NetTools  []string
}

// Found returns all discovered package paths (ifenslave, vlan, net-tools).
func (r DebFindResult) Found() []string {
	out := append([]string{}, r.Ifenslave...)
	out = append(out, r.VLAN...)
	out = append(out, r.NetTools...)
	return out
}

// SelfDir returns the directory containing the running executable.
func SelfDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve executable symlink: %w", err)
	}
	return filepath.Dir(exe), nil
}

// FindBondVLANDebs searches dir for local ifenslave / vlan / net-tools .deb packages.
func FindBondVLANDebs(dir string) (DebFindResult, error) {
	res := DebFindResult{Dir: dir}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return res, fmt.Errorf("read directory %s: %w", dir, err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".deb") {
			continue
		}
		abs := filepath.Join(dir, name)
		switch {
		case strings.Contains(lower, "ifenslave"):
			res.Ifenslave = append(res.Ifenslave, abs)
		case strings.Contains(lower, "net-tools") || strings.Contains(lower, "net_tools"):
			res.NetTools = append(res.NetTools, abs)
		case strings.Contains(lower, "vlan"):
			res.VLAN = append(res.VLAN, abs)
		}
	}
	sort.Strings(res.Ifenslave)
	sort.Strings(res.VLAN)
	sort.Strings(res.NetTools)
	return res, nil
}

// InstallLocalDebs installs the given .deb files with apt-get.
func InstallLocalDebs(debs []string) (string, error) {
	if len(debs) == 0 {
		return "", fmt.Errorf("no .deb packages to install")
	}
	apt, err := exec.LookPath("apt-get")
	if err != nil {
		apt, err = exec.LookPath("apt")
		if err != nil {
			return "", fmt.Errorf("apt-get/apt not found")
		}
	}

	args := []string{"install", "-y", "--allow-downgrades"}
	args = append(args, debs...)

	cmd := exec.Command(apt, args...)
	cmd.Env = append(os.Environ(),
		"DEBIAN_FRONTEND=noninteractive",
		"NEEDRESTART_MODE=a",
	)
	out, err := cmd.CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		if msg == "" {
			return "", fmt.Errorf("apt install failed: %w", err)
		}
		return msg, fmt.Errorf("apt install failed: %s", msg)
	}
	if msg == "" {
		msg = "Packages installed successfully."
	}
	return msg, nil
}

// MissingRequired returns human-readable patterns for required packages that were not found.
func (r DebFindResult) MissingRequired() []string {
	var miss []string
	if len(r.Ifenslave) == 0 {
		miss = append(miss, "ifenslave_*.deb")
	}
	if len(r.VLAN) == 0 {
		miss = append(miss, "vlan_*.deb")
	}
	if len(r.NetTools) == 0 {
		miss = append(miss, "net-tools_*.deb")
	}
	return miss
}

// RequiredPackages are the Debian packages used by the bond/VLAN features.
var RequiredPackages = []string{"ifenslave", "vlan", "net-tools"}

// PackageInstalled reports whether a dpkg package is fully installed.
func PackageInstalled(name string) bool {
	out, err := exec.Command("dpkg-query", "-W", "-f=${Status}", name).CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "install ok installed")
}

// MissingRequiredPackages returns required package names that are not installed.
func MissingRequiredPackages() []string {
	var missing []string
	for _, name := range RequiredPackages {
		if !PackageInstalled(name) {
			missing = append(missing, name)
		}
	}
	return missing
}

// AutoInstallRequired installs missing required packages. It prefers local
// .deb files next to the binary when the complete set is present, otherwise it
// falls back to apt-get. The returned missing slice lists packages that were
// absent before installation.
func AutoInstallRequired() (missing []string, detail string, err error) {
	missing = MissingRequiredPackages()
	if len(missing) == 0 {
		return nil, "", nil
	}

	var notes []string
	if dir, derr := SelfDir(); derr == nil {
		found, ferr := FindBondVLANDebs(dir)
		if ferr == nil && len(found.MissingRequired()) == 0 {
			msg, ierr := InstallLocalDebs(found.Found())
			if ierr == nil {
				notes = append(notes, "installed from local .deb")
				if msg != "" {
					notes = append(notes, msg)
				}
				return missing, strings.Join(notes, "\n"), nil
			}
			notes = append(notes, "local .deb install failed: "+ierr.Error())
		}
	}

	apt, aerr := exec.LookPath("apt-get")
	if aerr != nil {
		apt, aerr = exec.LookPath("apt")
	}
	if aerr != nil {
		notes = append(notes, "apt-get/apt not found")
		return missing, strings.Join(notes, "\n"), fmt.Errorf("apt-get/apt not found")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	args := append([]string{"install", "-y", "--no-install-recommends"}, missing...)
	cmd := exec.CommandContext(ctx, apt, args...)
	cmd.Env = append(os.Environ(),
		"DEBIAN_FRONTEND=noninteractive",
		"NEEDRESTART_MODE=a",
	)
	out, e := cmd.CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if e != nil {
		if ctx.Err() != nil {
			e = fmt.Errorf("timed out after 180s")
		}
		notes = append(notes, "apt-get install failed: "+e.Error())
		if msg != "" {
			notes = append(notes, msg)
		}
		return missing, strings.Join(notes, "\n"), fmt.Errorf("install %s: %w", strings.Join(missing, ", "), e)
	}
	notes = append(notes, "apt-get install "+strings.Join(missing, " "))
	if msg != "" {
		notes = append(notes, msg)
	}
	return missing, strings.Join(notes, "\n"), nil
}

// InstallBondVLANFromSelfDir finds and installs ifenslave/vlan/net-tools debs next to the binary.
func InstallBondVLANFromSelfDir() (DebFindResult, string, error) {
	dir, err := SelfDir()
	if err != nil {
		return DebFindResult{}, "", err
	}
	found, err := FindBondVLANDebs(dir)
	if err != nil {
		return found, "", err
	}
	if miss := found.MissingRequired(); len(miss) > 0 {
		return found, "", fmt.Errorf("missing packages in %s: %s", dir, strings.Join(miss, ", "))
	}
	msg, err := InstallLocalDebs(found.Found())
	return found, msg, err
}

func basenames(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = filepath.Base(p)
	}
	return out
}
