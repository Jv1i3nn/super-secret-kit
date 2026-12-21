#!/usr/bin/env python3
"""Turn a plan JSON {"YYYY-MM-DD": [["TICKET", hours], ...]} into ssk logtime commands.
Each day must total 8h.
- ["OFF", h]: leave (TOT-1), e.g. [["OFF", 8]] for a full day, [["OFF", 4], ["KEY-1", 4]] for a half day.
- ["LOGGED", h]: hours already in Tempo; counted in the total, no command."""
import json, sys

plan = json.load(open(sys.argv[1]))
for day, entries in sorted(plan.items()):
    assert sum(h for _, h in entries) == 8, f'{day}: total != 8h'
    total = 0
    for ticket, hours in entries:
        total += hours  # --hours is the day's cumulative target, not an amount to add
        if ticket == 'LOGGED':
            continue
        target = '--off' if ticket == 'OFF' else f'--ticket {ticket}'
        print(f'ssk logtime --no-confirmation --day {day} {target} --hours {total}')
