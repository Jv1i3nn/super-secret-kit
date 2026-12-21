#!/usr/bin/env python3
"""Run: python3 -m unittest skills/monthly-timesheet/scripts/test_log_plan.py"""
import json, os, stat, subprocess, sys, tempfile, unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from log_plan import check

SCRIPT = Path(__file__).parent / 'log_plan.py'

# Fake ssk that behaves like `ssk logtime` against Tempo: --hours N adds N hours,
# capped at 8h a day (calculateTimeToLog), a full day logs nothing, and worklogs
# are kept per day in $TEMPO (JSON). FAIL_TICKET makes the POST of that ticket fail.
FAKE_SSK = '''#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
with open(os.environ['CALLS'], 'a') as f:
    f.write(' '.join(args) + '\\n')
day, hours = args[args.index('--day') + 1], int(args[args.index('--hours') + 1])
ticket = 'TOT-1' if '--off' in args else args[args.index('--ticket') + 1]
tempo = json.load(open(os.environ['TEMPO']))
spent = sum(h for _, h in tempo.get(day, []))
to_log = min(hours, 8 - spent)
if to_log <= 0:
    sys.exit(0)  # ssk prints nothing for a full day
if ticket == os.environ.get('FAIL_TICKET'):
    print(f'❌ {day} - Failed: 400 Bad Request')
    sys.exit(0)  # ssk still exits 0
tempo.setdefault(day, []).append([ticket, to_log])
json.dump(tempo, open(os.environ['TEMPO'], 'w'))
print(f'📋 Ticket: {ticket}\\n   {os.environ.get("TITLE", "")}')
print(f'✅ {day} - Logged {to_log:.1f}h')
'''


class CheckTest(unittest.TestCase):
    def expected(self, plan):
        return [(t, h, a[-1]) for _, t, h, a in check(plan)]

    def test_each_entry_logs_its_own_hours(self):
        self.assertEqual(self.expected({'2026-12-01': [['KEY-1', 3], ['KEY-2', 2], ['KEY-3', 3]]}),
                         [('KEY-1', 3, '3'), ('KEY-2', 2, '2'), ('KEY-3', 3, '3')])

    def test_leave(self):
        cmds = check({'2026-12-01': [['OFF', 8]], '2026-12-02': [['OFF', 4], ['KEY-1', 4]]})
        self.assertEqual([(t, h) for _, t, h, _ in cmds], [('OFF', 8), ('OFF', 4), ('KEY-1', 4)])
        self.assertIn('--off', cmds[0][3])
        self.assertNotIn('--ticket', cmds[0][3])

    def test_partially_filled_day(self):
        self.assertEqual(self.expected({'2026-12-01': [['LOGGED', 3], ['KEY-1', 5]]}), [('KEY-1', 5, '5')])

    def test_fractional_hours_already_logged_cap_the_last_entry(self):
        self.assertEqual(self.expected({'2026-12-01': [['LOGGED', 2.5], ['KEY-1', 3], ['KEY-2', 3]]}),
                         [('KEY-1', 3, '3'), ('KEY-2', 2.5, '3')])

    def test_full_day_already_logged(self):
        self.assertEqual(check({'2026-12-01': [['LOGGED', 8]]}), [])

    def test_rejects_bad_plans(self):
        for plan in ({'2026-12-01': [['KEY-1', 7]]},                        # 7h
                     {'2026-12-01': [['KEY-1', 5], ['KEY-2', 5]]},          # 10h
                     {'2026-12-01': [['KEY-1', 8], ['KEY-2', 1]]},          # 9h
                     {'2026-12-01': [['LOGGED', 2.5], ['KEY-1', 5]]},       # 7.5h
                     {'2026-12-01': [['LOGGED', 2.5], ['KEY-1', 6], ['KEY-2', 1]]},  # capped entry not last
                     {'2026-12-01': [['LOGGED', 8], ['KEY-1', 1]]},
                     {'2026-12-01': [['KEY-1', 4], ['LOGGED', 4]]},         # LOGGED not first
                     {'2026-12-01': [['LOGGED', 9]]},
                     {'2026-12-01': [['LOGGED', True], ['KEY-1', 7]]},
                     {'2026-12-01': [['KEY-1', 7.5], ['KEY-2', 0.5]]},      # ssk takes whole hours
                     {'2026-12-01': [['KEY-1', True], ['KEY-2', 7]]},
                     {'2026-12-01': [['KEY-1', 0], ['KEY-2', 8]]},
                     {'2026-12-01': [['KEY-1; rm -rf ~', 8]]},
                     {'2026-12-01': [['key-1', 8]]},
                     {'2026-12-01 --off': [['KEY-1', 8]]},
                     {'20261201': [['KEY-1', 8]]},                          # date aliases
                     {'2026-W49-2': [['KEY-1', 8]]},
                     {'2026-12-01': [['LOGGED', 0.5], ['KEY-1', 4], ['OFF', 4]]},  # leave cut to 3.5h
                     {'2026-12-05': [['KEY-1', 8]]},                        # Saturday
                     {'2026-12-01': []},
                     {'2026-12-01': [['KEY-1']]},
                     []):
            with self.assertRaises(ValueError, msg=plan):
                check(plan)


class RunTest(unittest.TestCase):
    def run_plan(self, plan, tempo=None, raw=None, **env):
        """Run log_plan.py --run against the fake ssk; return (result, ssk calls, Tempo after)."""
        with tempfile.TemporaryDirectory() as d:
            ssk, calls, state, path = (Path(d, n) for n in ('ssk', 'calls', 'tempo.json', 'plan.json'))
            ssk.write_text(FAKE_SSK)
            ssk.chmod(ssk.stat().st_mode | stat.S_IEXEC)
            state.write_text(json.dumps(tempo or {}))
            path.write_text(raw if raw is not None else json.dumps(plan))
            out = subprocess.run([sys.executable, SCRIPT, path, '--run'], capture_output=True, text=True,
                                 env={**os.environ, 'SSK': str(ssk), 'CALLS': str(calls), 'TEMPO': str(state), **env})
            return out, calls.read_text().splitlines() if calls.exists() else [], json.loads(state.read_text())

    def assertLogged(self, plan, want, tempo=None):
        out, _, after = self.run_plan(plan, tempo)
        self.assertEqual(out.returncode, 0, out.stderr)
        self.assertEqual(after, want)
        return out

    def test_full_day_on_one_ticket(self):
        self.assertLogged({'2026-12-01': [['KEY-1', 8]]}, {'2026-12-01': [['KEY-1', 8]]})

    def test_day_split_across_tickets(self):
        plan = {'2026-12-01': [['KEY-1', 2], ['KEY-2', 2], ['KEY-3', 1], ['KEY-4', 2], ['KEY-5', 1]]}
        self.assertLogged(plan, {'2026-12-01': plan['2026-12-01']})

    def test_full_day_of_leave(self):
        self.assertLogged({'2026-12-24': [['OFF', 8]]}, {'2026-12-24': [['TOT-1', 8]]})

    def test_half_day_of_leave(self):
        self.assertLogged({'2026-12-23': [['OFF', 4], ['KEY-1', 4]]}, {'2026-12-23': [['TOT-1', 4], ['KEY-1', 4]]})

    def test_partially_filled_day(self):
        self.assertLogged({'2026-12-01': [['LOGGED', 3], ['KEY-1', 2], ['KEY-2', 3]]},
                          {'2026-12-01': [['OLD-1', 3], ['KEY-1', 2], ['KEY-2', 3]]},
                          tempo={'2026-12-01': [['OLD-1', 3]]})

    def test_fractional_hours_already_logged(self):
        self.assertLogged({'2026-12-01': [['LOGGED', 2.5], ['KEY-1', 3], ['KEY-2', 3]]},
                          {'2026-12-01': [['OLD-1', 2.5], ['KEY-1', 3], ['KEY-2', 2.5]]},
                          tempo={'2026-12-01': [['OLD-1', 2.5]]})

    def test_rounded_hours_already_logged(self):
        # Tempo holds 33 min, shown by ssk as 0.6h: KEY-2 gets 3.45h, printed 3.5h.
        self.assertLogged({'2026-12-01': [['LOGGED', 0.6], ['KEY-1', 4], ['KEY-2', 4]]},
                          {'2026-12-01': [['OLD-1', 0.55], ['KEY-1', 4], ['KEY-2', 3.45]]},
                          tempo={'2026-12-01': [['OLD-1', 0.55]]})

    def test_almost_whole_hours_already_logged(self):
        # Tempo holds about 1h58, shown by ssk as 2.0h: LOGGED 1.9, the last entry rounded up fills the day.
        self.assertLogged({'2026-12-01': [['LOGGED', 1.9], ['KEY-1', 7]]},
                          {'2026-12-01': [['OLD-1', 1.96875], ['KEY-1', 6.03125]]},
                          tempo={'2026-12-01': [['OLD-1', 1.96875]]})

    def test_cross_in_a_ticket_title_is_not_a_failure(self):
        out, _, _ = self.run_plan({'2026-12-01': [['KEY-1', 4], ['KEY-2', 4]]}, TITLE='❌ Broken login')
        self.assertEqual(out.returncode, 0, out.stderr)

    def test_several_days_and_ticket_totals(self):
        out = self.assertLogged({'2026-12-01': [['KEY-1', 5], ['KEY-2', 3]], '2026-12-02': [['KEY-1', 8]]},
                                {'2026-12-01': [['KEY-1', 5], ['KEY-2', 3]], '2026-12-02': [['KEY-1', 8]]})
        self.assertIn('3 of 3 entries logged, 16h', out.stdout)
        self.assertIn('KEY-1 13h', out.stdout)

    def test_stops_at_the_first_failure(self):
        out, calls, after = self.run_plan({'2026-12-02': [['OFF', 4], ['KEY-1', 4]]}, FAIL_TICKET='TOT-1')
        self.assertEqual(out.returncode, 1)
        self.assertEqual(len(calls), 1)  # KEY-1 is never logged after the leave failed
        self.assertEqual(after, {})
        self.assertIn('STOP 2026-12-02 OFF 4h', out.stderr)

    def test_stops_on_a_day_already_full(self):
        out, calls, after = self.run_plan({'2026-12-01': [['KEY-1', 8]], '2026-12-02': [['KEY-2', 8]]},
                                          tempo={'2026-12-01': [['OLD-1', 8]]})
        self.assertEqual(out.returncode, 1)
        self.assertEqual(len(calls), 1)  # nothing logged, so 12-02 is not reached
        self.assertEqual(after, {'2026-12-01': [['OLD-1', 8]]})

    def test_stop_lists_a_capped_entry(self):
        # Tempo holds 3h, the plan says 2h: the last entry gets 2h instead of 3h.
        out, _, after = self.run_plan({'2026-12-01': [['KEY-1', 8]], '2026-12-02': [['LOGGED', 2], ['KEY-2', 3], ['KEY-3', 3]]},
                                      tempo={'2026-12-02': [['OLD-1', 3]]})
        self.assertEqual(out.returncode, 1)
        self.assertEqual(after['2026-12-02'], [['OLD-1', 3], ['KEY-2', 3], ['KEY-3', 2]])
        self.assertIn('Logged before the stop (3 of 3 entries)', out.stderr)
        self.assertIn('2026-12-02 KEY-3 2h (planned 3h)', out.stderr)

    def test_stops_when_ssk_fails(self):
        out, _, _ = self.run_plan({'2026-12-01': [['KEY-1', 8]], '2026-12-02': [['KEY-1', 8]]}, SSK='/bin/false')
        self.assertEqual(out.returncode, 1)
        self.assertIn('Logged before the stop (0 of 2 entries)', out.stderr)

    def test_invalid_plan_logs_nothing(self):
        for raw in ('{"2026-12-01": [["KEY-1", 8]], "2026-12-01": [["KEY-2", 8]]}',  # day twice
                    '{"2026-12-01": [["KEY-1", 8]], "2026-12-02": [["KEY-2", 7]]}'):  # 2nd day wrong
            out, calls, _ = self.run_plan(None, raw=raw)
            self.assertEqual(out.returncode, 1, raw)
            self.assertIn('Invalid plan', out.stderr)
            self.assertEqual(calls, [])


if __name__ == '__main__':
    unittest.main()
