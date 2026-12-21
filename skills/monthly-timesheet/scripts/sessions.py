#!/usr/bin/env python3
"""Per-day summary of Claude Code sessions (all projects) between FROM and TO (YYYY-MM-DD, inclusive).

For each day and session: time span, project, branches, Jira keys seen, first prompts.
Times are shown in TZ (default Europe/Paris)."""
import collections, glob, json, os, re, sys
from datetime import date, datetime
from zoneinfo import ZoneInfo

TZ = ZoneInfo(os.environ.get('TZ') or 'Europe/Paris')
TK = re.compile(r'\b[A-Z][A-Z0-9]+-\d+\b')  # Jira keys
HOME_PREFIX = os.path.expanduser('~').replace('/', '-')
start, end = (date.fromisoformat(a) for a in sys.argv[1:3])
days = collections.defaultdict(list)

for f in glob.glob(os.path.expanduser('~/.claude/projects/*/*.jsonl')):
    if datetime.fromtimestamp(os.path.getmtime(f)).date() < start:
        continue
    proj = f.split('/')[-2].replace(HOME_PREFIX + '-Projects-', '').replace(HOME_PREFIX + '-', '')
    per = collections.defaultdict(lambda: {'n': 0, 'first': None, 'last': None, 'br': set(),
                                            'tk': collections.Counter(), 'prompts': []})
    for line in open(f, errors='ignore'):
        try:
            o = json.loads(line)
        except ValueError:
            continue
        ts = o.get('timestamp')
        if not ts:
            continue
        t = datetime.fromisoformat(ts.replace('Z', '+00:00')).astimezone(TZ)
        if not start <= t.date() <= end:
            continue
        d = per[t.date()]
        d['first'] = min(d['first'] or t, t)
        d['last'] = max(d['last'] or t, t)
        if o.get('gitBranch'):
            d['br'].add(o['gitBranch'])
        content = o.get('message', {}).get('content') if isinstance(o.get('message'), dict) else None
        if o.get('type') == 'user' and not o.get('isMeta'):
            if isinstance(content, list):
                content = ' '.join(x.get('text', '') for x in content if isinstance(x, dict) and x.get('type') == 'text')
            if isinstance(content, str) and content.strip() and not content.startswith('<'):
                d['n'] += 1
                d['tk'].update(TK.findall(content))
                if len(d['prompts']) < 5:
                    d['prompts'].append(content.strip().replace('\n', ' ')[:220])
        elif o.get('type') == 'assistant' and isinstance(content, list):
            for x in content:
                if isinstance(x, dict) and x.get('type') == 'tool_use':
                    d['tk'].update(TK.findall(json.dumps(x.get('input'))))
    for day, d in per.items():
        if d['n']:
            days[day].append((d['first'], proj, os.path.basename(f)[:8], d))

for day in sorted(days):
    print(f"\n=== {day} {day.strftime('%a')}")
    for _, proj, sid, d in sorted(days[day], key=lambda x: x[0]):
        print(f"  [{d['first']:%H:%M}-{d['last']:%H:%M}] {proj} {sid} msgs={d['n']} "
              f"br={','.join(sorted(d['br']))} tk={dict(d['tk'].most_common(5))}")
        for p in d['prompts']:
            print('     >', p)
