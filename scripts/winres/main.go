// Command winres writes the Windows resources of the agent next to its main
// package: rsrc_windows_amd64.syso and rsrc_windows_arm64.syso, which the Go
// linker embeds in retyc-desktop.exe.
//
//   - the application icon (internal/ui/icons/app.ico) as icon resource 3,
//     the one Wails loads for its windows, dialogs and notifications, and
//     the first icon, the one Explorer shows for the file;
//   - the version information (Properties > Details): product, company,
//     version;
//   - the manifest: Windows 10 and later, per-monitor DPI v2, common
//     controls 6 (task dialogs with their own buttons), long paths, run as
//     the invoker.
//
// The files of version 0.0.0 are committed, so that a plain `go build`
// gets the icon; the release build runs it again with its version:
//
//	go run ./scripts/winres -version 1.2.3
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// appIconID is the resource ID Wails loads the application icon from.
const appIconID = 3

func main() {
	ver := flag.String("version", "0.0.0", "version of the build, without v (1.2.3)")
	icon := flag.String("icon", filepath.Join("internal", "ui", "icons", "app.ico"), "application icon")
	out := flag.String("out", ".", "directory of the main package")
	flag.Parse()
	if err := run(*ver, *icon, *out); err != nil {
		fmt.Fprintln(os.Stderr, "winres:", err)
		os.Exit(1)
	}
}

// numeric is a version Windows can hold: up to four numbers.
var numeric = regexp.MustCompile(`^\d+(\.\d+){0,3}`)

func run(ver, iconPath, out string) error {
	f, err := os.Open(iconPath) //nolint:gosec // G304: a path of the repository
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	ico, err := winres.LoadICO(f)
	if err != nil {
		return fmt.Errorf("%s: %w", iconPath, err)
	}

	rs := winres.ResourceSet{}
	if err := rs.SetIcon(winres.ID(appIconID), ico); err != nil {
		return err
	}

	var vi version.Info
	fileVersion := numeric.FindString(ver)
	if fileVersion == "" {
		fileVersion = "0.0.0"
	}
	vi.SetFileVersion(fileVersion)
	vi.SetProductVersion(fileVersion)
	for key, value := range map[string]string{
		version.ProductName:      "Retyc Desktop",
		version.FileDescription:  "Retyc Desktop",
		version.CompanyName:      "TripleStack SAS",
		version.LegalCopyright:   "© Retyc / TripleStack SAS, MIT License",
		version.OriginalFilename: "retyc-desktop.exe",
		version.InternalName:     "retyc-desktop",
		version.ProductVersion:   ver,
		version.FileVersion:      ver,
	} {
		if err := vi.Set(version.LangDefault, key, value); err != nil {
			return err
		}
	}
	rs.SetVersionInfo(vi)

	rs.SetManifest(winres.AppManifest{
		Identity:            winres.AssemblyIdentity{Name: "com.retyc.desktop", Version: [4]uint16{}},
		Description:         "Retyc Desktop",
		Compatibility:       winres.Win10AndAbove,
		ExecutionLevel:      winres.AsInvoker,
		DPIAwareness:        winres.DPIPerMonitorV2,
		LongPathAware:       true,
		UseCommonControlsV6: true,
	})

	for name, arch := range map[string]winres.Arch{
		"rsrc_windows_amd64.syso": winres.ArchAMD64,
		"rsrc_windows_arm64.syso": winres.ArchARM64,
	} {
		if err := write(filepath.Join(out, name), &rs, arch); err != nil {
			return err
		}
	}

	return nil
}

func write(path string, rs *winres.ResourceSet, arch winres.Arch) error {
	f, err := os.Create(path) //nolint:gosec // G304: a path of the repository
	if err != nil {
		return err
	}
	if err := rs.WriteObject(f, arch); err != nil {
		_ = f.Close()

		return fmt.Errorf("%s: %w", path, err)
	}

	return f.Close()
}
