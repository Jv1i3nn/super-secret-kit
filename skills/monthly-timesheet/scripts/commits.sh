#!/usr/bin/env bash
# User's commits in every git repo under PROJECTS_DIR (default ~/Projects, two levels deep)
# between $1 and $2 (YYYY-MM-DD). Worktrees of one repo are listed once.
# AUTHOR defaults to the user.email in effect in each repo (includeIf rules apply).
from=$1; to=$2
projects=${PROJECTS_DIR:-$HOME/Projects}
seen='|'  # git dirs already listed; no associative array, for Bash 3.2 (macOS)
while IFS= read -r git; do
  r=$(dirname "$git")
  common=$(git -C "$r" rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || continue
  [[ $seen == *"|$common|"* ]] && continue; seen="$seen$common|"
  author=${AUTHOR:-$(git -C "$r" config user.email)}
  if [[ -z $author ]]; then echo "commits.sh: no AUTHOR and no git user.email in $r, skipped" >&2; continue; fi
  # --since filters on the committer date: rebased commits would show up again, so keep the author date.
  out=$(git -C "$r" log --all --author="$author" --since="$from 00:00" \
        --date=format:'%Y-%m-%d %H:%M' --pretty='%ad %s' 2>/dev/null \
        | awk -v from="$from" -v to="$to" '$1 >= from && $1 <= to' | sort -u | cut -c6-145)
  main=$(dirname "$common")  # the main worktree names the repo
  if [[ -n $out ]]; then printf '## %s\n%s\n' "${main#"$projects"/}" "$out"; fi
done < <(find "$projects" -mindepth 2 -maxdepth 3 -name .git -not -path '*/node_modules/*' 2>/dev/null | sort)
