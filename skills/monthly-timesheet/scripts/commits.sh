#!/usr/bin/env bash
# User's commits in every git repo under PROJECTS_DIR (default ~/Projects) between $1 and $2 (YYYY-MM-DD).
# Worktrees of one repo are listed once. AUTHOR defaults to the global git user.email.
from=$1; to=$2
author=${AUTHOR:-$(git config --global user.email)}
[[ -n $author ]] || { echo "commits.sh: set AUTHOR or the global git user.email" >&2; exit 1; }
projects=${PROJECTS_DIR:-$HOME/Projects}
seen='|'  # git dirs already listed; no associative array, for Bash 3.2 (macOS)
for r in "$projects"/*/; do
  common=$(git -C "$r" rev-parse --path-format=absolute --git-common-dir 2>/dev/null) || continue
  [[ $seen == *"|$common|"* ]] && continue; seen="$seen$common|"
  # --since filters on the committer date: rebased commits would show up again, so keep the author date.
  out=$(git -C "$r" log --all --author="$author" --since="$from 00:00" \
        --date=format:'%Y-%m-%d %H:%M' --pretty='%ad %s' 2>/dev/null \
        | awk -v from="$from" -v to="$to" '$1 >= from && $1 <= to' | sort -u | cut -c6-145)
  [[ -n $out ]] && printf '## %s\n%s\n' "$(basename "$r")" "$out"
done
