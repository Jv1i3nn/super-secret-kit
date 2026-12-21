#!/usr/bin/env python3
"""Run: python3 -m unittest skills/monthly-timesheet/scripts/test_log_plan.py"""
import json, math, os, stat, subprocess, sys, tempfile, unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from log_plan import check, logged_hours

SCRIPT = Path(__file__).parent / 'log_plan.py'


def ssk_logtime(spent, hours):
    """What `ssk logtime --hours N` logs and prints on a day with `spent` seconds:
    it adds N hours capped at 8h (calculateTimeToLog), in whole seconds, and prints
    float64(seconds)/3600 with %.1f. A full day prints nothing."""
    to_log = min(hours * 3600, 8 * 3600 - spent)
    return (to_log, f'✅ 01/12/2026 - Logged {to_log / 3600:.1f}h\n') if to_log > 0 else (0, '')


def shown(spent):
    """Hours already logged as the ssk preview shows them, as they go in the plan."""
    return spent // 3600 if spent % 3600 == 0 else float(f'{spent / 3600:.1f}')


# Fake ssk built on ssk_logtime. Tempo worklogs are kept per day in $TEMPO
# (JSON, seconds). FAIL_TICKET makes the POST of that ticket fail; TITLE is
# printed as the ticket summary, like ssk does.
FAKE_SSK = '''#!/usr/bin/env python3
import json, os, sys
sys.path.insert(0, os.environ['TESTS'])
from test_log_plan import ssk_logtime
args = sys.argv[1:]
with open(os.environ['CALLS'], 'a') as f:
    f.write(' '.join(args) + '\\n')
day, hours = args[args.index('--day') + 1], int(args[args.index('--hours') + 1])
ticket = 'TOT-1' if '--off' in args else args[args.index('--ticket') + 1]
tempo = json.load(open(os.environ['TEMPO']))
print('📋 Ticket: ' + ticket + '\\n   ' + os.environ.get('TITLE', ''))
to_log, out = ssk_logtime(sum(s for _, s in tempo.get(day, [])), hours)
if to_log and ticket == os.environ.get('FAIL_TICKET'):
    print('❌ 01/12/2026 - Failed: 400 Bad Request')
    sys.exit(0)  # ssk still exits 0
if to_log:
    tempo.setdefault(day, []).append([ticket, to_log])
    json.dump(tempo, open(os.environ['TEMPO'], 'w'))
print(out, end='')
'''


def secs(day):
    return [[t, round(h * 3600)] for t, h in day]


class CheckTest(unittest.TestCase):
    def expected(self, plan):
        return [(t, h, fill, a[-1]) for _, t, h, fill, a in check(plan)]

    def test_each_entry_logs_its_own_hours(self):
        self.assertEqual(self.expected({'2026-12-01': [['KEY-1', 3], ['KEY-2', 2], ['KEY-3', 3]]}),
                         [('KEY-1', 3, False, '3'), ('KEY-2', 2, False, '2'), ('KEY-3', 3, False, '3')])

    def test_leave(self):
        cmds = check({'2026-12-01': [['OFF', 8]], '2026-12-02': [['OFF', 4], ['KEY-1', 4]]})
        self.assertEqual([(t, h) for _, t, h, _, _ in cmds], [('OFF', 8), ('OFF', 4), ('KEY-1', 4)])
        self.assertIn('--off', cmds[0][4])
        self.assertNotIn('--ticket', cmds[0][4])

    def test_whole_hours_already_logged(self):
        self.assertEqual(self.expected({'2026-12-01': [['LOGGED', 3], ['KEY-1', 5]]}), [('KEY-1', 5, False, '5')])

    def test_rounded_hours_already_logged_fill_with_the_last_entry(self):
        for logged in (2.5, 2.0):
            self.assertEqual(self.expected({'2026-12-01': [['LOGGED', logged], ['KEY-1', 3], ['KEY-2', 3]]}),
                             [('KEY-1', 3, False, '3'), ('KEY-2', 3, True, '8')])

    def test_rejects_bad_plans(self):
        for plan in ({'2026-12-01': [['KEY-1', 7]]},                        # 7h
                     {'2026-12-01': [['KEY-1', 5], ['KEY-2', 5]]},          # 10h
                     {'2026-12-01': [['KEY-1', 8], ['KEY-2', 1]]},          # 9h
                     {'2026-12-01': [['LOGGED', 3], ['KEY-1', 4]]},         # 7h
                     {'2026-12-01': [['LOGGED', 2.5], ['KEY-1', 5]]},       # 7.5h
                     {'2026-12-01': [['LOGGED', 2.0], ['KEY-1', 3], ['KEY-2', 5]]},  # 10h
                     {'2026-12-01': [['LOGGED', 0], ['KEY-1', 8]]},
                     {'2026-12-01': [['LOGGED', 2.5], ['KEY-1', 6], ['KEY-2', 1]]},  # KEY-1 would be capped
                     {'2026-12-01': [['LOGGED', 0.5], ['KEY-1', 4], ['OFF', 4]]},    # leave cut to 3.5h
                     {'2026-12-01': [['LOGGED', 2.5]]},                     # nothing fills the day
                     {'2026-12-01': [['LOGGED', 8]]},                       # full: leave it out
                     {'2026-12-01': [['KEY-1', 4], ['LOGGED', 4]]},         # LOGGED not first
                     {'2026-12-01': [['LOGGED', True], ['KEY-1', 7]]},
                     {'2026-12-01': [['KEY-1', 7.5], ['KEY-2', 0.5]]},      # ssk takes whole hours
                     {'2026-12-01': [['KEY-1', True], ['KEY-2', 7]]},
                     {'2026-12-01': [['KEY-1', 0], ['KEY-2', 8]]},
                     {'2026-12-01': [['KEY-1; rm -rf ~', 8]]},
                     {'2026-12-01': [['key-1', 8]]},
                     {'2026-12-01 --off': [['KEY-1', 8]]},
                     {'20261201': [['KEY-1', 8]]},                          # date aliases
                     {'2026-W49-2': [['KEY-1', 8]]},
                     {'2026-12-05': [['KEY-1', 8]]},                        # Saturday
                     {'2026-12-01': []},
                     {'2026-12-01': [['KEY-1']]},
                     []):
            with self.assertRaises(ValueError, msg=plan):
                check(plan)

    def test_every_minute_already_logged(self):
        """For each minute from 1 to 7h59 already in Tempo, the plan written from the
        ssk preview passes, every entry is accepted, and the day ends at exactly 8h."""
        for minutes in range(1, 480):
            spent = minutes * 60
            logged = shown(spent)
            left = 8 - logged  # what the preview suggests is left
            plan = [['LOGGED', logged]]
            if left > 2:
                plan.append(['KEY-1', 1])
                left -= 1
            plan.append(['KEY-2', max(1, math.ceil(left - 1e-9))])
            with self.subTest(minutes=minutes, plan=plan):
                for _, _, hours, fill, args in check({'2026-12-01': plan}):
                    to_log, out = ssk_logtime(spent, int(args[-1]))
                    self.assertIsNotNone(logged_hours(out, 0, hours, fill), out)
                    spent += to_log
                self.assertEqual(spent, 8 * 3600)


class RunTest(unittest.TestCase):
    def run_plan(self, plan, tempo=None, raw=None, **env):
        """Run log_plan.py --run against the fake ssk; return (result, ssk calls, Tempo after in seconds)."""
        with tempfile.TemporaryDirectory() as d:
            ssk, calls, state, path = (Path(d, n) for n in ('ssk', 'calls', 'tempo.json', 'plan.json'))
            ssk.write_text(FAKE_SSK)
            ssk.chmod(ssk.stat().st_mode | stat.S_IEXEC)
            state.write_text(json.dumps({k: secs(v) for k, v in (tempo or {}).items()}))
            path.write_text(raw if raw is not None else json.dumps(plan))
            out = subprocess.run([sys.executable, SCRIPT, path, '--run'], capture_output=True, text=True,
                                 env={**os.environ, 'SSK': str(ssk), 'CALLS': str(calls), 'TEMPO': str(state),
                                      'TESTS': str(Path(__file__).parent), 'PYTHONDONTWRITEBYTECODE': '1', **env})
            return out, calls.read_text().splitlines() if calls.exists() else [], json.loads(state.read_text())

    def assertLogged(self, plan, want, tempo=None):
        out, _, after = self.run_plan(plan, tempo)
        self.assertEqual(out.returncode, 0, out.stderr)
        self.assertEqual(after, {k: secs(v) for k, v in want.items()})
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

    def test_whole_hours_already_logged(self):
        self.assertLogged({'2026-12-01': [['LOGGED', 3], ['KEY-1', 2], ['KEY-2', 3]]},
                          {'2026-12-01': [['OLD-1', 3], ['KEY-1', 2], ['KEY-2', 3]]},
                          tempo={'2026-12-01': [['OLD-1', 3]]})

    def test_fractional_hours_already_logged(self):
        self.assertLogged({'2026-12-01': [['LOGGED', 2.5], ['KEY-1', 3], ['KEY-2', 3]]},
                          {'2026-12-01': [['OLD-1', 2.5], ['KEY-1', 3], ['KEY-2', 2.5]]},
                          tempo={'2026-12-01': [['OLD-1', 2.5]]})

    def test_almost_whole_hours_already_logged(self):
        # 1h58 is shown as 2.0h: the last entry fills the remaining 3h02.
        self.assertLogged({'2026-12-01': [['LOGGED', 2.0], ['KEY-1', 3], ['KEY-2', 3]]},
                          {'2026-12-01': [['OLD-1', 118 / 60], ['KEY-1', 3], ['KEY-2', 182 / 60]]},
                          tempo={'2026-12-01': [['OLD-1', 118 / 60]]})

    def test_leave_with_hours_already_logged(self):
        self.assertLogged({'2026-12-01': [['LOGGED', 0.5], ['OFF', 4], ['KEY-1', 4]]},
                          {'2026-12-01': [['OLD-1', 0.5], ['TOT-1', 4], ['KEY-1', 3.5]]},
                          tempo={'2026-12-01': [['OLD-1', 0.5]]})

    def test_several_days_and_ticket_totals(self):
        out = self.assertLogged({'2026-12-01': [['KEY-1', 5], ['KEY-2', 3]], '2026-12-02': [['KEY-1', 8]]},
                                {'2026-12-01': [['KEY-1', 5], ['KEY-2', 3]], '2026-12-02': [['KEY-1', 8]]})
        self.assertIn('3 of 3 entries logged, 16h', out.stdout)
        self.assertIn('KEY-1 13h', out.stdout)

    def test_cross_in_a_ticket_title_is_not_a_failure(self):
        out, _, _ = self.run_plan({'2026-12-01': [['KEY-1', 4], ['KEY-2', 4]]}, TITLE='❌ Broken login')
        self.assertEqual(out.returncode, 0, out.stderr)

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
        self.assertEqual(after, {'2026-12-01': secs([['OLD-1', 8]])})

    def test_stop_lists_a_capped_entry(self):
        # Tempo holds 3h, the plan says 2h: the last entry gets 2h instead of 3h.
        out, _, after = self.run_plan({'2026-12-01': [['KEY-1', 8]], '2026-12-02': [['LOGGED', 2], ['KEY-2', 3], ['KEY-3', 3]]},
                                      tempo={'2026-12-02': [['OLD-1', 3]]})
        self.assertEqual(out.returncode, 1)
        self.assertEqual(after['2026-12-02'], secs([['OLD-1', 3], ['KEY-2', 3], ['KEY-3', 2]]))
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
