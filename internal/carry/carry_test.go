package carry

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var ctx = context.Background()

func sh(_ context.Context, stdin, script string, args ...string) (string, error) {
	var out, errs bytes.Buffer
	c := exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(stdin), &out, &errs
	if c.Run() != nil {
		return "", errors.New(errs.String())
	}
	return out.String(), nil
}

func do(t *testing.T, dir, script string) string {
	t.Helper()
	out, err := sh(ctx, "", `set -e; cd "$1"; `+script, dir)
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
	return strings.TrimSpace(out)
}

func gitHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	conf := "[user]\nname = A\nemail = a@example.com\n[init]\ndefaultBranch = main\n[advice]\ndetachedHead = false\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// repos makes a remote, and a local clone on branch feature with one unpushed
// commit and changes of every kind that are not committed.
func repos(t *testing.T) (origin, local string) {
	t.Helper()
	gitHome(t)
	root, _ := filepath.EvalSymlinks(t.TempDir())
	origin, local = filepath.Join(root, "origin.git"), filepath.Join(root, "my app")
	do(t, root, `git init -q --bare origin.git
git init -q seed; cd seed
echo one >kept; echo gone >deleted; echo x >edited; echo m >staged; printf 'ignored/\n.env\n' >.gitignore; mkdir -p sub/deep; echo s >sub/deep/f
git add .; git commit -qm one; git push -q ../origin.git main
cd ..; git clone -q origin.git "my app"; cd "my app"
git switch -qc feature; echo two >committed; git add .; git commit -qm two
rm deleted; echo changed >edited; echo staged >staged; git add staged
printf '\000\377bin' >binary; echo 'ü' >'ünicode "x"'; echo n >'new file'; chmod +x 'new file'; ln -s kept link
mkdir ignored; echo i >ignored/f; echo SECRET=1 >.env
git init -q nested; echo r >nested/r`)
	return origin, local
}

// state is everything about a repository that packing must not touch.
func state(t *testing.T, dir string) string {
	return do(t, dir, `git for-each-ref; git symbolic-ref HEAD; git status --porcelain --ignored; git ls-files -s; git count-objects -v; ls -A .git`)
}

func TestRoundTrip(t *testing.T) {
	origin, local := repos(t)
	before := state(t, local)
	w, err := Pack(ctx, sh, local+"/sub", "")
	if err != nil {
		t.Fatal(err)
	}
	if after := state(t, local); after != before {
		t.Errorf("packing changed the repository:\n%s\n--- was\n%s", after, before)
	}
	if w.Head != do(t, local, "git rev-parse HEAD") || w.Base != "main" || w.Dir != "sub" {
		t.Errorf("%+v", w)
	}

	cloud := filepath.Join(filepath.Dir(origin), "cloud")
	do(t, filepath.Dir(origin), "git clone -q origin.git cloud; cd cloud; git switch -qc cot/x-1")
	from := ""
	for range 2 { // again after an interruption
		if from, err = Unpack(ctx, sh, cloud, "cot/x-1", "main", w.Bundle); err != nil {
			t.Fatal(err)
		}
	}
	if from != do(t, origin, "git rev-parse main") {
		t.Errorf("begins at %s", from)
	}
	if got := do(t, cloud, "git log --format=%s; git branch --show-current"); got != "two\none\ncot/x-1" {
		t.Errorf("history: %s", got)
	}
	want := do(t, local, "git status --porcelain --untracked-files=all | grep -v nested | cut -c4- | sort")
	if got := do(t, cloud, "git status --porcelain --untracked-files=all | cut -c4- | sort"); got != want {
		t.Errorf("uncommitted:\n%s\n--- want\n%s", got, want)
	}
	for _, f := range []string{"binary", "edited", "staged", "new file", `ünicode "x"`} {
		a, _ := os.ReadFile(filepath.Join(local, f))
		if b, err := os.ReadFile(filepath.Join(cloud, f)); err != nil || !bytes.Equal(a, b) {
			t.Errorf("%s: %q %v", f, b, err)
		}
	}
	if st, err := os.Stat(cloud + "/new file"); err != nil || st.Mode()&0o100 == 0 {
		t.Error("the new file is not executable")
	}
	if l, _ := os.Readlink(cloud + "/link"); l != "kept" {
		t.Errorf("link to %q", l)
	}
	for _, f := range []string{".env", "ignored", "nested", "deleted"} {
		if _, err := os.Lstat(filepath.Join(cloud, f)); err == nil {
			t.Errorf("%s is in the cloud", f)
		}
	}

	// The cloud commits, and leaves something uncommitted.
	do(t, cloud, `git add -A; git commit -qm three; echo later >>kept; git rm -q --cached edited; rm edited; echo c >cloud-new`)
	back, err := Pack(ctx, sh, cloud, w.Head)
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(filepath.Dir(local), "wt", "x-1")
	r, err := Return(ctx, sh, local, *w, "cot/x-1", wt, back.Bundle)
	if err != nil || r != (Returned{}) {
		t.Fatalf("an unchanged folder: %+v %v", r, err)
	}
	if got := do(t, local, "git log --format=%s; git branch --show-current; cat kept cloud-new .env ignored/f nested/r; ls"); !strings.HasPrefix(got, "three\ntwo\none\nfeature\none\nlater\nc\nSECRET=1\ni\nr\n") || strings.Contains(got, "edited") {
		t.Errorf("after the return:\n%s", got)
	}
	if got := do(t, local, "git status --porcelain"); got != "D edited\n M kept\n?? cloud-new\n?? nested/" {
		t.Errorf("uncommitted after the return:\n%s", got)
	}
}

// back packs local, lets change happen in the cloud, and packs that.
func back(t *testing.T, origin, local, change string) (*Work, *Work) {
	t.Helper()
	w, err := Pack(ctx, sh, local, "")
	if err != nil {
		t.Fatal(err)
	}
	cloud := filepath.Join(filepath.Dir(origin), "cloud")
	do(t, filepath.Dir(origin), "git clone -q origin.git cloud")
	if _, err := Unpack(ctx, sh, cloud, "cot/x-1", "main", w.Bundle); err != nil {
		t.Fatal(err)
	}
	do(t, cloud, change)
	b, err := Pack(ctx, sh, cloud, w.Head)
	if err != nil {
		t.Fatal(err)
	}
	return w, b
}

func TestReturnOverwritesNothing(t *testing.T) {
	for name, c := range map[string]struct{ before, cloud, meanwhile string }{
		"an edited file":           {cloud: "echo cloud >kept", meanwhile: "echo mine >kept"},
		"a new file":               {cloud: "echo cloud >kept", meanwhile: "echo mine >mine"},
		"a new commit":             {cloud: "echo cloud >kept", meanwhile: "git commit -qam mine"},
		"another branch":           {cloud: "git commit -qam c", meanwhile: "git switch -qc other; git commit -qam mine"},
		"an ignored file":          {cloud: "echo cloud >.env; git add -f .env; git commit -qm env"},
		"an ignored file's folder": {cloud: "rm -rf .env; mkdir .env; echo c >.env/f; git add -f .env; git commit -qm env"},
		"the default branch":       {before: "git stash -qu; git switch -q main; echo e >edited", cloud: "git commit -qam c"},
		"no branch":                {before: "git switch -q --detach", cloud: "git commit -qam c"},
		"rewritten history":        {cloud: "git commit -q --amend -m rewritten"},
	} {
		t.Run(name, func(t *testing.T) {
			origin, local := repos(t)
			if c.before != "" {
				do(t, local, c.before)
			}
			w, b := back(t, origin, local, c.cloud)
			if c.meanwhile != "" {
				do(t, local, c.meanwhile)
			}
			files := func() string {
				return do(t, local, `git symbolic-ref HEAD || true; git rev-parse HEAD; git status --porcelain --ignored; cat .env kept edited; ls -A`)
			}
			before := files()
			wt := filepath.Join(filepath.Dir(local), "wt", "x-1")
			r, err := Return(ctx, sh, local, *w, "cot/x-1", wt, b.Bundle)
			if err != nil {
				t.Fatal(err)
			}
			if after := files(); after != before {
				t.Errorf("the folder changed:\n%s\n--- was\n%s", after, before)
			}
			if r.Worktree != wt || r.Branch != "cot/x-1" {
				t.Fatalf("%+v", r)
			}
			cloud := filepath.Join(filepath.Dir(origin), "cloud")
			look := "git rev-parse HEAD; git status --porcelain; cat kept edited; git branch --show-current"
			if got, want := do(t, wt, look), do(t, cloud, look); got != want {
				t.Errorf("the working copy:\n%s\n--- want\n%s", got, want)
			}
		})
	}
}

func TestReturnUncommittedToDefaultBranch(t *testing.T) {
	origin, local := repos(t)
	do(t, local, "git stash -qu; git switch -q main; echo e >edited")
	w, b := back(t, origin, local, "echo cloud >>edited")
	r, err := Return(ctx, sh, local, *w, "cot/x-1", local+"-wt", b.Bundle)
	if err != nil || r.Worktree != "" || do(t, local, "cat edited") != "e\ncloud" {
		t.Errorf("%+v %v", r, err)
	}
}

func TestPackAsksTheRemote(t *testing.T) {
	origin, local := repos(t)
	// A branch that is gone from the remote does not count as pushed.
	do(t, local, `git push -q origin feature; git --git-dir="`+origin+`" update-ref -d refs/heads/feature`)
	back(t, origin, local, "true")

	// The remote moved on: the clone has more than this folder knows of.
	do(t, filepath.Dir(origin), `rm -rf cloud; cd seed; echo n >n; git add n; git commit -qm n; git push -q ../origin.git main`)
	back(t, origin, local, "true")

	do(t, local, "git remote set-url origin /nowhere")
	if _, err := Pack(ctx, sh, local, ""); err == nil {
		t.Error("packed without knowing what the remote has")
	}
}

func TestUnpackMissingCommits(t *testing.T) {
	origin, local := repos(t)
	w, err := Pack(ctx, sh, local, do(t, local, "git rev-parse HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	do(t, filepath.Dir(origin), "git clone -q origin.git cloud")
	if _, err := Unpack(ctx, sh, filepath.Dir(origin)+"/cloud", "cot/x", "main", w.Bundle); err == nil || !strings.Contains(err.Error(), "git fetch") {
		t.Errorf("%v", err)
	}
	if _, err := Unpack(ctx, sh, filepath.Dir(origin)+"/cloud", "cot/x", "main", []byte("junk")); err == nil {
		t.Error("took junk")
	}
}

func TestLook(t *testing.T) {
	_, local := repos(t)
	s, err := Look(ctx, sh, local+"/sub")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(s.Ignored)
	if s.Branch != "feature" || s.Commits != 1 || !strings.HasSuffix(s.Remote, "origin.git") ||
		!slices.Equal(s.Changed, []string{"deleted", "edited", "staged"}) || len(s.Untracked) != 4 ||
		!slices.Equal(s.Ignored, []string{".env", "ignored/"}) || !slices.Equal(s.Nested, []string{"nested"}) {
		t.Errorf("%+v", s)
	}
}

func TestWorktree(t *testing.T) {
	_, local := repos(t)
	before := do(t, local, "git status --porcelain; git branch --show-current")
	for i, want := range []string{"cot/a", "cot/a-2"} {
		r, err := Worktree(ctx, sh, local+"/sub", "cot/a", local+"-a")
		if err != nil {
			t.Fatal(err)
		}
		if r.Branch != want || !strings.HasSuffix(r.Worktree, "/sub") || do(t, r.Worktree, "git branch --show-current; cat deep/f") != want+"\ns" {
			t.Errorf("%d: %+v", i, r)
		}
	}
	if after := do(t, local, "git status --porcelain; git branch --show-current"); after != before {
		t.Errorf("the folder changed: %s", after)
	}
	do(t, filepath.Dir(local), "git init -q empty")
	if _, err := Worktree(ctx, sh, filepath.Dir(local)+"/empty", "cot/a", local+"-e"); err == nil || !strings.Contains(err.Error(), "no commit") {
		t.Errorf("an empty repository: %v", err)
	}
}
