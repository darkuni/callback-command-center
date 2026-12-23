package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The container-attach prefix: newer Sailfish has appsupport-attach, older has
// lxc-attach into the aliendalvik container. Resolve at run time on the phone.
const attachPrefix = `if command -v appsupport-attach >/dev/null 2>&1; then ATT="appsupport-attach"; else ATT="lxc-attach -n aliendalvik --"; fi`

// pm is always addressed by full path - PATH is minimal inside the container.
const pmBin = "/system/bin/pm"

// buildApkInstall returns the root command that installs a single APK already
// staged at remotePath, via Sailfish's apkd-install. Root sidesteps the
// session-bus privilege check hit over SSH.
func buildApkInstall(remotePath string) string {
	return "apkd-install " + shellQuote(remotePath)
}

// buildRpmInstall returns the root command to install a native Sailfish RPM.
func buildRpmInstall(remotePath string) string {
	return "pkcon install-local -y " + shellQuote(remotePath)
}

// buildSplitInstall returns a root script that installs a split APK set through
// a pm session inside the Android container. staged maps each split's base name
// to its on-phone path under stageDir; androidPaths are the same files as seen
// from inside Android (androidView). total is the summed byte size.
func buildSplitInstall(order []dropped, total int64) string {
	var b strings.Builder
	b.WriteString(attachPrefix + "\n")
	b.WriteString(fmt.Sprintf("S=$($ATT %s install-create -S %d 2>&1 | tr -dc '0-9')\n", pmBin, total))
	b.WriteString(`if [ -z "$S" ]; then echo "could not open an install session"; exit 1; fi` + "\n")
	b.WriteString(`echo "session $S"` + "\n")
	for i, a := range order {
		ap := androidView + "/" + a.name
		b.WriteString(fmt.Sprintf("$ATT %s install-write -S %d $S %d %s || { echo \"write failed: %s\"; exit 1; }\n",
			pmBin, a.size, i, shellQuote(ap), a.name))
	}
	b.WriteString(fmt.Sprintf("$ATT %s install-commit $S\n", pmBin))
	return b.String()
}

// buildObbPlace returns a root script that moves staged obb files into the
// app's expansion folder and fixes ownership so Android can read them.
func buildObbPlace(pkg string, obbs []dropped) string {
	dir := obbRoot + "/" + pkg
	var b strings.Builder
	b.WriteString("mkdir -p " + shellQuote(dir) + "\n")
	for _, o := range obbs {
		src := stageDir + "/" + o.name
		dst := dir + "/" + o.name
		b.WriteString("cp -f " + shellQuote(src) + " " + shellQuote(dst) + "\n")
	}
	b.WriteString("chgrp -R appsupport-media_rw " + shellQuote(dir) + " 2>/dev/null\n")
	b.WriteString("chmod -R 0775 " + shellQuote(dir) + " 2>/dev/null\n")
	b.WriteString(`echo "placed obb for ` + pkg + `"` + "\n")
	return b.String()
}

// Install carries out one job against the phone, logging as it goes.
func (p *Phone) Install(j Job) error {
	switch j.Kind {
	case KindRPM:
		return p.installRPM(j)
	case KindAPK:
		return p.installAPK(j)
	case KindAPKOBB:
		return p.installAPKOBB(j)
	case KindSplit:
		return p.installSplit(j)
	}
	return fmt.Errorf("don't know how to install %s", j.Label)
}

func (p *Phone) installRPM(j Job) error {
	p.logf("Installing Sailfish package %s ...", j.RPM.name)
	remote := stageDir + "/" + j.RPM.name
	if err := p.pushFile(j.RPM, remote); err != nil {
		return err
	}
	out, err := p.RunRoot(buildRpmInstall(remote))
	p.logf("%s", indent(out))
	if err != nil {
		return err
	}
	p.logf("Done - %s installed.", j.RPM.name)
	return nil
}

func (p *Phone) installAPK(j Job) error {
	a := j.APKs[0]
	p.logf("Installing %s ...", a.name)
	remote := stageDir + "/" + a.name
	if err := p.pushFile(a, remote); err != nil {
		return err
	}
	out, err := p.RunRoot(buildApkInstall(remote))
	p.logf("%s", indent(out))
	if err != nil {
		return err
	}
	p.logf("Done - %s installed.", a.name)
	return nil
}

func (p *Phone) installAPKOBB(j Job) error {
	if err := p.installAPK(Job{Kind: KindAPK, APKs: j.APKs[:1], Label: j.Label}); err != nil {
		return err
	}
	if j.Package == "" {
		return fmt.Errorf("installed the app, but couldn't work out its package name to place the OBB - rename the obb to the standard main.<version>.<package>.obb and re-drop it")
	}
	for _, o := range j.OBBs {
		p.logf("Staging expansion %s ...", o.name)
		if err := p.pushFile(o, stageDir+"/"+o.name); err != nil {
			return err
		}
	}
	out, err := p.RunRoot(buildObbPlace(j.Package, j.OBBs))
	p.logf("%s", indent(out))
	if err != nil {
		return err
	}
	p.logf("Done - %s installed with its expansion file(s).", j.Package)
	return nil
}

func (p *Phone) installSplit(j Job) error {
	p.logf("Installing split app %s (%d parts) ...", pkgOr(j, j.Label), len(j.APKs))
	var total int64
	for _, a := range j.APKs {
		p.logf("Staging %s ...", a.name)
		if err := p.pushFile(a, stageDir+"/"+a.name); err != nil {
			return err
		}
		total += a.size
	}
	out, err := p.RunRoot(buildSplitInstall(j.APKs, total))
	p.logf("%s", indent(out))
	if err != nil {
		return err
	}
	if len(j.OBBs) > 0 {
		if j.Package == "" {
			return fmt.Errorf("installed the split app but couldn't find its package name for the OBB")
		}
		for _, o := range j.OBBs {
			if err := p.pushFile(o, stageDir+"/"+o.name); err != nil {
				return err
			}
		}
		if out, err := p.RunRoot(buildObbPlace(j.Package, j.OBBs)); err != nil {
			p.logf("%s", indent(out))
			return err
		}
	}
	p.logf("Done - %s installed.", pkgOr(j, j.Label))
	return nil
}

func (p *Phone) pushFile(d dropped, remote string) error {
	f, err := os.Open(d.path)
	if err != nil {
		return err
	}
	defer f.Close()
	return p.Push(f, d.size, remote, d.name)
}

func pkgOr(j Job, fallback string) string {
	if j.Package != "" {
		return j.Package
	}
	return fallback
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n ")
	if s == "" {
		return "  (no output)"
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "  " + strings.TrimRight(l, "\r")
	}
	return strings.Join(lines, "\n")
}

var _ = filepath.Base
