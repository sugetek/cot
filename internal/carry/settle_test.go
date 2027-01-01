package carry

import (
	"slices"
	"strings"
	"testing"
)

// cloud makes what a session on a server has: a clone on branch cot/x with a
// commit and uncommitted work. The checkout next to it is clean, on main.
func cloud(t *testing.T) (sandbox, checkout string) {
	origin, _ := repos(t)
	root := strings.TrimSuffix(origin, "/origin.git")
	do(t, root, `git clone -q origin.git sandbox; git clone -q origin.git "check out"
cd sandbox; git switch -qc cot/x; echo c >committed; git rm -q deleted; git add .; git commit -qm cloud
echo more >>edited; echo new >'new file'; rm staged; mkdir staged; echo d >staged/deep`)
	return root + "/sandbox", root + "/check out"
}

func arrive(t *testing.T, sandbox, checkout string) (*Arrival, error) {
	t.Helper()
	c, err := Inspect(ctx, sh, checkout, Work{})
	if err != nil {
		t.Fatal(err)
	}
	w, err := Pack(ctx, sh, sandbox, strings.Join(c.Have, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	return Receive(ctx, sh, c, "cot/x", w.Bundle)
}

func TestSettle(t *testing.T) {
	sandbox, checkout := cloud(t)
	do(t, checkout, `echo SECRET >.env; mkdir -p sub/ignored; echo i >sub/ignored/f; git init -q nested`)
	before := state(t, checkout)
	a, err := arrive(t, sandbox, checkout+"/sub")
	if err != nil {
		t.Fatal(err)
	}
	const files = `git for-each-ref; git symbolic-ref HEAD; git status --porcelain --ignored; git ls-files -s`
	refs := do(t, checkout, files)
	if !strings.HasPrefix(before, refs) {
		t.Errorf("receiving changed the checkout:\n%s", refs)
	}
	if err := Settle(ctx, sh, a); err != nil {
		t.Fatal(err)
	}
	const look = `git log --format=%s; git branch --show-current; git status --porcelain -uall; cat committed edited 'new file' staged/deep`
	if want, got := do(t, sandbox, look), do(t, checkout, look); got != strings.Replace(want, "?? \"new", "?? nested/\n?? \"new", 1) {
		t.Errorf("want\n%s\ngot\n%s", want, got)
	}
	if got := do(t, checkout, `cat .env; git rev-parse main origin/main | uniq | wc -l; stat -c %a edited 2>/dev/null || stat -f %Lp edited`); got != "SECRET\n1\n644" {
		t.Errorf("the rest of the checkout: %s", got)
	}

	// As if it never happened.
	if err := Unsettle(ctx, sh, a); err != nil {
		t.Fatal(err)
	}
	if got := do(t, checkout, files); got != refs {
		t.Errorf("after undoing:\n%s\nbefore:\n%s", got, refs)
	}
}

func TestSettleBranches(t *testing.T) {
	sandbox, checkout := cloud(t)
	settle := func(script, want string) {
		t.Helper()
		do(t, checkout, script)
		a, err := arrive(t, sandbox, checkout)
		if err == nil {
			err = Settle(ctx, sh, a)
		}
		if err != nil {
			t.Fatalf("%s: %v", script, err)
		}
		if got := do(t, checkout, "git branch --show-current; cat committed"); got != want+"\nc" {
			t.Errorf("%s: on %s", script, got)
		}
		if err := Unsettle(ctx, sh, a); err != nil {
			t.Fatal(err)
		}
	}
	settle(`git switch -q --detach`, "cot/x")
	settle(`git switch -q -c cot/x`, "cot/x")               // on it, and behind
	settle(`git switch -q main`, "cot/x")                   // elsewhere, and behind
	settle(`git worktree add -q ../other cot/x`, "cot/x-2") // another working copy has it
	settle(`git worktree remove ../other; git switch -q cot/x; echo mine >mine; git add .; git commit -qm mine; git switch -q main`, "cot/x-2")
	if got := do(t, checkout, "git log -1 --format=%s cot/x; git branch --list 'cot/*' | wc -l"); got != "mine\n1" {
		t.Errorf("the user's own branch: %s", got)
	}
}

func TestInspect(t *testing.T) {
	_, checkout := cloud(t)
	see := func(script string) *Checkout {
		t.Helper()
		do(t, checkout, script)
		c, err := Inspect(ctx, sh, checkout, Work{})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := see(`echo x >.env; git init -q nested; git init -q 'nested too'`)
	if c.Top != checkout || c.Branch != "main" || len(c.Changed) != 0 || c.Busy != "" || c.Loose || !slices.Contains(c.Have, c.Head) {
		t.Errorf("clean: %+v", c)
	}
	// Staged and then undone in the file: a diff against HEAD shows nothing.
	c = see(`echo y >edited; git add edited; echo one >.x; git show HEAD:edited >edited; mkdir -p new; echo y >new/f`)
	if !slices.Equal(c.Changed, []string{"edited", ".x", "new/f"}) {
		t.Errorf("changed: %q", c.Changed)
	}
	if c = see(`git reset -q --hard; rm -rf .x new nested*; git switch -q --detach; git commit -q --allow-empty -m loose`); !c.Loose {
		t.Error("commits on no branch are not noticed")
	}
	if c = see(`git switch -q main; git switch -qc a; echo a >edited; git commit -qam a; git switch -q main; echo b >edited; git commit -qam b; git merge a >/dev/null || true; git add .`); c.Busy != "a merge" {
		t.Errorf("busy: %q", c.Busy)
	}
}

func TestSettleOverwritesNothing(t *testing.T) {
	sandbox, checkout := cloud(t)
	do(t, sandbox, `git add -f . ; echo theirs >.env; git add -f .env; git commit -qm env`)
	do(t, checkout, `echo SECRET >.env`)
	if _, err := arrive(t, sandbox, checkout); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Errorf("an ignored file in the way: %v", err)
	}
	do(t, checkout, `rm .env`)
	a, err := arrive(t, sandbox, checkout)
	if err != nil {
		t.Fatal(err)
	}
	do(t, checkout, `echo just now >edited`)
	const files = "git for-each-ref; git symbolic-ref HEAD; git status --porcelain --ignored; git ls-files -s; cat edited"
	before := do(t, checkout, files)
	if err := Settle(ctx, sh, a); err == nil || !strings.Contains(err.Error(), "meanwhile") {
		t.Errorf("edited meanwhile: %v", err)
	}
	if got := do(t, checkout, files); got != before {
		t.Errorf("a refusal changed the checkout:\n%s", got)
	}
}
