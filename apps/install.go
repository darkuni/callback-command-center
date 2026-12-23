package apps

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Remote paths on the phone.
const (
	stageDir    = "/home/defaultuser/android_storage/Download" // visible inside Android as /sdcard/Download
	androidView = "/sdcard/Download"                           // same files, Android side
	obbRoot     = "/home/defaultuser/android_storage/Android/obb"
)

// Kind of a dropped job.
type Kind int

const (
	KindUnknown Kind = iota
	KindAPK          // single Android app
	KindSplit        // split set: base + config apks (from .xapk or a folder)
	KindAPKOBB       // one app plus one or more expansion files
	KindRPM          // native Sailfish package
)

func (k Kind) String() string {
	switch k {
	case KindAPK:
		return "APK"
	case KindSplit:
		return "split APK set"
	case KindAPKOBB:
		return "APK + OBB"
	case KindRPM:
		return "Sailfish RPM"
	}
	return "unknown"
}

// dropped is one local file handed to the tool.
type dropped struct {
	name string // base name
	path string // local path
	size int64
}

// Job is one installable unit after grouping the dropped files.
type Job struct {
	Kind    Kind
	Package string    // Android package, when known
	APKs    []dropped // base first for a split set
	OBBs    []dropped
	RPM     dropped
	Label   string
}

// classify groups a batch of dropped files into installable jobs. A loose set
// of .apk + .obb is treated as one APK+OBB job; .xapk files each become their
// own job after expansion; .rpm files are standalone.
func classify(files []dropped, workdir string) ([]Job, []string, error) {
	var jobs []Job
	var notes []string
	var looseAPKs, looseOBBs []dropped

	for _, f := range files {
		switch strings.ToLower(filepath.Ext(f.name)) {
		case ".rpm":
			jobs = append(jobs, Job{Kind: KindRPM, RPM: f, Label: f.name})
		case ".xapk", ".apks", ".apkm":
			j, err := expandBundle(f, workdir)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", f.name, err)
			}
			jobs = append(jobs, j)
		case ".apk":
			looseAPKs = append(looseAPKs, f)
		case ".obb":
			looseOBBs = append(looseOBBs, f)
		default:
			notes = append(notes, "skipped "+f.name+" (not an .apk, .xapk, .obb or .rpm)")
		}
	}

	// Loose apk/obb files: pair them into APK+OBB or plain APK jobs.
	if len(looseAPKs) > 0 || len(looseOBBs) > 0 {
		pkgJobs := pairLoose(looseAPKs, looseOBBs, &notes)
		jobs = append(jobs, pkgJobs...)
	}
	return jobs, notes, nil
}

// pairLoose matches loose .obb files to a base .apk by package name. A single
// base apk takes all obbs whose name carries its package; leftovers attach to
// the only apk if there is just one.
func pairLoose(apks, obbs []dropped, notes *[]string) []Job {
	if len(apks) == 0 {
		if len(obbs) > 0 {
			*notes = append(*notes, "got .obb files but no .apk to go with them - drop the app's APK too")
		}
		return nil
	}

	// package per apk
	pkgOf := map[string]string{}
	for _, a := range apks {
		pkgOf[a.name] = apkPackage(a.path)
	}

	// Single apk: everything belongs to it.
	if len(apks) == 1 {
		j := Job{APKs: apks, Label: apks[0].name, Package: pkgOf[apks[0].name]}
		if len(obbs) > 0 {
			j.Kind = KindAPKOBB
			j.OBBs = obbs
			if j.Package == "" {
				j.Package = obbPackage(obbs[0].name)
			}
		} else {
			j.Kind = KindAPK
		}
		return []Job{j}
	}

	// Several apks: each is its own app; attach obbs by package in the name.
	var jobs []Job
	for _, a := range apks {
		j := Job{Kind: KindAPK, APKs: []dropped{a}, Label: a.name, Package: pkgOf[a.name]}
		for _, o := range obbs {
			if j.Package != "" && strings.Contains(o.name, j.Package) {
				j.Kind = KindAPKOBB
				j.OBBs = append(j.OBBs, o)
			}
		}
		jobs = append(jobs, j)
	}
	return jobs
}

// obbPackage pulls the package from a standard expansion filename such as
// main.871.com.example.game.obb -> com.example.game.
func obbPackage(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	parts := strings.Split(base, ".")
	// find "main" or "patch", then <version>, then the rest is the package
	for i, p := range parts {
		if (p == "main" || p == "patch") && i+2 < len(parts) {
			return strings.Join(parts[i+2:], ".")
		}
	}
	return ""
}

// xapkManifest is the subset of an .xapk manifest.json we read.
type xapkManifest struct {
	PackageName string `json:"package_name"`
	SplitApks   []struct {
		File string `json:"file"`
		ID   string `json:"id"`
	} `json:"split_apks"`
	Expansions []struct {
		File            string `json:"file"`
		InstallLocation string `json:"install_location"`
		InstallPath     string `json:"install_path"`
	} `json:"expansions"`
}

// expandBundle unpacks an .xapk/.apks/.apkm (all zips) into workdir and returns
// a job. Split sets become KindSplit; a single apk inside becomes KindAPK;
// bundled obb expansions make it KindAPKOBB.
func expandBundle(f dropped, workdir string) (Job, error) {
	dir := filepath.Join(workdir, sanitize(f.name)+".x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Job{}, err
	}
	zr, err := zip.OpenReader(f.path)
	if err != nil {
		return Job{}, fmt.Errorf("not a readable bundle: %w", err)
	}
	defer zr.Close()

	extracted := map[string]dropped{}
	var manifestBytes []byte
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		clean := filepath.Base(zf.Name)
		if clean == "manifest.json" {
			rc, _ := zf.Open()
			manifestBytes, _ = io.ReadAll(rc)
			rc.Close()
			continue
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if ext != ".apk" && ext != ".obb" {
			continue
		}
		out := filepath.Join(dir, clean)
		if err := extractOne(zf, out); err != nil {
			return Job{}, err
		}
		fi, _ := os.Stat(out)
		extracted[clean] = dropped{name: clean, path: out, size: fi.Size()}
	}

	j := Job{Label: f.name}
	var man xapkManifest
	if len(manifestBytes) > 0 {
		_ = json.Unmarshal(manifestBytes, &man)
		j.Package = man.PackageName
	}

	// Order the apks: base first (manifest order if present, else "base" then config_*).
	var apks []dropped
	if len(man.SplitApks) > 0 {
		for _, s := range man.SplitApks {
			if d, ok := extracted[filepath.Base(s.File)]; ok {
				apks = append(apks, d)
				delete(extracted, d.name)
			}
		}
	}
	// any apks not named in the manifest
	var rest []dropped
	for n, d := range extracted {
		if strings.HasSuffix(strings.ToLower(n), ".apk") {
			rest = append(rest, d)
		}
	}
	sort.Slice(rest, func(i, k int) bool { return splitRank(rest[i].name) < splitRank(rest[k].name) })
	apks = append(apks, rest...)

	var obbs []dropped
	for _, d := range extracted {
		if strings.HasSuffix(strings.ToLower(d.name), ".obb") {
			obbs = append(obbs, d)
		}
	}

	if len(apks) == 0 {
		return Job{}, fmt.Errorf("no APK inside the bundle")
	}
	j.APKs = apks
	j.OBBs = obbs
	if j.Package == "" {
		j.Package = apkPackage(apks[0].path)
	}
	switch {
	case len(apks) > 1:
		j.Kind = KindSplit
	case len(obbs) > 0:
		j.Kind = KindAPKOBB
	default:
		j.Kind = KindAPK
	}
	return j, nil
}

// splitRank keeps the base apk ahead of config splits when we have to guess.
func splitRank(name string) int {
	l := strings.ToLower(name)
	switch {
	case strings.Contains(l, "base"):
		return 0
	case !strings.Contains(l, "config") && !strings.Contains(l, "split"):
		return 1
	default:
		return 2
	}
}

func extractOne(zf *zip.File, out string) error {
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	w, err := os.Create(out)
	if err != nil {
		return err
	}
	defer w.Close()
	_, err = io.Copy(w, rc)
	return err
}

func sanitize(s string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", " ", "_", "'", "", "\"", "")
	return r.Replace(s)
}
