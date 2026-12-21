#!/usr/bin/env bash
# User's commits in every git repo under PROJECTS_DIR (default ~/Projects, two levels deep)
# between $1 and $2 (YYYY-MM-DD). Worktrees of one repo are listed once.
# AUTHOR defaults to the user.email in effect in each repo (includeIf rules apply).
from=$1; to=$2
projects=${PROJECTS_DIR:-$HOME/Projects}
real=$(cd "$projects" 2>/dev/null && pwd -P)  # git gives resolved paths when PROJECTS_DIR is a symlink
seen='|'  # git dirs already listed; no associative array, for Bash 3.2 (macOS)
while IFS= read -r git; do
  r=$(dirname "$git")
  common=$(git -C "$r" rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || continue
  [[ $seen == *"|$common|"* ]] && continue; seen="$seen$common|"
  author=${AUTHOR:-$(git -C "$r" config user.email)}
  if [[ -z $author ]]; then echo "commits.sh: no AUTHOR and no git user.email in $r, skipped" >&2; continue; fi
  # --author matches a substring (a regex without --fixed-strings, e.g. with a +): keep only the exact email,
  # whatever its case. --all covers the HEAD of every worktree; stashes are left out.
  # --since filters on the committer date: rebased commits would show up again, so keep the author date.
  out=$(git -C "$r" log --exclude=refs/stash --all --fixed-strings --regexp-ignore-case --author="$author" --since="$from 00:00" \
        --date=format:'%Y-%m-%d %H:%M' --pretty='%ad%x09%ae%x09%s' 2>/dev/null \
        | awk -F'\t' -v from="$from" -v to="$to" -v a="$author" \
            'substr($1, 1, 10) >= from && substr($1, 1, 10) <= to && tolower($2) == tolower(a) { print $1 " " $3 }' \
        | sort -u | cut -c6-145)
  main=$(dirname "$common"); main=${main#"$real"/}  # the main worktree names the repo
  if [[ -n $out ]]; then printf '## %s\n%s\n' "${main#"$projects"/}" "$out"; fi
done < <(find -H "$projects" -mindepth 2 -maxdepth 3 -name .git -not -path '*/node_modules/*' 2>/dev/null | sort)
