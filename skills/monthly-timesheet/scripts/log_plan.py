#!/usr/bin/env python3
"""Check a timesheet plan, then log it in Tempo with `ssk logtime`.

    log_plan.py plan.json          # check the plan and print the commands
    log_plan.py plan.json --run    # check the plan, then log each entry

The plan maps each weekday to its entries: {"YYYY-MM-DD": [["KEY-1", 3], ["KEY-2", 5]]}.
- ["KEY-1", h]: h whole hours on a Jira ticket.
- ["OFF", h]: leave, logged on the out-of-office ticket (`--off`).
- ["LOGGED", h]: whole hours already in Tempo (ssk shows them as `3h`), first entry only.
Each day totals 8h. A day whose hours already logged are not whole (ssk shows them
with a decimal, e.g. `2.5h` or `2.0h`) is refused: its exact remainder is unknown.

`ssk logtime --hours N` adds N hours, capped at 8h a day. Every entry must report
"Logged Nh" with its own hours: the run stops at the first entry that does not, and
lists what was logged so the plan can be fixed before running again. The exit
status is 1 on a stop or an invalid plan. SSK names the ssk binary (default: ssk)."""
import json, os, re, shlex, subprocess, sys
from collections import Counter
from datetime import date

KEY = re.compile(r'[A-Z][A-Z0-9]+-\d+')
LOGGED = re.compile(r'^✅ \S+ - Logged ([\d.]+)h', re.M)
FAILED = re.compile(r'^❌', re.M)  # not in a ticket title ssk prints
OVERLAP = re.compile(r'^✅ .*no free slot', re.M)  # logged at 08:00 over other worklogs


def no_duplicate_days(pairs):
    days = [k for k, _ in pairs]
    if len(days) != len(set(days)):
        raise ValueError(f'day listed twice: {sorted(d for d in set(days) if days.count(d) > 1)}')
    return dict(pairs)


def check(plan):
    """Return (day, ticket, hours, ssk args) for every entry, or raise ValueError."""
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
        total = 0
        for i, (ticket, hours) in enumerate(entries):
            if ticket == 'LOGGED':
                if i != 0:
                    raise ValueError(f'{day}: LOGGED must be the first entry')
                if type(hours) is not int or not 1 <= hours <= 7:
                    raise ValueError(f'{day}: LOGGED must be whole hours from 1 to 7, got {hours!r}. '
                                     'Hours that ssk shows with a decimal are not whole: fix the day in Tempo by hand')
                total += hours
                continue
            if type(hours) is not int or not 1 <= hours <= 8:
                raise ValueError(f'{day}: {ticket}: hours must be a whole number from 1 to 8, got {hours!r}')
            if ticket == 'OFF':
                target = ['--off']
            elif isinstance(ticket, str) and KEY.fullmatch(ticket):
                target = ['--ticket', ticket]
            else:
                raise ValueError(f'{day}: {ticket!r} is not a Jira key, OFF or LOGGED')
            total += hours
            commands.append((day, ticket, hours, ['logtime', '--no-confirmation', '--day', day, *target, '--hours', str(hours)]))
        if total != 8:
            raise ValueError(f'{day}: {total}h planned, not 8h')
    return commands


def logged_hours(stdout, returncode, hours):
    """Hours ssk logged for one entry, or None if it is not exactly the planned hours."""
    logged = [float(h) for h in LOGGED.findall(stdout)]
    if returncode != 0 or FAILED.search(stdout) or OVERLAP.search(stdout) or logged != [hours]:
        return None
    return hours


def main():
    run = '--run' in sys.argv[2:]
    with open(sys.argv[1]) as f:
        commands = check(json.load(f, object_pairs_hook=no_duplicate_days))
    ssk = os.environ.get('SSK', 'ssk')
    done, totals = [], Counter()
    for day, ticket, hours, args in commands:
        cmd = [ssk, *args]
        if not run:
            print(shlex.join(cmd))
            continue
        out = subprocess.run(cmd, capture_output=True, text=True, stdin=subprocess.DEVNULL)
        if logged_hours(out.stdout, out.returncode, hours) is None:
            logged = LOGGED.findall(out.stdout)
            if OVERLAP.search(out.stdout):  # logged, but over other worklogs
                done.append(f'{day} {ticket} {sum(map(float, logged)):g}h (overlaps other worklogs: move it in Tempo)')
            elif logged:  # logged, but not what the plan expected
                done.append(f'{day} {ticket} {sum(map(float, logged)):g}h (planned {hours}h)')
            print(f'STOP {day} {ticket} {hours}h: {shlex.join(cmd)}\n{out.stdout}{out.stderr}', file=sys.stderr)
            print(f'Logged before the stop ({len(done)} of {len(commands)} entries):', *done, sep='\n  ', file=sys.stderr)
            sys.exit(1)
        done.append(f'{day} {ticket} {hours}h')
        totals[ticket] += hours
        print(f'✅ {day} {ticket} {hours}h')
    if run:
        print(f'{len(done)} of {len(commands)} entries logged, {sum(totals.values())}h:')
        for ticket, hours in totals.most_common():
            print(f'  {ticket} {hours}h')


if __name__ == '__main__':
    try:
        main()
    except ValueError as e:
        sys.exit(f'Invalid plan: {e}')
