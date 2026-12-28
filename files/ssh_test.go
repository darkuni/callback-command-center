package files

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// TestSSH runs against a real SSH server with devel-su. It needs PHONE_ADDR,
// a user called defaultuser and the password "test".
func TestSSH(t *testing.T) {
	addr := os.Getenv("PHONE_ADDR")
	if addr == "" {
		t.Skip("set PHONE_ADDR to run this")
	}
	cl, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "defaultuser", Auth: []ssh.AuthMethod{ssh.Password("test")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx := context.Background()
	user := &Phone{Start: SSHStart(cl), Pass: "test"}
	root := &Phone{Start: SSHStart(cl), Pass: "test", Root: true}
	if err := root.TestRoot(ctx); err != nil {
		t.Fatal(err)
	}
	if err := (&Phone{Start: SSHStart(cl), Pass: "nope", Root: true}).TestRoot(ctx); err == nil || !strings.Contains(err.Error(), "refused root") {
		t.Error(err)
	}
	src := sample(t)
	for _, ph := range []*Phone{user, root} {
		base := "ccc-test-user"
		if ph.Root {
			base = "ccc-test-root"
		}
		root.Remove(ctx, "/home/defaultuser", base)
		if err := ph.Mkdir(ctx, "/home/defaultuser", base); err != nil {
			t.Fatal(err)
		}
		d, back := "/home/defaultuser/"+base, t.TempDir()
		at := time.Now()
		p := do(t, Request{Op: "copy", From: Local{}, FromDir: src, Names: names(src), To: ph, ToDir: d})
		if p.Failed != 0 {
			t.Fatalf("%+v", p)
		}
		same(t, base+" up", tree(src), tree(d))
		p = do(t, Request{Op: "copy", From: ph, FromDir: d, Names: names(src), To: Local{}, ToDir: back})
		if p.Failed != 0 {
			t.Fatalf("%+v", p)
		}
		same(t, base+" down", tree(src), tree(back))
		t.Log(base, time.Since(at))
		// What root makes in the user's folders belongs to the user.
		es, err := user.List(ctx, d)
		if err != nil || len(es) != 4 {
			t.Fatal(es, err)
		}
		for _, e := range es {
			if e.Owner != "defaultuser" {
				t.Errorf("%s belongs to %s", e.Name, e.Owner)
			}
		}
		if err := ph.Remove(ctx, "/home/defaultuser", base); err != nil {
			t.Error(err)
		}
	}

	// Canceling stops the phone's side too and leaves no pieces behind.
	big, home := t.TempDir(), "/home/defaultuser"
	os.WriteFile(big+"/ccc-big", make([]byte, 1<<30), 0o644)
	for _, ph := range []*Phone{user, root} {
		for _, r := range []Request{
			{From: Local{}, FromDir: big, To: ph, ToDir: home},
			{From: ph, FromDir: big, To: ph, ToDir: home},
			{From: ph, FromDir: big, To: Local{}, ToDir: t.TempDir()},
		} {
			os.Chmod(big, 0o755)
			os.Chmod(filepath.Dir(big), 0o755)
			r.Op, r.Names = "copy", []string{"ccc-big"}
			j := Start(r, nil)
			for j.Progress().AllBytes == 0 && j.Progress().Running {
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(60 * time.Millisecond)
			j.Cancel()
			<-j.Done
			time.Sleep(700 * time.Millisecond)
			p := j.Progress()
			es, _ := os.ReadDir(r.ToDir)
			for _, e := range es {
				if strings.Contains(e.Name(), "ccc-") {
					t.Errorf("root %v: %s was left in %s", ph.Root, e.Name(), r.ToDir)
				}
			}
			if !p.Canceled || p.Failed != 0 {
				t.Errorf("%+v", p)
			}
		}
	}
}
