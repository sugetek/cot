package carry

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
)

// Work that began in a sandbox can go on in a checkout that its user already
// has: on the work's own branch, and only if nothing in the checkout waits to
// be committed. Receive does all that can fail without touching the files, so
// that several checkouts change together or not at all; Settle then switches
// one, and Unsettle switches it back.

// Checkout is the state of a checkout that work may go to.
type Checkout struct {
	Top     string
	Branch  string   // "" if detached
	Head    string   // the commit that is checked out
	Changed []string // files with changes that are not committed, new ones included
	Busy    string   // what git is in the middle of, such as "a rebase"
	Loose   bool     // commits are checked out that are on no branch
	Have    []string // commits that the other side need not send
	// Sent is the tree of files that are not committed but went along when the
	// session was sent from here, so that they are part of its work; "" if
	// there are none. Changed is empty then.
	Sent string
}

// maxHave is how many commits a Checkout names.
const maxHave = 500

// clean defines changes, which lists what is not committed. Repositories
// inside this one are no changes of it.
const clean = `changes() {
  all=$(git -c core.quotePath=false status --porcelain -uall) || return 1
  printf '%s\n' "$all" | sed '/^$/d; /^?? .*\/"\{0,1\}$/d; s/^...//'
}
`

const inspectScript = `set -e
export GIT_OPTIONAL_LOCKS=0
cd "$(git -C "$1" rev-parse --show-toplevel)"
` + clean + `head=$(git rev-parse -q --verify 'HEAD^{commit}') || { echo "this repository has no commit yet; run git pull there first" >&2; exit 1; }
on=$(git symbolic-ref -q --short HEAD) || on=
printf 'top\t%s\nhead\t%s\nbranch\t%s\n' "$PWD" "$head" "$on"
at() { [ -e "$(git rev-parse --git-path "$1")" ]; }
if at rebase-merge || at rebase-apply; then printf 'busy\ta rebase\n'
elif at MERGE_HEAD; then printf 'busy\ta merge\n'
elif at CHERRY_PICK_HEAD; then printf 'busy\ta cherry-pick\n'
elif at REVERT_HEAD; then printf 'busy\ta revert\n'
elif at BISECT_LOG; then printf 'busy\ta bisect\n'; fi
if [ -z "$on" ] && [ "$(git rev-list --count "$head" --not --branches --tags --remotes)" != 0 ]; then printf 'loose\t1\n'; fi
files=$(changes)
[ -z "$files" ] || printf '%s\n' "$files" | sed -n "1,$2s/^/changed	/p"
printf 'have\t%s\n' "$head"
git for-each-ref --count="$3" --sort=-committerdate --format='have	%(objectname)' refs/remotes refs/heads`

const treeScript = snapshot + `printf '%s\t%s\n' "$head" "$tree"`

// Inspect reads the state of the checkout around dir. sent is what Pack said
// when the session was sent from a checkout here, if it was.
func Inspect(ctx context.Context, run Run, dir string, sent Work) (*Checkout, error) {
	out, err := run(ctx, "", inspectScript, dir, strconv.Itoa(maxNames), strconv.Itoa(maxHave))
	if err != nil {
		return nil, err
	}
	c := &Checkout{Changed: []string{}}
	for _, l := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(l, "\t")
		switch k {
		case "top":
			c.Top = v
		case "head":
			c.Head = v
		case "branch":
			c.Branch = v
		case "busy":
			c.Busy = v
		case "loose":
			c.Loose = true
		case "changed":
			c.Changed = append(c.Changed, v)
		case "have":
			c.Have = append(c.Have, v)
		}
	}
	if c.Top == "" || c.Head == "" {
		return nil, errOutput
	}
	if len(c.Changed) > 0 && sent.Tree != "" && c.Head == sent.Head {
		now, err := run(ctx, "", treeScript, c.Top)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(now) == sent.Head+"\t"+sent.Tree {
			c.Sent, c.Changed = sent.Tree, []string{}
		}
	}
	return c, nil
}

const originsScript = `for d in "$@"; do
  top=$(git -C "$d" rev-parse --show-toplevel 2>/dev/null) || continue
  printf '%s\t%s\n' "$top" "$(git -C "$d" config --get remote.origin.url)"
done`

// Origin is a checkout and the address of its remote named origin.
type Origin struct{ Top, Remote string }

// Origins returns the checkouts around dirs, in that order.
func Origins(ctx context.Context, run Run, dirs []string) ([]Origin, error) {
	out, err := run(ctx, "", originsScript, dirs...)
	if err != nil {
		return nil, err
	}
	var all []Origin
	for _, l := range strings.Split(out, "\n") {
		if top, remote, ok := strings.Cut(l, "\t"); ok {
			all = append(all, Origin{top, remote})
		}
	}
	return all, nil
}

// Arrival is work that a checkout has received and not checked out yet.
type Arrival struct {
	Top    string
	Work   string // the commit that holds the files
	New    string // the last real commit
	Branch string // where the work goes
	Old    string // that branch's commit before; "" if it is new
	On     string // the branch that was checked out; "" if detached
	Head   string // and its commit
	Base   string // the tree of the files before
}

// whole defines now, the tree of all files as they are, through an index of
// its own. Its objects go into the repository, where git later drops them.
const whole = `tmp=$(mktemp -d "${TMPDIR:-/tmp}/cot-work.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
index=$(git rev-parse --git-path index)
[ ! -f "$index" ] || cp -p "$index" "$tmp/index"
mine() { GIT_INDEX_FILE="$tmp/index" git "$@"; }
now() {
  # Repositories inside this one stay out.
  git -c core.quotePath=false ls-files --others --exclude-standard | sed -n 's#/$##p' >"$tmp/nested"
  set -- .
  while IFS= read -r n; do set -- "$@" ":(exclude,literal)$n"; done <"$tmp/nested"
  mine add -A -- "$@"
  mine write-tree
}
meanwhile() { echo "something changed in this folder meanwhile; try again" >&2; exit 1; }
`

// receiveScript adds the bundle on stdin to the objects of checkout $1, whose
// HEAD is $2 and whose files are the tree $4, or those of HEAD, and chooses the work's branch: $3, or another name if the user
// has something else there.
const receiveScript = `set -e
cd "$1"
head=$2 branch=$3
git check-ref-format --branch "$branch" >/dev/null 2>&1 || { echo "the session's branch has an invalid name" >&2; exit 1; }
` + whole + `base=${4:-$(git rev-parse "$head^{tree}")}
[ "$(now)" = "$base" ] || meanwhile
` + receive + taken + `if taken "$base"; then echo "the session has a new file where this checkout has one that Git ignores: $hit. Move it away first" >&2; exit 1; fi
on=$(git symbolic-ref -q --short HEAD) || on=
# A branch of that name is used if the work only adds to it, and if no other
# working copy has it checked out.
free() {
  old=$(git rev-parse -q --verify "refs/heads/$1^{commit}") || { old=; return 0; }
  git merge-base --is-ancestor "$old" "$new" || return 1
  [ "$1" = "$on" ] || ! git worktree list --porcelain | grep -qxF "branch refs/heads/$1"
}
n=1 name=$branch
until free "$branch"; do n=$((n + 1)); branch=$name-$n; done
printf 'ok\t%s\t%s\t%s\t%s\t%s\t%s\n' "$work" "$new" "$branch" "$old" "$on" "$base"`

// Receive brings a bundle into the repository of checkout c, for branch. The
// checkout itself does not change.
func Receive(ctx context.Context, run Run, c *Checkout, branch string, bundle []byte) (*Arrival, error) {
	out, err := run(ctx, base64.StdEncoding.EncodeToString(bundle), receiveScript, c.Top, c.Head, branch, c.Sent)
	if err != nil {
		return nil, err
	}
	f := strings.Split(strings.TrimSuffix(out, "\n"), "\t")
	if len(f) != 7 || f[0] != "ok" {
		return nil, errOutput
	}
	return &Arrival{Top: c.Top, Head: c.Head, Work: f[1], New: f[2], Branch: f[3], Old: f[4], On: f[5], Base: f[6]}, nil
}

// settleScript checks the work out in $1: work $2, commit $3, branch $4, from
// commit $5 on branch $6 with the files of tree $8. $7 is what branch $4 was
// before.
const settleScript = `set -e
cd "$1"
work=$2 new=$3 branch=$4 head=$5 on=$6 old=$7 base=$8
` + whole + `[ "$(git rev-parse HEAD)" = "$head" ] && [ "$(git symbolic-ref -q --short HEAD)" = "$on" ] && [ "$(now)" = "$base" ] || meanwhile
# Changes nothing if it would overwrite something.
mine read-tree -m -u "$base" "$work"
back() { mine read-tree -m -u "$work" "$base"; }
git update-ref -m "cot: work from the cloud" "refs/heads/$branch" "$new" "$old" || { back; exit 1; }
git symbolic-ref -m "cot: work from the cloud" HEAD "refs/heads/$branch" || { back; exit 1; }
git reset -q`

// Settle switches a checkout to the work it received. What was not committed
// in the sandbox is not committed here either.
func Settle(ctx context.Context, run Run, a *Arrival) error {
	old := a.Old
	if old == "" { // git's way to say that there must be none
		old = strings.Repeat("0", len(a.New))
	}
	_, err := run(ctx, "", settleScript, a.Top, a.Work, a.New, a.Branch, a.Head, a.On, old, a.Base)
	return err
}

const unsettleScript = `set -e
cd "$1"
work=$2 new=$3 branch=$4 head=$5 on=$6 old=$7 base=$8
` + whole + `[ "$(now)" = "$(git rev-parse "$work^{tree}")" ] || meanwhile
mine read-tree -m -u "$work" "$base"
if [ -n "$on" ]; then git symbolic-ref HEAD "refs/heads/$on"; else git update-ref --no-deref HEAD "$head"; fi
if [ -n "$old" ]; then git update-ref "refs/heads/$branch" "$old" "$new"; else git update-ref -d "refs/heads/$branch" "$new"; fi
git reset -q`

// Unsettle undoes Settle, right after it.
func Unsettle(ctx context.Context, run Run, a *Arrival) error {
	_, err := run(ctx, "", unsettleScript, a.Top, a.Work, a.New, a.Branch, a.Head, a.On, a.Old, a.Base)
	return err
}
