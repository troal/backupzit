package server

import (
	"os"
	"path/filepath"
	"testing"
)

// Each agent is offered the installer of its own system and architecture;
// Linux agents only for amd64 and arm64, a Mac gets the universal package
// (Apple silicon and Intel).
func TestPackageKind(t *testing.T) {
	for _, c := range []struct {
		os, arch string
		want     pkgDesc
	}{
		{"Windows 11 Pro (build 26100)", "amd64", pkgDesc{kind: "msi"}},
		{"Hyper-V Server 2019  (build 17763)", "amd64", pkgDesc{kind: "msi"}}, // #158: no "Windows" in the name
		{"Microsoft Hyper-V Server 2016 (build 14393)", "amd64", pkgDesc{kind: "msi"}},
		{"Azure Stack HCI (build 20348)", "amd64", pkgDesc{kind: "msi"}},
		{"Ubuntu 24.04.1 LTS", "amd64", pkgDesc{kind: "deb", arch: "amd64"}},
		{"Rocky Linux 9.4 (Blue Onyx)", "amd64", pkgDesc{kind: "rpm", arch: "amd64"}},
		{"Ubuntu 24.04.1 LTS", "arm64", pkgDesc{kind: "deb", arch: "arm64"}},
		{"Rocky Linux 9.4 (Blue Onyx)", "arm64", pkgDesc{kind: "rpm", arch: "arm64"}},
		{"Ubuntu 24.04.1 LTS", "386", pkgDesc{}},
		{"macOS 27.0.1 (26A434)", "arm64", pkgDesc{kind: "pkg"}},
		{"macOS 26.5.2 (25F79)", "amd64", pkgDesc{kind: "pkg"}}, // Intel Macs too, since 0.60
		{"macOS 26.5.2 (25F79)", "386", pkgDesc{}},
		{"", "amd64", pkgDesc{}},
	} {
		if got := pkgKindForAgent(Agent{OS: c.os, Arch: c.arch}); got != c.want {
			t.Errorf("%s/%s: %+v, want %+v", c.os, c.arch, got, c.want)
		}
	}
	if got := pkgKindForAgent(Agent{OS: "macOS 27.0.1", Arch: "arm64", Recovery: true}); got.kind != "" {
		t.Errorf("recovery agent: %+v", got)
	}
}

func TestFileKindAndDownloadsOfMacPackage(t *testing.T) {
	if got := fileKind("backupzit-agent_0.60.0_darwin_universal.pkg"); got != "pkg" {
		t.Errorf("fileKind: %q", got)
	}
	// The Apple silicon packages of 0.59 are not offered: an Intel Mac would
	// get one it cannot run.
	for _, n := range []string{"backupzit-agent_0.59.0_darwin_arm64.pkg", "backupzit-agent_0.59.0_darwin_amd64.pkg", "other_0.60.0_darwin_universal.pkg"} {
		if got := fileKind(n); got != "" {
			t.Errorf("fileKind(%s): %q", n, got)
		}
	}
	// Arch-aware installer selection by file name (0.90, #215).
	for _, c := range []struct {
		name string
		want pkgDesc
	}{
		{"backupzit-agent_0.90.0_amd64.deb", pkgDesc{kind: "deb", arch: "amd64"}},
		{"backupzit-agent_0.90.0_arm64.deb", pkgDesc{kind: "deb", arch: "arm64"}},
		{"backupzit-agent-0.90.0-1.x86_64.rpm", pkgDesc{kind: "rpm", arch: "amd64"}},
		{"backupzit-agent-0.90.0-1.aarch64.rpm", pkgDesc{kind: "rpm", arch: "arm64"}},
		{"backupzit-agent-0.90.0-x64.msi", pkgDesc{kind: "msi"}},
		{"backupzit-agent-0.90.0-x64-legacy.msi", pkgDesc{kind: "legacy.msi"}},
		// Older names (without an architecture) are for amd64 Linux machines.
		{"backupzit-agent_0.59.0_amd64.deb", pkgDesc{kind: "deb", arch: "amd64"}},
		{"backupzit-agent-0.59.0-1.x86_64.rpm", pkgDesc{kind: "rpm", arch: "amd64"}},
	} {
		if got := pkgKindForFile(c.name); got != c.want {
			t.Errorf("pkgKindForFile(%s): %+v, want %+v", c.name, got, c.want)
		}
	}
	title, _, _, _, ok := classify("backupzit-agent_0.60.0_darwin_universal.pkg")
	if !ok || title != "macOS agent" {
		t.Errorf("classify: %q %v", title, ok)
	}
}

// A Mac running an older agent is offered the newest .pkg, and only that.
func TestAvailableUpdatesForMac(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"backupzit-agent_0.59.0_darwin_arm64.pkg",
		"backupzit-agent_0.60.0_darwin_universal.pkg",
		"backupzit-agent-0.61.0-x64.msi",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{DistDir: dir}
	mac := Agent{ID: 1, OS: "macOS 27.0.1 (26A434)", Arch: "arm64", Version: "0.59.1"}
	current := Agent{ID: 2, OS: "macOS 27.0.1 (26A434)", Arch: "arm64", Version: "0.60.0"}
	intel := Agent{ID: 3, OS: "macOS 26.5.2 (25F79)", Arch: "amd64", Version: "0.59.9"}
	got := s.availableUpdates([]Agent{mac, current, intel})
	if u := got[1]; u.File != "backupzit-agent_0.60.0_darwin_universal.pkg" || u.Version != "0.60.0" {
		t.Errorf("older Mac: %+v", u)
	}
	if u := got[3]; u.File != "backupzit-agent_0.60.0_darwin_universal.pkg" {
		t.Errorf("Intel Mac: %+v", u)
	}
	if u, ok := got[2]; ok {
		t.Errorf("up-to-date Mac offered %+v", u)
	}
}

// Linux agents get updates of their architecture (0.90, #215): each arch
// independently picks the newest available version for it, just like the
// initial installation path (agentPackage). An agent without an update
// package for its arch gets no update (not the wrong arch).
func TestAvailableUpdatesLinuxArch(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{
		"backupzit-agent_0.87.0_amd64.deb",
		"backupzit-agent_0.87.0_arm64.deb",
		"backupzit-agent-0.87.0-1.x86_64.rpm",
		"backupzit-agent-0.87.0-1.aarch64.rpm",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{DistDir: dir}
	// Older amd64 agents of both formats get the amd64 update.
	amdDeb := Agent{ID: 1, OS: "Ubuntu 24.04.1 LTS", Arch: "amd64", Version: "0.86.0"}
	amdRpm := Agent{ID: 2, OS: "Rocky Linux 9.4 (Blue Onyx)", Arch: "amd64", Version: "0.86.0"}
	// Older arm64 agents get the arm64 update.
	armDeb := Agent{ID: 3, OS: "Ubuntu 24.04.1 LTS", Arch: "arm64", Version: "0.86.0"}
	armRpm := Agent{ID: 4, OS: "Rocky Linux 9.4 (Blue Onyx)", Arch: "arm64", Version: "0.86.0"}
	// Up-to-date agent gets none.
	current := Agent{ID: 5, OS: "Ubuntu 24.04.1 LTS", Arch: "amd64", Version: "0.87.0"}
	// 386 gets none (no update package for it).
	_386 := Agent{ID: 6, OS: "Ubuntu 24.04.1 LTS", Arch: "386", Version: "0.86.0"}
	got := s.availableUpdates([]Agent{amdDeb, amdRpm, armDeb, armRpm, current, _386})
	if u := got[1]; u.File != "backupzit-agent_0.87.0_amd64.deb" {
		t.Errorf("amd64 deb: %+v", u)
	}
	if u := got[2]; u.File != "backupzit-agent-0.87.0-1.x86_64.rpm" {
		t.Errorf("amd64 rpm: %+v", u)
	}
	if u := got[3]; u.File != "backupzit-agent_0.87.0_arm64.deb" {
		t.Errorf("arm64 deb: %+v", u)
	}
	if u := got[4]; u.File != "backupzit-agent-0.87.0-1.aarch64.rpm" {
		t.Errorf("arm64 rpm: %+v", u)
	}
	if u, ok := got[5]; ok {
		t.Errorf("up-to-date agent offered %+v", u)
	}
	if u, ok := got[6]; ok {
		t.Errorf("386 agent offered %+v", u)
	}
}

// Downloads of the same position keep one order (by title): the macOS
// package after the rpm, whatever order the folder lists them in.
func TestDownloadsOrderStable(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"backupzit-agent_0.59.0_darwin_universal.pkg", "backupzit-agent-0.59.0-1.x86_64.rpm", "backupzit-agent_0.59.0_amd64.deb"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{DistDir: dir}
	for range 20 {
		d := s.downloads()
		if len(d) != 3 || d[1].Title != "Linux agent — AlmaLinux / Rocky Linux" || d[2].Title != "macOS agent" {
			t.Fatalf("order: %+v", d)
		}
	}
}

// Windows editions whose product name lacks the word Windows are Windows
// for the OS family (job groups, pins), SQL Server and Windows paths (#158).
func TestWindowsOSNames(t *testing.T) {
	for name, want := range map[string]string{
		"Hyper-V Server 2019  (build 17763)":           GroupWindows,
		"Microsoft Hyper-V Server 2016 (build 14393)":  GroupWindows,
		"Azure Stack HCI (build 20348)":                GroupWindows,
		"Windows Server 2022 Datacenter (build 20348)": GroupWindows,
		"Debian GNU/Linux 13 (trixie)":                 GroupLinux,
		"Proxmox VE 9.1":                               GroupLinux,
		"macOS 26.5.2 (25F79)":                         GroupMacOS,
	} {
		if got := osFamily(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if err := sqlAgentOK(Agent{Hostname: "hv1", OS: "Hyper-V Server 2019  (build 17763)"}, "postgres"); err == nil {
		t.Error("PostgreSQL accepted on Hyper-V Server (a Windows host)")
	}
}
