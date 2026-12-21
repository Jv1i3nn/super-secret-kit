#!/usr/bin/env python3
"""Check a timesheet plan, then log it in Tempo with `ssk logtime`.

    log_plan.py plan.json          # check the plan and print the commands
    log_plan.py plan.json --run    # check the plan, then log each entry

The plan maps each weekday to its entries: {"YYYY-MM-DD": [["KEY-1", 3], ["KEY-2", 5]]}.
- ["OFF", h]: leave, logged on the out-of-office ticket (`--off`).
- ["LOGGED", h]: hours already in Tempo; counted in the day's 8h, nothing is logged.
Hours are whole numbers and each day totals 8h.

`ssk logtime --hours N` adds N hours, capped at 8h a day. Every entry must report
"Logged Nh" with its own N: the run stops at the first entry that does not, and
lists what was logged so the plan can be fixed before running again.
SSK names the ssk binary (default: ssk)."""
import json, os, re, shlex, subprocess, sys
from datetime import date

KEY = re.compile(r'[A-Z][A-Z0-9]+-\d+')
LOGGED = re.compile(r'✅ \S+ - Logged ([\d.]+)h')


def check(plan):
    """Return the logtime arguments of every entry, or raise ValueError."""
    if not isinstance(plan, dict):
        raise ValueError('the plan must map days to entries')
    commands = []
    for day, entries in sorted(plan.items()):
        try:
            weekday = date.fromisoformat(day).weekday()
        except (TypeError, ValueError):
            raise ValueError(f'{day!r}: not a YYYY-MM-DD date')
        if weekday >= 5:
            raise ValueError(f'{day}: weekend')
        if not isinstance(entries, list) or not entries:
            raise ValueError(f'{day}: no entries')
        total = 0
        for entry in entries:
            if not (isinstance(entry, list) and len(entry) == 2):
                raise ValueError(f'{day}: {entry!r} is not [ticket, hours]')
            ticket, hours = entry
            if type(hours) is not int or not 1 <= hours <= 8:
                raise ValueError(f'{day}: {ticket}: hours must be a whole number from 1 to 8, got {hours!r}')
            total += hours
            if ticket == 'LOGGED':
                continue
            if ticket == 'OFF':
                target = ['--off']
            elif isinstance(ticket, str) and KEY.fullmatch(ticket):
                target = ['--ticket', ticket]
            else:
                raise ValueError(f'{day}: {ticket!r} is not a Jira key, OFF or LOGGED')
            commands.append((day, ticket, hours, ['logtime', '--no-confirmation', '--day', day, *target, '--hours', str(hours)]))
        if total != 8:
            raise ValueError(f'{day}: {total}h planned, not 8h')
    return commands


def main():
    run = '--run' in sys.argv[2:]
    with open(sys.argv[1]) as f:
        commands = check(json.load(f))
    ssk = os.environ.get('SSK', 'ssk')
    done = []
    for day, ticket, hours, args in commands:
        cmd = [ssk, *args]
        if not run:
            print(shlex.join(cmd))
            continue
        out = subprocess.run(cmd, capture_output=True, text=True, stdin=subprocess.DEVNULL)
        logged = [float(h) for h in LOGGED.findall(out.stdout)]
        if out.returncode != 0 or '❌' in out.stdout or logged != [hours]:
            print(f'STOP {day} {ticket} {hours}h: {shlex.join(cmd)}\n{out.stdout}{out.stderr}', file=sys.stderr)
            print(f'Logged before the stop ({len(done)} of {len(commands)}):', *done, sep='\n  ', file=sys.stderr)
            sys.exit(1)
        done.append(f'{day} {ticket} {hours}h')
        print(f'✅ {day} {ticket} {hours}h')
    if run:
        print(f'{len(done)} of {len(commands)} entries logged')


if __name__ == '__main__':
    try:
        main()
    except ValueError as e:
        sys.exit(f'Invalid plan: {e}')
