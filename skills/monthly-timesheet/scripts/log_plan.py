#!/usr/bin/env python3
"""Check a timesheet plan, then log it in Tempo with `ssk logtime`.

    log_plan.py plan.json          # check the plan and print the commands
    log_plan.py plan.json --run    # check the plan, then log each entry

The plan maps each weekday to its entries: {"YYYY-MM-DD": [["KEY-1", 3], ["KEY-2", 5]]}.
- ["KEY-1", h]: h whole hours on a Jira ticket.
- ["OFF", h]: leave, logged on the out-of-office ticket (`--off`).
- ["LOGGED", h]: hours already in Tempo, first entry only, copied as ssk shows them:
  `3h` → 3 (exact), `2.5h` or `2.0h` → 2.5 or 2.0 (rounded by ssk to 0.1h).
Each day totals 8h. After a rounded LOGGED, the true remainder is unknown: the last
entry fills the rest of the day (`--hours 8`, capped by ssk), and its hours in the
plan are only an estimate rounded up (e.g. 2.0 + 3 + 3).

`ssk logtime --hours N` adds N hours, capped at 8h a day. Every entry must report
"Logged Xh" with the hours expected (a filling entry: at most what is left): the
run stops at the first entry that does not, and lists what was logged so the plan
can be fixed before running again. The exit status is 1 on a stop or an invalid
plan. SSK names the ssk binary (default: ssk)."""
import json, os, re, shlex, subprocess, sys
from collections import Counter
from datetime import date

KEY = re.compile(r'[A-Z][A-Z0-9]+-\d+')
LOGGED = re.compile(r'^✅ \S+ - Logged ([\d.]+)h', re.M)
FAILED = re.compile(r'^❌', re.M)  # not in a ticket title ssk prints
SHOWN = 0.05  # ssk prints hours with one decimal: the true value is within 0.05h


def no_duplicate_days(pairs):
    days = [k for k, _ in pairs]
    if len(days) != len(set(days)):
        raise ValueError(f'day listed twice: {sorted(d for d in set(days) if days.count(d) > 1)}')
    return dict(pairs)


def check(plan):
    """Return (day, ticket, hours, fill, ssk args) for every entry, or raise ValueError.

    fill is True for an entry that completes a day whose LOGGED was rounded by ssk."""
    if not isinstance(plan, dict):
        raise ValueError('the plan must map days to entries')
    commands = []
    for day, entries in sorted(plan.items()):
        try:
            if not re.fullmatch(r'\d{4}-\d{2}-\d{2}', day):  # fromisoformat also takes 20261201, 2026-W49-3
                raise ValueError
            weekday = date.fromisoformat(day).weekday()
        except (TypeError, ValueError):
            raise ValueError(f'{day!r}: not a YYYY-MM-DD date')
        if weekday >= 5:
            raise ValueError(f'{day}: weekend')
        if not isinstance(entries, list) or not entries:
            raise ValueError(f'{day}: no entries')
        if not all(isinstance(e, list) and len(e) == 2 for e in entries):
            raise ValueError(f'{day}: every entry must be [ticket, hours]')
        logged, rounded = 0, False
        if entries[0][0] == 'LOGGED':
            logged = entries[0][1]
            rounded = type(logged) is float  # ssk shows whole hours as "3h", others as "2.0h" (even 0.0h or 8.0h)
            if not (type(logged) is int and 0 < logged < 8 or rounded and 0 <= logged <= 8):
                raise ValueError(f'{day}: LOGGED must be the hours ssk shows, below 8h, got {logged!r}')
            entries = entries[1:]
        total = logged
        for i, (ticket, hours) in enumerate(entries):
            if ticket == 'LOGGED':
                raise ValueError(f'{day}: LOGGED must be the first entry')
            if type(hours) is not int or not 1 <= hours <= 8:
                raise ValueError(f'{day}: {ticket}: hours must be a whole number from 1 to 8, got {hours!r}')
            if ticket == 'OFF':
                target = ['--off']
            elif isinstance(ticket, str) and KEY.fullmatch(ticket):
                target = ['--ticket', ticket]
            else:
                raise ValueError(f'{day}: {ticket!r} is not a Jira key, OFF or LOGGED')
            fill = rounded and i == len(entries) - 1
            if fill and ticket == 'OFF':
                raise ValueError(f'{day}: ssk would cut the leave to what is left, put OFF before the work entries')
            if not fill and total + hours + (SHOWN if rounded else 0) > 8 + 1e-9:
                raise ValueError(f'{day}: more than 8h planned')
            total += hours
            commands.append((day, ticket, hours, fill,
                             ['logtime', '--no-confirmation', '--day', day, *target, '--hours', '8' if fill else str(hours)]))
        if rounded and not entries:
            raise ValueError(f'{day}: add an entry to fill the rest of the day')
        if total < 8 - 1e-9 or total > 9 + 1e-9 or (not rounded and total != 8):
            raise ValueError(f'{day}: {total:g}h planned, not 8h' + (' (round the last entry up)' if rounded else ''))
    return commands


def logged_hours(stdout, returncode, hours, fill):
    """Hours ssk logged for one entry, or None if it is not what the plan expects."""
    logged = [float(h) for h in LOGGED.findall(stdout)]
    if returncode != 0 or FAILED.search(stdout) or len(logged) > 1:
        return None
    if fill:  # the rest of the day: anything up to the planned estimate, nothing if already full
        return (logged or [0.0])[0] if not logged or logged[0] <= hours + 3 * SHOWN else None
    # ssk prints one decimal: allow its rounding.
    return logged[0] if logged and abs(logged[0] - hours) <= SHOWN + 1e-9 else None


def main():
    run = '--run' in sys.argv[2:]
    with open(sys.argv[1]) as f:
        commands = check(json.load(f, object_pairs_hook=no_duplicate_days))
    ssk = os.environ.get('SSK', 'ssk')
    done, totals = [], Counter()
    for day, ticket, hours, fill, args in commands:
        cmd = [ssk, *args]
        if not run:
            print(shlex.join(cmd))
            continue
        out = subprocess.run(cmd, capture_output=True, text=True, stdin=subprocess.DEVNULL)
        got = logged_hours(out.stdout, out.returncode, hours, fill)
        if got is None:
            logged = LOGGED.findall(out.stdout)
            if logged:  # logged, but not what the plan expected
                done.append(f'{day} {ticket} {sum(map(float, logged)):g}h (planned {hours:g}h)')
            print(f'STOP {day} {ticket} {hours:g}h: {shlex.join(cmd)}\n{out.stdout}{out.stderr}', file=sys.stderr)
            print(f'Logged before the stop ({len(done)} of {len(commands)} entries):', *done, sep='\n  ', file=sys.stderr)
            sys.exit(1)
        done.append(f'{day} {ticket} {got:g}h')
        totals[ticket] += got
        print(f'✅ {day} {ticket} {got:g}h')
    if run:
        print(f'{len(done)} of {len(commands)} entries logged, {sum(totals.values()):g}h:')
        for ticket, hours in totals.most_common():
            print(f'  {ticket} {hours:g}h')


if __name__ == '__main__':
    try:
        main()
    except ValueError as e:
        sys.exit(f'Invalid plan: {e}')
