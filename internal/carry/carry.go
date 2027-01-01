// Package carry moves unfinished Git work between a folder on someone's
// computer and a sandbox: the commits that are on no remote and the files that
// are not committed, in one Git bundle.
//
// Packing only reads the repository. The files go through a temporary index
// and object store, so the user's index, branches and objects stay as they
// are. Ignored files are never packed.
package carry

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

// MaxBundle is the largest bundle, in bytes. It reaches a sandbox as the input
// of one command.
const MaxBundle = 40 << 20

// Run runs a script with sh, where the repository is. Its arguments are "$1"
// and so on. A script that fails returns git's explanation as an error.
type Run func(ctx context.Context, stdin, script string, args ...string) (string, error)

// Work is a repository's state in a bundle. The bundle's one commit holds the
// files as they were, on top of the last real commit.
type Work struct {
	Head   string `json:"head"`             // the last real commit
	Tree   string `json:"tree"`             // of the files, uncommitted ones included
	Base   string `json:"base,omitempty"`   // the remote's default branch, if it was asked
	Dir    string `json:"dir,omitempty"`    // where in the repository the session works
	Bundle []byte `json:"bundle,omitempty"` // needs commits that the other side has
}

var errOutput = errors.New("unexpected output from git")

const refWork = "refs/cot/work"

// snapshot defines $top, $prefix, $head, $tmp and $tree, the tree of the files
// as they are. snap runs git with the temporary index and objects.
const snapshot = `set -e
export GIT_OPTIONAL_LOCKS=0
top=$(git -C "$1" rev-parse --show-toplevel)
cd "$1"
prefix=$(git rev-parse --show-prefix)
cd "$top"
head=$(git rev-parse -q --verify 'HEAD^{commit}') || { echo "this repository has no commit yet" >&2; exit 1; }
umask 077
tmp=$(mktemp -d "${TMPDIR:-/tmp}/cot-work.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
full() { case $1 in /*) printf '%s\n' "$1" ;; *) printf '%s\n' "$top/$1" ;; esac; }
objects=$(full "$(git rev-parse --git-path objects)")
index=$(full "$(git rev-parse --git-path index)")
mkdir "$tmp/objects"
# With its time, which git needs to notice files that changed right after.
[ ! -f "$index" ] || cp -p "$index" "$tmp/index"
snap() { GIT_INDEX_FILE="$tmp/index" GIT_OBJECT_DIRECTORY="$tmp/objects" GIT_ALTERNATE_OBJECT_DIRECTORIES="$objects" git "$@"; }
take() {
  # Repositories inside this one stay out: a tree can only name their commit.
  git -c core.quotePath=false ls-files --others --exclude-standard | sed -n 's#/$##p' >"$tmp/nested"
  set -- .
  while IFS= read -r n; do set -- "$@" ":(exclude,literal)$n"; done <"$tmp/nested"
  snap add -A -- "$@"
  tree=$(snap write-tree)
}
take
`

// packScript packs repository $1. $2 are the commits that the other side has, a
// line each, or "" to ask the remote what it has. $3 is the size limit.
const packScript = snapshot + `
base=
if [ -n "$2" ]; then
  printf '%s\n' "$2" >"$tmp/have"
else
  git ls-remote --symref origin HEAD 'refs/heads/*' >"$tmp/remote"
  base=$(sed -n 's#^ref: refs/heads/\(.*\)[[:space:]]HEAD$#\1#p' "$tmp/remote" | head -n 1)
  awk '$1 != "ref:" { print $1 }' "$tmp/remote" >"$tmp/have"
  # Of branches that moved on since the last fetch, the commit known here.
  git for-each-ref --format='%(refname) %(objectname)' refs/remotes/origin >"$tmp/tracking"
  awk 'FILENAME == ARGV[1] { if (sub("^refs/heads/", "", $2)) there[$2] = 1; next }
    { sub("^refs/remotes/origin/", "", $1); if ($1 in there) print $2 }' "$tmp/remote" "$tmp/tracking" >>"$tmp/have"
fi
work=$(GIT_AUTHOR_NAME=Cot GIT_AUTHOR_EMAIL=cot@localhost GIT_COMMITTER_NAME=Cot GIT_COMMITTER_EMAIL=cot@localhost \
  snap commit-tree "$tree" -p "$head" -m "Uncommitted work")
# A bundle is made of refs. They go in a repository of their own.
format=$(git rev-parse --show-object-format)
git init -q --bare --template= --object-format="$format" "$tmp/repo"
mkdir -p "$tmp/repo/objects/info"
printf '%s\n%s\n' "$objects" "$tmp/objects" >"$tmp/repo/objects/info/alternates"
shallow=$(full "$(git rev-parse --git-path shallow)")
[ ! -f "$shallow" ] || cp "$shallow" "$tmp/repo/shallow"
mine() { git --git-dir="$tmp/repo" "$@"; }
mine update-ref ` + refWork + ` "$work"
{
  echo ` + refWork + `
  mine cat-file --batch-check='%(objecttype) %(objectname)' <"$tmp/have" | awk '$1 == "commit" && !seen[$2]++ { print "^" $2 }'
} >"$tmp/revs"
mine bundle create -q "$tmp/bundle" --stdin <"$tmp/revs"
size=$(($(wc -c <"$tmp/bundle")))
[ "$size" -le "$3" ] || [ -z "$2" ] || { echo "the work that your computer does not have is $((size / 1048576)) MB, and at most $(($3 / 1048576)) MB can be carried over; push the commits, run git fetch on your computer, then try again" >&2; exit 1; }
[ "$size" -le "$3" ] || { echo "the unpushed work is $((size / 1048576)) MB, and at most $(($3 / 1048576)) MB can be carried over; push your commits first, or add large files to .gitignore" >&2; exit 1; }
printf 'ok\t%s\t%s\t%s\t%s\n' "$head" "$tree" "$base" "$prefix"
base64 <"$tmp/bundle" | tr -d '\n'`

// Pack packs the work of the repository around dir. have are commits that the
// other side has, a line each, known here or not; "" asks the remote named
// origin what it has.
func Pack(ctx context.Context, run Run, dir, have string) (*Work, error) {
	out, err := run(ctx, "", packScript, dir, have, strconv.Itoa(MaxBundle))
	if err != nil {
		return nil, err
	}
	first, rest, _ := strings.Cut(out, "\n")
	f := strings.Split(first, "\t")
	if len(f) != 5 || f[0] != "ok" {
		return nil, errOutput
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
	if err != nil {
		return nil, errOutput
	}
	return &Work{Head: f[1], Tree: f[2], Base: f[3], Dir: strings.TrimSuffix(f[4], "/"), Bundle: b}, nil
}

// receive reads the bundle on stdin into the repository at $PWD and defines
// $work and $new, the last real commit. The bundle can come from a sandbox, so
// git checks its objects.
const receive = `base64 -d >"$tmp/bundle"
work=$(git bundle list-heads "$tmp/bundle" ` + refWork + ` | cut -d' ' -f1)
[ -n "$work" ] || { echo "the bundle is damaged; try again" >&2; exit 1; }
git bundle verify -q "$tmp/bundle" >/dev/null 2>&1 || { echo "the work builds on commits that are missing here; run git fetch where it comes from, then try again" >&2; exit 1; }
git -c fetch.fsckObjects=true fetch -q --no-tags --no-write-fetch-head --no-recurse-submodules "$tmp/bundle" ` + refWork + `
new=$(git rev-parse --verify "$work^")
`

// unpackScript puts repository $1, a fresh clone, on branch $2 with the work.
// $3 is the base branch. It is safe to repeat.
const unpackScript = `set -e
cd "$1"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/cot-work.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
` + receive + `git checkout -q -f -B "$2" "$new"
git read-tree -u --reset "$work"
git reset -q
from=$(git merge-base "$new" "refs/remotes/origin/$3" 2>/dev/null) || from=$new
printf 'ok\t%s\n' "$from"`

// Unpack applies work to the fresh clone at dir, on branch. What was not
// committed is not committed there either. It returns the commit that the
// branch has in common with base.
func Unpack(ctx context.Context, run Run, dir, branch, base string, bundle []byte) (string, error) {
	out, err := run(ctx, base64.StdEncoding.EncodeToString(bundle), unpackScript, dir, branch, base)
	if err != nil {
		return "", err
	}
	sha, ok := strings.CutPrefix(strings.TrimSpace(out), "ok\t")
	if !ok {
		return "", errOutput
	}
	return sha, nil
}

// worktree makes a working copy at $dir on the new branch $branch, from commit
// $1, choosing other names if they are taken.
const worktree = `add_worktree() {
  n=1 want=$dir name=$branch
  while [ -e "$dir" ] || [ -L "$dir" ] || git show-ref -q --verify "refs/heads/$branch"; do
    n=$((n + 1)); dir=$want-$n branch=$name-$n
  done
  mkdir -p "$(dirname "$dir")"
  git worktree add -q --no-track -b "$branch" "$dir" "$1"
}
`

const taken = `# Whether a file that git does not track is where the work adds one to tree $1.
# $hit names it.
taken() {
  hit="a file"
  git -c core.quotePath=false diff-tree -r --no-renames --name-only --diff-filter=A "$1" "$work" >"$tmp/added" || return 0
  while IFS= read -r p; do
    case $p in '"'*) return 0 ;; esac
    file=$p
    while :; do
      if [ -e "$p" ] || [ -L "$p" ]; then
        if [ "$p" != "$file" ] && [ -d "$p" ] && ! [ -L "$p" ]; then break; fi
        # A file of that tree that makes room for a folder.
        if [ ! -d "$p" ] && git cat-file -e "$1:$p" 2>/dev/null; then break; fi
        hit=$p
        return 0
      fi
      case $p in */*) p=${p%/*} ;; *) break ;; esac
    done
  done <"$tmp/added"
  return 1
}
`

// returnScript brings work back to the folder $1. If the folder is as it was
// when it was packed, with commit $2 and tree $3, the files change there.
// Otherwise the work goes into a new working copy at $5 on branch $4. $6 is the
// remote's default branch, which gets no commits from here.
const returnScript = snapshot + worktree + `
sent_head=$2 sent_tree=$3 branch=$4 dir=$5 base=$6
` + receive + taken + `here() {
  [ "$head" = "$sent_head" ] && [ "$tree" = "$sent_tree" ] || return 1
  if [ "$new" != "$head" ]; then
    on=$(git symbolic-ref -q --short HEAD) || return 1
    case $on in "$base" | main | master) return 1 ;; esac
    git merge-base --is-ancestor "$head" "$new" || return 1
  fi
  ! GIT_ALTERNATE_OBJECT_DIRECTORIES="$tmp/objects" taken "$sent_tree" || return 1
  # Refuses, before it changes anything, if a file was just edited.
  snap read-tree -m -u "$tree" "$work" 2>/dev/null
}
if here; then
  [ "$new" = "$head" ] || git update-ref -m "cot: work from the cloud" HEAD "$new" "$head"
  git reset -q
  printf 'here\t\t\n'
else
  add_worktree "$new"
  cd "$dir"
  git read-tree -u --reset "$work"
  git reset -q
  printf 'worktree\t%s\t%s\n' "$dir" "$branch"
fi`

// Returned says where Return put the work.
type Returned struct {
	Worktree string // the new working copy; "" if the folder itself changed
	Branch   string // of the new working copy
}

// Return brings the bundle back to dir, whose state was sent when it was
// packed. It overwrites nothing that changed since: then the work goes into a
// new working copy at worktree, on branch.
func Return(ctx context.Context, run Run, dir string, sent Work, branch, worktree string, bundle []byte) (Returned, error) {
	out, err := run(ctx, base64.StdEncoding.EncodeToString(bundle), returnScript, dir, sent.Head, sent.Tree, branch, worktree, sent.Base)
	if err != nil {
		return Returned{}, err
	}
	f := strings.Split(strings.TrimSuffix(out, "\n"), "\t")
	if len(f) != 3 || (f[0] != "here" && f[0] != "worktree") {
		return Returned{}, errOutput
	}
	return Returned{Worktree: f[1], Branch: f[2]}, nil
}

const worktreeScript = `set -e
cd "$1"
git rev-parse -q --verify 'HEAD^{commit}' >/dev/null || { echo "this repository has no commit yet; commit something first" >&2; exit 1; }
prefix=$(git rev-parse --show-prefix)
branch=$2 dir=$3
` + worktree + `add_worktree HEAD
printf 'worktree\t%s\t%s\n' "$dir/$prefix" "$branch"`

// Worktree makes a working copy of the repository around dir, from its last
// commit. It returns the folder in it that corresponds to dir.
func Worktree(ctx context.Context, run Run, dir, branch, worktree string) (Returned, error) {
	out, err := run(ctx, "", worktreeScript, dir, branch, worktree)
	if err != nil {
		return Returned{}, err
	}
	f := strings.Split(strings.TrimSuffix(out, "\n"), "\t")
	if len(f) != 3 || f[0] != "worktree" {
		return Returned{}, errOutput
	}
	return Returned{Worktree: strings.TrimRight(f[1], "/"), Branch: f[2]}, nil
}

// Summary is what packing a repository would carry and leave.
type Summary struct {
	Remote    string   `json:"-"`
	Branch    string   `json:"branch,omitempty"`
	Commits   int      `json:"commits"`   // on no branch of the remote, as far as known here
	Changed   []string `json:"changed"`   // files with uncommitted changes
	Untracked []string `json:"untracked"` // new files
	Ignored   []string `json:"ignored"`   // stay behind
	Nested    []string `json:"nested"`    // other repositories inside, which stay behind
}

// maxNames is how many files of each kind a Summary names.
const maxNames = 100

const lookScript = `set -e
export GIT_OPTIONAL_LOCKS=0
cd "$(git -C "$1" rev-parse --show-toplevel)"
git rev-parse -q --verify 'HEAD^{commit}' >/dev/null || { echo "this repository has no commit yet; commit something first" >&2; exit 1; }
g() { git -c core.quotePath=false "$@"; }
printf 'remote\t%s\n' "$(git config --get remote.origin.url)"
printf 'branch\t%s\n' "$(git symbolic-ref -q --short HEAD)"
printf 'commits\t%s\n' "$(git rev-list --count HEAD --not --remotes=origin)"
g diff --name-only HEAD | head -n "$2" | sed 's/^/changed	/'
g ls-files --others --exclude-standard | sed -n '/\/$/!p' | head -n "$2" | sed 's/^/untracked	/'
g ls-files --others --exclude-standard | sed -n 's#/$##p' | head -n "$2" | sed 's/^/nested	/'
g ls-files --others --ignored --exclude-standard --directory | head -n "$2" | sed 's/^/ignored	/'`

// Look says what packing the repository around dir would carry.
func Look(ctx context.Context, run Run, dir string) (*Summary, error) {
	out, err := run(ctx, "", lookScript, dir, strconv.Itoa(maxNames))
	if err != nil {
		return nil, err
	}
	s := &Summary{Changed: []string{}, Untracked: []string{}, Ignored: []string{}, Nested: []string{}}
	for _, l := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(l, "\t")
		switch k {
		case "remote":
			s.Remote = v
		case "branch":
			s.Branch = v
		case "commits":
			s.Commits, _ = strconv.Atoi(v)
		case "changed":
			s.Changed = append(s.Changed, v)
		case "untracked":
			s.Untracked = append(s.Untracked, v)
		case "nested":
			s.Nested = append(s.Nested, v)
		case "ignored":
			s.Ignored = append(s.Ignored, v)
		}
	}
	return s, nil
}
