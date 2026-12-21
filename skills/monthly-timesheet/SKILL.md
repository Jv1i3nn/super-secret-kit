---
name: monthly-timesheet
description: Rebuild the user's work day by day from Claude Code sessions and git commits, add the leave declared in Horoquartz, propose a Tempo timesheet (tickets and hours per day) for validation, then log it with `ssk logtime`. Use when the user asks to fill, propose or log timesheets / hours / Tempo for a month or a date range.
---

# Monthly timesheet

Goal: every working day of the range at 8h in Tempo, on the right tickets or as leave, **only after the user validates the proposal**.

- Scripts: `scripts/` next to this file (`S` below). Work files: the session scratchpad (`$SCRATCH`).
- The user's own rules (which work goes on which ticket, what is personal, ticket conventions, language) live in `~/.ssk/timesheet-rules.md`. Read it first. If it is missing, ask the user for the rules and offer to write that file.

## 1. Collect

Run in parallel (FROM/TO = YYYY-MM-DD, TO = today at most, END = last day of the month):

```bash
python3 $S/sessions.py FROM TO > $SCRATCH/sessions.txt    # every Claude Code project
$S/commits.sh FROM TO > $SCRATCH/commits.txt              # repos up to 2 levels under ~/Projects (PROJECTS_DIR), worktrees deduped
ssk logtime --ticket KEY --from FROM --to FROM+14 < /dev/null 2>&1 | grep -E '^(📝|⏭|✅|✓)|rror'   # Tempo state; KEY = any valid ticket, nothing is logged
ssk temporh absences --from FROM --to END < /dev/null     # leave declared in Horoquartz
```

Tempo state:
- `📝 Would log 8.0h at 08:00` = empty day; `Would log Xh (Yh already logged) at HH:MM` = partially filled (ssk puts each worklog in the first free slot from 08:00); a `⚠️  no free slot` line = the day's worklogs leave no single free slot for the rest of the day before midnight (smaller entries might still fit): leave the day out and ask the user to fix it in Tempo; `✓ Already logged` = full day; `⏭` = weekend or holiday, skipped by ssk: never plan it. If a `⏭` day has work traces or leave in Horoquartz (e.g. a holiday worked at the company), ask the user instead.
- A partially filled day starts with `["LOGGED", Y]`, Y the whole hours ssk shows (`3h` → `3`). Hours shown with a decimal (`2.5h`, even `2.0h`, which can be 1h58) are not whole: leave the day out of the plan and list it in the questions, for the user to fix in Tempo by hand.
- Only plan days that are not full. Never touch a day already at 8h.
- `--from/--to` covers 15 days at most: split the month.
- Never pipe an answer (`echo n |`) into ssk: on a first run it would be saved as the Tempo token. If ssk asks for credentials, stop and let the user run `ssk logtime` once by hand.

Leave:
- `ssk temporh absences` lists one line per weekday: full day, morning or afternoon, reason and status. Telework and public holidays are not listed; refused and cancelled requests neither.
- Any status other than `ACCEPTED` / `ACCEPTED_IN_SELF` (pending, or a status ssk does not know): propose it, flagged in the questions.
- Query up to the end of the month: leave already planned for later in the month is entered too.
- `⚠️  Motif non compté comme congé` on stderr is an unknown reason (training, trip…): ask, never count it as leave yourself.
- If a browser opens, the Horoquartz session expired: the user logs in, the command then goes on.
- Full day → `["OFF", 8]`; half day → `["OFF", 4]` first (after `LOGGED` if the day is partly logged), then 4h of work. Two half-days on one date, even with different reasons (CP morning, RTT afternoon), are a full day: `["OFF", 8]`.

Read `sessions.txt` and `commits.txt` in full before mapping.

## 2. Map work to tickets

Get the title, status and type of every candidate ticket:

```bash
ssk jira query 'key in (KEY-1,KEY-2,...)'                                              # titles grouped by status
for t in Task Feature; do ssk jira query "key in (...) AND issuetype = \"$t\""; done   # inspect does not show the type
```

- A ticket branch (`.../KEY-123`) or a commit with a key → that ticket.
- Everything else → the rules file. If a rule looks stale (ticket Done, new period, new parent), say so in the proposal instead of guessing.
- Create a ticket only after the user agrees, following the rules file conventions.

## 3. Propose, then stop

Whole hours only, 8h per day, in the user's language:

1. **Day by day**: `Day | Work (a few words) | Hours` (e.g. `KEY-1 4, KEY-2 4`); leave days show the reason and `OFF 8`.
2. **Tickets**: `Ticket | Type | Title | Status | Hours`, with the total.
3. **To validate**: numbered questions, only for real doubts:
   - days with no trace and no leave (forgotten leave, or which tickets?),
   - pending leave, and days with both leave and work,
   - days with traces on half a day only,
   - work that fits two tickets, or a ticket that is Done,
   - today if the day is not over, and future days,
   - what was left out as personal.

Write the plan, then check it and print its commands:

```bash
# {"2026-12-01": [["KEY-1", 4], ["KEY-2", 4]], "2026-12-23": [["OFF", 4], ["KEY-1", 4]], "2026-12-24": [["OFF", 8]]}
python3 $S/log_plan.py $SCRATCH/plan.json
```

It refuses a plan with a bad or repeated date, a weekend, a bad key, non-whole hours or a day that is not 8h. It also refuses a LOGGED that is not whole hours. Give the absolute path of `plan.json` and wait. Apply corrections to `plan.json` and check again.

## 4. Log and verify (after an explicit go)

```bash
python3 $S/log_plan.py $SCRATCH/plan.json --run > $SCRATCH/run.log; echo "exit=$?"   # exit 1 = stopped, details on stderr
ssk logtime --ticket KEY --from FROM --to FROM+14 < /dev/null 2>&1 | grep -E '^(📝|✅)'   # per 15-day chunk
```

- The final check must show no `📝` line for a planned day. `📝` lines remain normal for days left out of the plan (future days, today, days left for the user to fix); `✅ No time to log!` only when every day of the chunk is full.

- Each entry must report "Logged Nh" with its own hours; the run stops at the first one that does not and lists what was logged.
- After a stop: show the user the error and the Tempo state of the day, remove the logged entries from `plan.json` (or, for a day partly logged, replace them with `["LOGGED", h]`, h taken from a fresh preview of that day), and run again only after their go.

Report entries logged, total hours, hours per ticket (end of `run.log`), and what the user still has to do in Jira. The hours per ticket are what ssk reported as logged; ssk cannot read worklogs back per ticket, so the final check only proves each day is at 8h.

## Gotchas

- `--hours N` adds N hours, capped at 8h a day: `log_plan.py` passes each entry's own hours.
- `SSK=other-binary` runs another ssk build.
- Tempo may refuse a Done ticket: move those hours to an open one and ask.
