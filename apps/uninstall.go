package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// App is one installed thing the uninstaller can list.
type App struct {
	ID      string `json:"id"`      // package name (android) or rpm name (sailfish)
	Version string `json:"version"` // best-effort
	Source  string `json:"source"`  // "android" | "sailfish"
}

const backupStageDir = stageDir + "/cbbackup" // /home/defaultuser/android_storage/Download/cbbackup
const backupStageAndroid = androidView + "/cbbackup"

// buildAndroidListScript lists third-party (user-installed) Android packages.
func buildAndroidListScript() string {
	return attachPrefix + "\n$ATT " + pmBin + " list packages -3"
}

// parseAndroidPackages turns "package:com.x" lines into IDs.
func parseAndroidPackages(out string) []App {
	var apps []App
	for _, ln := range strings.Split(out, "\n") {
		ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
		if strings.HasPrefix(ln, "package:") {
			id := strings.TrimSpace(strings.TrimPrefix(ln, "package:"))
			if id != "" {
				apps = append(apps, App{ID: id, Source: "android"})
			}
		}
	}
	return apps
}

// buildSailfishListScript lists community/sideloaded native apps only
// (harbour-* / openrepos-*), so core OS packages can't be removed by accident.
func buildSailfishListScript() string {
	return `rpm -qa --qf '%{NAME}\t%{VERSION}-%{RELEASE}\n' | grep -E '^(harbour-|openrepos-)' | sort`
}

func parseSailfishPackages(out string) []App {
	var apps []App
	for _, ln := range strings.Split(out, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if ln == "" {
			continue
		}
		parts := strings.SplitN(ln, "\t", 2)
		a := App{ID: strings.TrimSpace(parts[0]), Source: "sailfish"}
		if len(parts) == 2 {
			a.Version = strings.TrimSpace(parts[1])
		}
		if a.ID != "" {
			apps = append(apps, a)
		}
	}
	return apps
}

// ListApps returns installed apps for the given source.
func (p *Phone) ListApps(source string) ([]App, error) {
	switch source {
	case "sailfish":
		out, err := p.Run(buildSailfishListScript())
		if err != nil && strings.TrimSpace(out) == "" {
			return nil, fmt.Errorf("could not list Sailfish packages: %v", err)
		}
		return parseSailfishPackages(out), nil
	default: // android
		out, err := p.RunRoot(buildAndroidListScript())
		if err != nil && !strings.Contains(out, "package:") {
			return nil, fmt.Errorf("could not list Android apps: %v", err)
		}
		return parseAndroidPackages(out), nil
	}
}

// buildAndroidUninstall removes one Android package.
func buildAndroidUninstall(pkg string) string {
	return attachPrefix + "\n$ATT " + pmBin + " uninstall " + shellQuote(pkg)
}

// buildSailfishUninstall removes one native package.
func buildSailfishUninstall(name string) string {
	return "pkcon remove -y " + shellQuote(name)
}

// buildAndroidBackupStage copies a package's APK(s) and OBB folder into a
// host-readable staging dir on the phone, then lists what it staged.
func buildAndroidBackupStage(pkg string) string {
	d := backupStageAndroid + "/" + pkg
	hostD := backupStageDir + "/" + pkg
	var b strings.Builder
	b.WriteString(attachPrefix + "\n")
	b.WriteString("$ATT rm -rf " + shellQuote(d) + " 2>/dev/null\n")
	b.WriteString("$ATT mkdir -p " + shellQuote(d) + "\n")
	b.WriteString("for p in $($ATT " + pmBin + " path " + shellQuote(pkg) + " | sed 's/^package://'); do $ATT cp \"$p\" " + shellQuote(d) + "/; done\n")
	b.WriteString("$ATT cp -r /sdcard/Android/obb/" + pkg + " " + shellQuote(d) + "/obb 2>/dev/null\n")
	b.WriteString("chgrp -R appsupport-media_rw " + shellQuote(backupStageDir) + " 2>/dev/null\n")
	b.WriteString("chmod -R 0775 " + shellQuote(backupStageDir) + " 2>/dev/null\n")
	b.WriteString("find " + shellQuote(hostD) + " -type f 2>/dev/null\n")
	return b.String()
}

// UninstallBatch removes the given packages. If doBackup is set, Android apps
// are pulled to localBackupDir first; a package whose backup fails is skipped.
func (p *Phone) UninstallBatch(apps []App, doBackup bool, localBackupDir string) (ok, fail int) {
	for _, a := range apps {
		p.logf("--- removing %s (%s) ---", a.ID, a.Source)
		if doBackup {
			if err := p.backup(a, localBackupDir); err != nil {
				p.logf("  backup FAILED: %v", err)
				p.logf("  skipping uninstall of %s to stay safe", a.ID)
				fail++
				continue
			}
		}
		var out string
		var err error
		if a.Source == "sailfish" {
			out, err = p.RunRoot(buildSailfishUninstall(a.ID))
		} else {
			out, err = p.RunRoot(buildAndroidUninstall(a.ID))
			if err == nil && !strings.Contains(out, "Success") && strings.TrimSpace(out) != "" {
				err = fmt.Errorf("%s", lastLine(out))
			}
		}
		p.logf("%s", indent(out))
		if err != nil {
			p.logf("  FAILED: %v", err)
			fail++
			continue
		}
		p.logf("  done - %s removed.", a.ID)
		ok++
	}
	return
}

func (p *Phone) backup(a App, localBackupDir string) error {
	if a.Source == "sailfish" {
		// No stored RPM to pull; record the name+version so it can be reinstalled.
		if err := os.MkdirAll(localBackupDir, 0o755); err != nil {
			return err
		}
		line := a.ID
		if a.Version != "" {
			line += "\t" + a.Version
		}
		f, err := os.OpenFile(filepath.Join(localBackupDir, "sailfish-removed.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = fmt.Fprintf(f, "%s\t%s\n", time.Now().Format("2006-01-02 15:04"), line)
		p.logf("  noted %s for reinstall (no RPM file to back up)", a.ID)
		return err
	}

	// Android: stage APK(s)+obb on the phone, then pull them to the PC.
	p.logf("  backing up %s ...", a.ID)
	out, err := p.RunRoot(buildAndroidBackupStage(a.ID))
	if err != nil {
		return err
	}
	var files []string
	for _, ln := range strings.Split(out, "\n") {
		ln = strings.TrimSpace(strings.TrimRight(ln, "\r"))
		if strings.HasPrefix(ln, backupStageDir+"/"+a.ID) {
			files = append(files, ln)
		}
	}
	if len(files) == 0 {
		return fmt.Errorf("found no APK files to back up (is it a system app?)")
	}
	dest := filepath.Join(localBackupDir, sanitize(a.ID))
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for _, rp := range files {
		rel := strings.TrimPrefix(rp, backupStageDir+"/"+a.ID+"/")
		local := filepath.Join(dest, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(local), 0o755)
		w, err := os.Create(local)
		if err != nil {
			return err
		}
		if err := p.Pull(rp, w); err != nil {
			w.Close()
			return err
		}
		w.Close()
		p.logf("    saved %s", rel)
	}
	// clean the phone-side staging copy
	p.RunRoot("rm -rf " + shellQuote(backupStageDir+"/"+a.ID))
	p.logf("  backup saved to %s", dest)
	return nil
}
