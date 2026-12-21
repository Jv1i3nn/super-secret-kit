#!/usr/bin/env python3
"""Check a timesheet plan, then log it in Tempo with `ssk logtime`.

    log_plan.py plan.json          # check the plan and print the commands
    log_plan.py plan.json --run    # check the plan, then log each entry

The plan maps each weekday to its entries: {"YYYY-MM-DD": [["KEY-1", 3], ["KEY-2", 5]]}.
- ["KEY-1", h]: h whole hours on a Jira ticket.
- ["OFF", h]: leave, logged on the out-of-office ticket (`--off`).
- ["LOGGED", h]: hours already in Tempo, first entry only; may be fractional (e.g. 2.5).
Each day totals 8h. With a fractional LOGGED, the last entry is rounded up and
`ssk` caps it to what is left of the day.

`ssk logtime --hours N` adds N hours, capped at 8h a day. Every entry must report
"Logged Xh" with the hours expected: the run stops at the first entry that does
not, and lists what was logged so the plan can be fixed before running again.
The exit status is 1 on a stop or an invalid plan. SSK names the ssk binary (default: ssk)."""
import json, os, re, shlex, subprocess, sys
from collections import Counter
from datetime import date

KEY = re.compile(r'[A-Z][A-Z0-9]+-\d+')
LOGGED = re.compile(r'^✅ \S+ - Logged ([\d.]+)h', re.M)
FAILED = re.compile(r'^❌', re.M)  # not in a ticket title ssk prints


def no_duplicate_days(pairs):
    days = [k for k, _ in pairs]
    if len(days) != len(set(days)):
        raise ValueError(f'day listed twice: {sorted(d for d in set(days) if days.count(d) > 1)}')
    return dict(pairs)


def is_hours(h):
    return type(h) in (int, float)


def check(plan):
    """Return (day, ticket, expected hours, ssk args) for every entry, or raise ValueError."""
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
        left = 8.0  # hours the day can still take
        for i, entry in enumerate(entries):
            if not (isinstance(entry, list) and len(entry) == 2):
                raise ValueError(f'{day}: {entry!r} is not [ticket, hours]')
            ticket, hours = entry
            if ticket == 'LOGGED':
                if i != 0 or not is_hours(hours) or not 0 < hours <= 8:
                    raise ValueError(f'{day}: LOGGED must come first, with 0 < hours <= 8, got {hours!r}')
                left -= hours
                continue
            if type(hours) is not int or not 1 <= hours <= 8:
                raise ValueError(f'{day}: {ticket}: hours must be a whole number from 1 to 8, got {hours!r}')
            if ticket == 'OFF':
                target = ['--off']
            elif isinstance(ticket, str) and KEY.fullmatch(ticket):
                target = ['--ticket', ticket]
            else:
                raise ValueError(f'{day}: {ticket!r} is not a Jira key, OFF or LOGGED')
            expected = min(hours, left)
            # Only the last entry may be capped, and only by less than an hour (rounded up).
            if expected <= 0 or hours - expected >= 1 or (expected < hours and i != len(entries) - 1):
                raise ValueError(f'{day}: more than 8h planned')
            if expected < hours and ticket == 'OFF':
                raise ValueError(f'{day}: leave would be cut to {expected:g}h, put OFF before the work entries')
            left -= expected
            commands.append((day, ticket, expected, ['logtime', '--no-confirmation', '--day', day, *target, '--hours', str(hours)]))
        if left > 0:
            raise ValueError(f'{day}: {8 - left:g}h planned, not 8h' + (' (round the last entry up)' if left < 1 else ''))
    return commands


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
        logged = [float(h) for h in LOGGED.findall(out.stdout)]
        # ssk prints one decimal and the plan's LOGGED is rounded too: allow 0.1h either way.
        if out.returncode != 0 or FAILED.search(out.stdout) or len(logged) != 1 or abs(logged[0] - hours) > 0.11:
            if logged:  # logged, but not what the plan expected
                done.append(f'{day} {ticket} {sum(logged):g}h (planned {hours:g}h)')
            print(f'STOP {day} {ticket} {hours:g}h: {shlex.join(cmd)}\n{out.stdout}{out.stderr}', file=sys.stderr)
            print(f'Logged before the stop ({len(done)} of {len(commands)} entries):', *done, sep='\n  ', file=sys.stderr)
            sys.exit(1)
        done.append(f'{day} {ticket} {hours:g}h')
        totals[ticket] += hours
        print(f'✅ {day} {ticket} {hours:g}h')
    if run:
        print(f'{len(done)} of {len(commands)} entries logged, {sum(totals.values()):g}h:')
        for ticket, hours in totals.most_common():
            print(f'  {ticket} {hours:g}h')


if __name__ == '__main__':
    try:
        main()
    except ValueError as e:
        sys.exit(f'Invalid plan: {e}')
