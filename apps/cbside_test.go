package apps

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeAXML builds a minimal binary AndroidManifest.xml whose <manifest> element
// carries package=pkg. Enough for apkPackage to parse.
func makeAXML(pkg string) []byte {
	strs := []string{"manifest", "package", pkg}

	// UTF-8 string pool data
	var data bytes.Buffer
	offs := make([]uint32, len(strs))
	for i, s := range strs {
		offs[i] = uint32(data.Len())
		data.WriteByte(byte(len(s))) // char count (short strings)
		data.WriteByte(byte(len(s))) // byte count
		data.WriteString(s)
		data.WriteByte(0)
	}
	for data.Len()%4 != 0 {
		data.WriteByte(0)
	}
	stringsStart := 28 + 4*len(strs)
	poolSize := stringsStart + data.Len()

	var pool bytes.Buffer
	w16 := func(b *bytes.Buffer, v uint16) { binary.Write(b, binary.LittleEndian, v) }
	w32 := func(b *bytes.Buffer, v uint32) { binary.Write(b, binary.LittleEndian, v) }
	w16(&pool, 0x0001)
	w16(&pool, 28)
	w32(&pool, uint32(poolSize))
	w32(&pool, uint32(len(strs)))
	w32(&pool, 0)
	w32(&pool, 0x100) // UTF-8
	w32(&pool, uint32(stringsStart))
	w32(&pool, 0)
	for _, o := range offs {
		w32(&pool, o)
	}
	pool.Write(data.Bytes())

	// start element <manifest package="pkg">
	var el bytes.Buffer
	w16(&el, 0x0102)
	w16(&el, 16)
	w32(&el, 56) // size
	w32(&el, 1)  // line
	w32(&el, 0xffffffff)
	w32(&el, 0xffffffff) // ns
	w32(&el, 0)          // name -> "manifest"
	w16(&el, 20)         // attributeStart
	w16(&el, 20)         // attributeSize
	w16(&el, 1)          // attributeCount
	w16(&el, 0)          // idIndex
	w16(&el, 0)          // classIndex
	w16(&el, 0)          // styleIndex
	// attribute package="pkg"
	w32(&el, 0xffffffff) // ns
	w32(&el, 1)          // name -> "package"
	w32(&el, 2)          // rawValue -> pkg
	w16(&el, 8)          // typed size
	el.WriteByte(0)      // res0
	el.WriteByte(3)      // dataType STRING
	w32(&el, 2)          // data -> pkg

	var out bytes.Buffer
	w16(&out, 0x0003)
	w16(&out, 8)
	w32(&out, uint32(8+pool.Len()+el.Len()))
	out.Write(pool.Bytes())
	out.Write(el.Bytes())
	return out.Bytes()
}

func TestAXMLPackage(t *testing.T) {
	b := makeAXML("com.monroeworld.test")
	got, err := axmlPackage(b)
	if err != nil || got != "com.monroeworld.test" {
		t.Fatalf("axmlPackage = %q, %v; want com.monroeworld.test", got, err)
	}
}

// writeAPK writes a fake .apk (zip with an AndroidManifest.xml) and returns path+size.
func writeAPK(t *testing.T, dir, name, pkg string) dropped {
	t.Helper()
	p := filepath.Join(dir, name)
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("AndroidManifest.xml")
	w.Write(makeAXML(pkg))
	w2, _ := zw.Create("classes.dex")
	w2.Write([]byte("not real dex"))
	zw.Close()
	f.Close()
	fi, _ := os.Stat(p)
	return dropped{name: name, path: p, size: fi.Size()}
}

func TestApkPackageFromZip(t *testing.T) {
	dir := t.TempDir()
	a := writeAPK(t, dir, "app.apk", "com.foo.bar")
	if got := apkPackage(a.path); got != "com.foo.bar" {
		t.Fatalf("apkPackage = %q; want com.foo.bar", got)
	}
}

func TestClassifyLooseApkObb(t *testing.T) {
	dir := t.TempDir()
	apk := writeAPK(t, dir, "game.apk", "com.studio.game")
	obbPath := filepath.Join(dir, "main.871.com.studio.game.obb")
	os.WriteFile(obbPath, bytes.Repeat([]byte("x"), 2048), 0o644)
	obb := dropped{name: "main.871.com.studio.game.obb", path: obbPath, size: 2048}

	jobs, _, err := classify([]dropped{apk, obb}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Kind != KindAPKOBB {
		t.Fatalf("want 1 APK+OBB job, got %+v", jobs)
	}
	if jobs[0].Package != "com.studio.game" {
		t.Fatalf("package = %q", jobs[0].Package)
	}
	if len(jobs[0].OBBs) != 1 {
		t.Fatalf("obb not attached")
	}
}

func TestObbPackageFromName(t *testing.T) {
	if got := obbPackage("patch.5.com.a.b.obb"); got != "com.a.b" {
		t.Fatalf("obbPackage = %q", got)
	}
}

func TestClassifyRPM(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "lynx-2.9.3.aarch64.rpm")
	os.WriteFile(p, []byte("rpm"), 0o644)
	jobs, _, err := classify([]dropped{{name: "lynx-2.9.3.aarch64.rpm", path: p, size: 3}}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Kind != KindRPM {
		t.Fatalf("want 1 RPM job, got %+v", jobs)
	}
}

func TestClassifyXapkSplit(t *testing.T) {
	dir := t.TempDir()
	xp := filepath.Join(dir, "cool.xapk")
	f, _ := os.Create(xp)
	zw := zip.NewWriter(f)
	// base apk with a real manifest
	bw, _ := zw.Create("cool.apk")
	bw.Write(mustAPKBytes("com.cool.app"))
	cw, _ := zw.Create("config.arm64_v8a.apk")
	cw.Write([]byte("split config payload"))
	mj, _ := zw.Create("manifest.json")
	man := xapkManifest{PackageName: "com.cool.app"}
	man.SplitApks = []struct {
		File string `json:"file"`
		ID   string `json:"id"`
	}{{File: "cool.apk", ID: "base"}, {File: "config.arm64_v8a.apk", ID: "config.arm64_v8a"}}
	b, _ := json.Marshal(man)
	mj.Write(b)
	zw.Close()
	f.Close()
	fi, _ := os.Stat(xp)

	jobs, _, err := classify([]dropped{{name: "cool.xapk", path: xp, size: fi.Size()}}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Kind != KindSplit {
		t.Fatalf("want split job, got %+v", jobs)
	}
	if jobs[0].Package != "com.cool.app" {
		t.Fatalf("package = %q", jobs[0].Package)
	}
	if len(jobs[0].APKs) != 2 || jobs[0].APKs[0].name != "cool.apk" {
		t.Fatalf("base apk should be first: %+v", jobs[0].APKs)
	}
}

func mustAPKBytes(pkg string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("AndroidManifest.xml")
	w.Write(makeAXML(pkg))
	zw.Close()
	return buf.Bytes()
}

func TestBuildSplitInstall(t *testing.T) {
	order := []dropped{{name: "base.apk", size: 100}, {name: "config.apk", size: 50}}
	s := buildSplitInstall(order, 150)
	for _, want := range []string{"install-create -S 150", "install-write -S 100", "install-write -S 50",
		androidView + "/base.apk", "install-commit", "aliendalvik"} {
		if !strings.Contains(s, want) {
			t.Fatalf("split script missing %q:\n%s", want, s)
		}
	}
}

func TestBuildObbPlace(t *testing.T) {
	s := buildObbPlace("com.x.y", []dropped{{name: "main.1.com.x.y.obb"}})
	for _, want := range []string{obbRoot + "/com.x.y", "chgrp -R appsupport-media_rw", "chmod -R 0775", "main.1.com.x.y.obb"} {
		if !strings.Contains(s, want) {
			t.Fatalf("obb script missing %q:\n%s", want, s)
		}
	}
}

func TestBuildApkAndRpm(t *testing.T) {
	if got := buildApkInstall("/home/defaultuser/android_storage/Download/a.apk"); !strings.HasPrefix(got, "apkd-install ") {
		t.Fatalf("apk install = %q", got)
	}
	if got := buildRpmInstall("/x/y.rpm"); !strings.Contains(got, "pkcon install-local -y") {
		t.Fatalf("rpm install = %q", got)
	}
}

func TestParseAndroidPackages(t *testing.T) {
	out := "package:com.brave.browser\npackage:org.fdroid.fdroid\nrubbish line\n"
	apps := parseAndroidPackages(out)
	if len(apps) != 2 || apps[0].ID != "com.brave.browser" || apps[1].Source != "android" {
		t.Fatalf("got %+v", apps)
	}
}

func TestParseSailfishPackages(t *testing.T) {
	out := "harbour-duofm\t0.5.0-1\nopenrepos-lynx\t2.9.3\n\n"
	apps := parseSailfishPackages(out)
	if len(apps) != 2 || apps[0].ID != "harbour-duofm" || apps[0].Version != "0.5.0-1" || apps[1].ID != "openrepos-lynx" {
		t.Fatalf("got %+v", apps)
	}
}

func TestBuildUninstallCmds(t *testing.T) {
	if s := buildAndroidUninstall("com.x.y"); !strings.Contains(s, "pm uninstall 'com.x.y'") && !strings.Contains(s, "uninstall 'com.x.y'") {
		t.Fatalf("android uninstall = %q", s)
	}
	if s := buildSailfishUninstall("harbour-duofm"); !strings.Contains(s, "pkcon remove -y 'harbour-duofm'") {
		t.Fatalf("sailfish uninstall = %q", s)
	}
}

func TestBuildAndroidBackupStage(t *testing.T) {
	s := buildAndroidBackupStage("com.x.y")
	for _, w := range []string{"pm path 'com.x.y'", "/sdcard/Android/obb/com.x.y", "appsupport-media_rw", "find"} {
		if !strings.Contains(s, w) {
			t.Fatalf("backup stage missing %q:\n%s", w, s)
		}
	}
}

func TestBuildListScripts(t *testing.T) {
	if !strings.Contains(buildAndroidListScript(), "list packages -3") {
		t.Fatal("android list")
	}
	if !strings.Contains(buildSailfishListScript(), "harbour-") {
		t.Fatal("sailfish list")
	}
}
