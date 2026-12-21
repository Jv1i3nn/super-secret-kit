#!/usr/bin/env python3
"""Run: python3 -m unittest skills/monthly-timesheet/scripts/test_log_plan.py"""
import json, os, stat, subprocess, sys, tempfile, unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))
from log_plan import check

SCRIPT = Path(__file__).parent / 'log_plan.py'
# Fake ssk: answers "Logged Nh" with the requested hours, or fails on the leave ticket.
FAKE_SSK = '''#!/bin/sh
echo "$@" >> "$CALLS"
case " $* " in *" --off "*) [ -n "$FAIL_OFF" ] && { echo "❌ 02/12/2026 - Failed: 400"; exit 0; } ;; esac
for a; do h=$a; done
echo "✅ 01/12/2026 - Logged $h.0h"
'''


class CheckTest(unittest.TestCase):
    def test_each_entry_logs_its_own_hours(self):
        plan = {'2026-12-01': [['KEY-1', 3], ['KEY-2', 2], ['KEY-3', 3]],
                '2026-12-02': [['LOGGED', 3], ['OFF', 4], ['KEY-1', 1]]}
        self.assertEqual([(t, h, a[-1]) for _, t, h, a in check(plan)],
                         [('KEY-1', 3, '3'), ('KEY-2', 2, '2'), ('KEY-3', 3, '3'),
                          ('OFF', 4, '4'), ('KEY-1', 1, '1')])
        self.assertIn('--off', check(plan)[3][3])

    def test_rejects_bad_plans(self):
        for plan in ({'2026-12-01': [['KEY-1', 7]]},
                     {'2026-12-01': [['KEY-1', 7.5], ['KEY-2', 0.5]]},
                     {'2026-12-01': [['KEY-1; rm -rf ~', 8]]},
                     {'2026-12-01 --off': [['KEY-1', 8]]},
                     {'2026-12-05': [['KEY-1', 8]]},
                     {'2026-12-01': [['KEY-1', True], ['KEY-2', 7]]}):
            with self.assertRaises(ValueError, msg=plan):
                check(plan)


class RunTest(unittest.TestCase):
    def run_plan(self, plan, **env):
        with tempfile.TemporaryDirectory() as d:
            ssk, calls, path = Path(d, 'ssk'), Path(d, 'calls'), Path(d, 'plan.json')
            ssk.write_text(FAKE_SSK)
            ssk.chmod(ssk.stat().st_mode | stat.S_IEXEC)
            path.write_text(json.dumps(plan))
            out = subprocess.run([sys.executable, SCRIPT, path, '--run'], capture_output=True, text=True,
                                 env={**os.environ, 'SSK': str(ssk), 'CALLS': str(calls), **env})
            return out, calls.read_text().splitlines() if calls.exists() else []

    def test_stops_at_the_first_failure(self):
        out, calls = self.run_plan({'2026-12-02': [['OFF', 4], ['KEY-1', 4]]}, FAIL_OFF='1')
        self.assertEqual(out.returncode, 1)
        self.assertEqual(len(calls), 1)  # KEY-1 is never logged after the leave failed
        self.assertIn('STOP 2026-12-02 OFF 4h', out.stderr)

    def test_logs_every_entry(self):
        out, calls = self.run_plan({'2026-12-01': [['KEY-1', 3], ['KEY-2', 5]]})
        self.assertEqual(out.returncode, 0, out.stderr)
        self.assertEqual([c.split()[-1] for c in calls], ['3', '5'])


if __name__ == '__main__':
    unittest.main()
