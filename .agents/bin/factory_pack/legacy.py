"""factory_pack.legacy: the names from before the rename, the one place that holds them, for one release.

A project installed before the rename has the old skill folders, scripts, workflow, state folder and settings rules. `detect`
finds that layout, `busy` lists why a migration must not start, and `migrate` (run by `install.sh`, through
`factory-pack-migrate.py project`) moves the project to the new names, refusing with 73 while a board runs or a card
is mid-chain, 66 when the folders cannot be moved without guessing. `ensure` is every other verb's check: it refuses an
old-layout project (78) and an old variable (64), and lets `stop`, `install` and `onboard` through. Nothing else in the
pack knows an old name; the shim and its test are deleted one release later (tests/test_no_old_names.py enforces it).

  python3 factory-pack-migrate.py project <dir> | ensure <dir> <verb> | state-dir <dir> | worker-pattern | dispatcher-pattern | wave-pattern | normalize (stdin to stdout)
"""
import calendar
import fcntl
import importlib
import json
import os
import re
import shutil
import shlex
import sqlite3
import stat
import subprocess
import sys
import time

from factory_pack import paths

SKILLS = {'super-board': 'fp-board', 'super-build': 'fp-build', 'super-qa': 'fp-qa', 'super-review': 'fp-review',
          'super-collect': 'fp-collect'}
_STEMS = ('agents-md.py approval.py calibration.py card.sh codex-grade.py codex-lane.sh codex-wave.sh collect-state.py '
          'deps.sh env-check.sh gh-guard.sh github-read.py host.sh merge-gate.sh merge-policy.py pr-body.sh preflight.sh '
          'project-pids.sh project-verifier.py readme-sync.py run.sh settings.py setup.py skills-ready.py status.py stop.sh '
          'throttle.sh usage.sh verification-ready.py wave-plan.sh').split()
SCRIPTS = {'super-board-' + s: 'factory-pack-' + s for s in _STEMS}
SCRIPTS.update({'super-qa-file-bug.sh': 'factory-pack-file-bug.sh', 'super-review-file-refactor.sh': 'factory-pack-file-refactor.sh'})
WORKFLOW = {'super-board-wave.js': 'factory-pack-wave.js'}
STATE_DIR = '.claude/super-board'
NEW_STATE_DIR = '.claude/factory-pack'
USER_STATE_DIR = '.claude/super-board'
EVIDENCE_DIR = 'docs/super-board/runs'   # evidence a project's history holds; read for one release (paths.evidence_dirs)
WORKER_PATTERN = r'claude -p .*super-board run|super-board-codex-lane\.sh --config'
NEW_WORKER_PATTERN = r'factory-pack-codex-lane\.sh --config'
DISPATCHER_PATTERN = r'super-board-run\.sh'
HOSTS = ('.agents', '.claude', '.codex', '.opencode')
WAVE_STALE_SECONDS = 12 * 3600   # a workflow-wave.lock younger than this is a running board (it holds no pid)
OURS = re.compile(r'(?:super-board|factory-pack)-(?:autopilot|run|codex-lane|codex-wave)\.sh|(?:factory-pack|super-board)-codex-wave')
BUSY_STATES = ('building', 'qa', 'review', 'ready', 'merging')
# old operator variable -> new
ENV = {'SUPER_BOARD_' + n: 'FACTORY_PACK_' + n for n in
       'HOST SKILLS_HOME SKILLS_CATALOG TARBALL REPO REF PACK BIN RUN QUIET_NEXT'.split()}
ENV.update({'SUPER_QA_' + n: 'FP_QA_' + n for n in 'ALLOW_WEAK_BODY FORENSICS PROJECT_OWNER PROJECT_TITLE REPO TARGET_OPTION_NAME'.split()})
ENV['SUPER_REFINE_WT_ROOT'] = 'UI_REFINE_WT_ROOT'
ENV.update({'SB_' + n: 'FP_' + n for n in
            ('ALLOW_PROTECTED_PUSH PROTECTED_BRANCHES COLLECT_LOCK_TIMEOUT COLLECT_STATE_DIR GITHUB_READ_STRICT GITHUB_RETRY_DELAY '
             'RUNTIME_ARTIFACT_DIR RUNTIME_PROJECT RUNTIME_URL GH_GUARD_BUDGET_DEFAULT GH_GUARD_MIN_REMAINING_DEFAULT '
             'GH_GUARD_REST_MIN_REMAINING GH_GUARD_STATE_FILE GH_GUARD_SUBAGENT_BUDGET USAGE_FILE BASE_CHECK_CMD DEPS_CMD').split()})
# What the forge still holds in an old project's comments, issues and PR bodies: old spelling -> new, read by `normalize`.
MARKERS = ((re.compile(r'<!-- (/?)sb:'), r'<!-- \1fp:'),
           (re.compile(r'<!-- super-review:report -->'), '<!-- fp-review:report -->'),
           (re.compile(r'<!-- super-board:author-note'), '<!-- factory-pack:author-note'),
           (re.compile(r'<!-- super-(collect-fingerprint|collect-source|review-fingerprint|qa-meta)'), r'<!-- fp-\1'))
# label -> its description before the rename; Checks edits a label only while its description is still this text exactly
LABEL_DESCRIPTIONS = {
    'qa': 'Test what exists; skips Building (super-board)',
    'bug': 'Something is broken; built, tested, reviewed (super-board)',
    'feature': 'New behaviour; built, tested, reviewed (super-board)',
    'needs-you': 'Waiting for a person: review and merge, or `factory-pack approve` (super-board)',
    'human-gated': 'Requires a person; lanes will not run it (super-board)',
    'loop:in-build': 'A build lane has it (super-board)', 'loop:in-qa': 'A QA lane has it (super-board)',
    'loop:in-review': 'A review lane has it (super-board)',
    'loop:in-progress': 'Being worked on (super-build)', 'loop:halted': 'Paused by hand; lanes skip it (super-build)',
    'loop:rebuild-1': 'Sent back once (super-board)', 'loop:rebuild-2': 'Sent back twice (super-board)',
    'loop:rebuild-3': 'Sent back three times (super-board)', 'loop:rebase': 'Needs a rebase pass before merge (super-board)'}
OLD_LAYOUT = ('.claude/super-board', '.agents/skills/super-board', '.claude/skills/super-board')
ENSURE_SENTENCE = ('this project has the layout from before the rename: run `factory-pack install .`, commit what it lists '
                   'and merge it to the base branch')


class Refused(Exception):
    def __init__(self, code, message):
        super().__init__(message)
        self.code = code


def _skill_steps(root):
    """What `_skills` would do to the old skill folders under `root`: (host, old, new, step), step in link/rename/left.
    A host link goes only when it points into the pack's own .agents/skills; anything else is the user's."""
    for host in HOSTS:
        base = os.path.join(root, host, 'skills')
        if not os.path.isdir(base) or not _inside(root, base):
            continue
        for old, new in SKILLS.items():
            path, target = os.path.join(base, old), os.path.join(base, new)
            if not os.path.lexists(path):
                continue
            if host != '.agents' and os.path.islink(path):
                ours = os.path.realpath(path).startswith(os.path.realpath(os.path.join(root, '.agents', 'skills')) + os.sep)
                yield host, old, new, 'link' if ours else 'left-link'
            elif os.path.lexists(target):
                yield host, old, new, 'left-beside'
            elif host == '.agents' or (os.path.isdir(path) and _frontmatter_name(path) == old):
                yield host, old, new, 'rename'
            else:
                yield host, old, new, 'left-foreign'


def _read(root, name):
    try:
        return open(os.path.join(root, name)).read()
    except (OSError, UnicodeDecodeError):
        return None


def pending(root):
    """Every old item `migrate` would still change, each a short sentence: detection covers every step, so a run that
    stopped half way is found again by what is left, not by what moved first."""
    left = []
    if os.path.lexists(os.path.join(root, STATE_DIR)):
        left.append(STATE_DIR)
    left += ['%s/skills/%s' % (h, o) for h, o, _, step in _skill_steps(root) if step in ('link', 'rename')]
    for host in HOSTS:
        for group, names in (('bin', SCRIPTS), ('workflows', WORKFLOW)):
            base = os.path.join(root, host, group)
            if os.path.isdir(base) and _inside(root, base):
                left += ['%s/%s/%s' % (host, group, n) for n in sorted(names)
                         if os.path.islink(os.path.join(base, n)) or os.path.isfile(os.path.join(base, n))]
    text = _read(root, '.claude/settings.json')
    if text is not None and (_NAMES.search(text) or _SKILL_PATHS.search(text)):
        try:
            json.loads(text)
            left.append('.claude/settings.json')
        except ValueError:
            pass
    text = _read(root, 'AGENTS.md')
    if text is not None and re.search(r'(?m)^<!-- super-board:(begin|end)', text):
        left.append('AGENTS.md')
    text = _read(root, '.gitignore')
    if text is not None and any(line.startswith(STATE_DIR + '/') for line in text.split('\n')):
        left.append('.gitignore')
    return left


def detect(root):
    """Whether `root` holds anything from before the rename that `migrate` would still change."""
    return bool(pending(root))


def state_dir(root):
    """The state folder's path relative to `root`: the old one only while it alone exists."""
    old, new = (os.path.lexists(os.path.join(root, p)) for p in (STATE_DIR, NEW_STATE_DIR))
    return STATE_DIR if old and not new else NEW_STATE_DIR


def worker_pattern():
    return WORKER_PATTERN + '|' + NEW_WORKER_PATTERN


def old_env(environ=None):
    return sorted((name, new) for name, new in ENV.items() if name in (os.environ if environ is None else environ))


def normalize(text):
    """`text` with every old marker spelling in the new one; the same object when it holds none."""
    out = text
    for old, new in MARKERS:
        out = old.sub(new, out)
    return text if out == text else out


def normalize_deep(value):
    """`normalize` over every string in a JSON-like value (a lane input read from the forge)."""
    if isinstance(value, str):
        return normalize(value)
    if isinstance(value, list):
        return [normalize_deep(v) for v in value]
    if isinstance(value, dict):
        return {k: normalize_deep(v) for k, v in value.items()}
    return value


def evidence_dirs(config):
    """Every folder that holds the project's QA evidence: `paths.evidence_dir`, and for a board with no `paths.runs_dir`
    the folder from before the rename too (a project's history keeps its old evidence; new evidence goes to the first)."""
    first = paths.evidence_dir(config)
    return [first] if (config.get('paths') or {}).get('runs_dir') else [first, EVIDENCE_DIR]


def tree_is_old(tree):
    """Whether the tree a lane reads its skills from was cut before the rename: an old build skill and no new one."""
    folders = [os.path.join(tree, host, 'skills') for host in HOSTS]
    return any(os.path.isdir(os.path.join(f, 'super-build')) for f in folders) and not any(
        os.path.isdir(os.path.join(f, 'fp-build')) for f in folders)


def _live(pid):
    """Whether a process of that id exists (a probe, never a signal)."""
    try:
        os.getpgid(pid)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return pid > 0


def _pid(path):
    try:
        found = re.search(r'(?m)^(?:PID=)?([0-9]+)\s*$', open(path).read())
    except OSError:
        return None
    return int(found.group(1)) if found else None


def _ours_alive(pid):
    """A live process that is a pack supervisor, runner or wave (its command line says so): a stale pid file whose number
    was reused by another program does not count."""
    if not pid or not _live(pid):
        return False
    done = subprocess.run(['ps', '-o', 'command=', '-p', str(pid)], capture_output=True, text=True)
    return bool(OURS.search(done.stdout))


def _wave_lock_running(path):
    """`inflight/workflow-wave.lock` holds `SLUG=` and `STARTED=` and no pid: present and younger than WAVE_STALE_SECONDS."""
    try:
        text, mtime = open(path).read(), os.path.getmtime(path)
    except OSError:
        return False
    found = re.search(r'(?m)^STARTED=(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ)\s*$', text)
    started = calendar.timegm(time.strptime(found.group(1), '%Y-%m-%dT%H:%M:%SZ')) if found else mtime
    return time.time() - started < WAVE_STALE_SECONDS


def _listing(path, pattern='*'):
    import glob
    return sorted(glob.glob(os.path.join(path, pattern)))


def busy(root, pack):
    """The reasons a migration must not start, each a sentence (empty: it may)."""
    why, state = [], os.path.join(root, state_dir(root))
    script = os.path.join(pack, 'scripts', 'factory-pack-project-pids.sh')
    pattern = '|'.join((worker_pattern(), DISPATCHER_PATTERN, r'factory-pack-run\.sh'))
    found = subprocess.run(['bash', script, pattern, root], cwd=root, capture_output=True, text=True).stdout.split()
    if found:
        why.append('a runner or lane of this project is running (pid %s): `factory-pack stop` first' % ' '.join(found))
    for path in _listing(os.path.join(state, 'autopilot'), '*.pid'):
        if _ours_alive(_pid(path)):
            why.append('%s names a live supervisor or runner: `factory-pack autopilot uninstall` (launchd), or end that process, '
                       'then install again' % os.path.relpath(path, root))
    if _ours_alive(_pid(os.path.join(state, 'codex-wave.pid'))):
        why.append('%s names a live wave: `factory-pack stop` first' % os.path.relpath(os.path.join(state, 'codex-wave.pid'), root))
    lock = os.path.join(state, 'inflight', 'workflow-wave.lock')
    if _wave_lock_running(lock):
        why.append('%s is a wave started less than %d hours ago (the lock holds no pid): `factory-pack stop` first'
                   % (os.path.relpath(lock, root), WAVE_STALE_SECONDS // 3600))
    for config in _listing(os.path.join(state, 'configs'), '*.json'):
        slug = os.path.basename(config)[:-5]
        db = os.path.join(importlib.import_module('factory_pack.store').store_dir(root, slug), 'store.db')   # not at import: lanes load this file
        if not os.path.isfile(db):
            continue
        try:
            conn = sqlite3.connect('file:%s?mode=ro' % db, uri=True, timeout=5)
            marks = ','.join('?' * len(BUSY_STATES))
            count = conn.execute('SELECT COUNT(*) FROM card WHERE state IN (%s)' % marks, BUSY_STATES).fetchone()[0]
            conn.close()
        except sqlite3.Error as error:
            why.append('the board %s could not be read (%s): look at it before migrating' % (slug, error))
            continue
        if count:
            why.append('the board %s has %d card(s) mid-chain (%s): let them finish or park them' % (slug, count, ', '.join(BUSY_STATES)))
    for path in _listing(os.path.join(state, 'migrations'), '*.lock'):
        try:
            with open(path, 'rb') as handle:
                fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            why.append('%s is held: a board upgrade is running' % os.path.relpath(path, root))
        except OSError:
            continue
    return why


def _inside(root, path):
    real = os.path.realpath(path)
    return real == os.path.realpath(root) or real.startswith(os.path.realpath(root) + os.sep)


def _check_state(root):
    """66 when the state folders cannot be moved without guessing: a link, or both present with the new one not empty."""
    fd = paths.project_dir(root, ['.claude'])
    if fd is None:
        return
    try:
        modes = {}
        for name in ('super-board', 'factory-pack'):
            try:
                modes[name] = os.stat(name, dir_fd=fd, follow_symlinks=False).st_mode
            except FileNotFoundError:
                pass
        for name, mode in modes.items():
            if not stat.S_ISDIR(mode):
                raise Refused(66, '.claude/%s is a link or not a folder: remove it and install again' % name)
        if len(modes) == 2 and os.listdir(os.path.join(root, NEW_STATE_DIR)):
            raise Refused(66, '.claude/super-board and .claude/factory-pack both exist and the new one is not empty: '
                              'merge them by hand and install again')
    finally:
        os.close(fd)


def _move_state(root, say):
    fd = paths.project_dir(root, ['.claude'])
    if fd is None or not os.path.lexists(os.path.join(root, STATE_DIR)):
        return
    try:
        os.rename('super-board', 'factory-pack', src_dir_fd=fd, dst_dir_fd=fd)
    finally:
        os.close(fd)
    say('.claude/super-board → .claude/factory-pack')
    paths.remove(root, NEW_STATE_DIR + '/codex-wave.pid')   # busy() found it names no live wave
    folder = paths.project_dir(root, ['.claude', 'factory-pack', 'inflight'])
    if folder is not None:
        try:
            for name in os.listdir(folder):
                if name != 'workflow-wave.lock' and not stat.S_ISDIR(os.stat(name, dir_fd=folder, follow_symlinks=False).st_mode):
                    os.unlink(name, dir_fd=folder)   # a stale lock of a lane; the wave lock stays for the new layout's own stale check
        finally:
            os.close(folder)


def _backup(root, say):
    present = [n for n in ('.claude/settings.json', 'AGENTS.md', '.gitignore') if os.path.isfile(os.path.join(root, n))]
    if not present:
        return
    stamp = '%s-%d' % (time.strftime('%Y%m%dT%H%M%S'), os.getpid())   # one folder per run: a second run never writes over a first's copy
    os.close(paths.project_dir(root, ['.claude', 'factory-pack', 'backup', stamp], create=True))
    for name in present:
        shutil.copyfile(os.path.join(root, name), os.path.join(root, NEW_STATE_DIR, 'backup', stamp, os.path.basename(name)))
    say('backed up %s → .claude/factory-pack/backup/%s/' % (', '.join(present), stamp))


def _frontmatter_name(folder):
    try:
        found = re.search(r'(?m)^name:\s*(\S+)\s*$', open(os.path.join(folder, 'SKILL.md')).read(2000))
    except OSError:
        return None
    return found.group(1) if found else None


def _skills(root, say, left):
    for host, old, new, step in _skill_steps(root):
        path = os.path.join(root, host, 'skills', old)
        if step == 'link':
            os.unlink(path)
            say('%s/skills/%s link removed' % (host, old))
        elif step == 'rename':
            os.rename(path, os.path.join(root, host, 'skills', new))
            say('%s/skills/%s → %s' % (host, old, new))
        elif step == 'left-beside':
            left.append('%s/skills/%s: %s exists beside it' % (host, old, new))
        else:
            left.append('%s/skills/%s is not the pack\'s: left as it is' % (host, old))


def _scripts(root, say):
    names = {**SCRIPTS, **WORKFLOW}
    for host in HOSTS:
        for group in ('bin', 'workflows'):
            base = os.path.join(root, host, group)
            if not os.path.isdir(base) or not _inside(root, base):
                continue
            for name in sorted(names):
                path = os.path.join(base, name)
                if os.path.islink(path) or os.path.isfile(path):
                    os.unlink(path)
                    say('%s/%s/%s removed' % (host, group, name))


_NAMES = re.compile(r'(?<![\w.-])(' + '|'.join(re.escape(n) for n in sorted({**SCRIPTS, **WORKFLOW}, key=len, reverse=True))
                    + r')(?![\w-])|\.claude/super-board/')


_SKILL_PATHS = re.compile(r'(?<=/skills/)super-(board|build|qa|review|collect)(?=/)')   # allow rules under .claude/skills/super-*/scripts/


def _swap(text):
    text = _NAMES.sub(lambda m: {**SCRIPTS, **WORKFLOW}.get(m.group(1), '.claude/factory-pack/'), text)
    return _SKILL_PATHS.sub(lambda m: 'fp-' + m.group(1), text)


def _settings(root, say, left):
    path = os.path.join(root, '.claude', 'settings.json')
    if not os.path.isfile(path):
        return
    text = open(path).read()
    try:
        json.loads(text)
    except ValueError:
        left.append('.claude/settings.json is not valid JSON: left as it is')
        return
    fixed = _swap(text)
    if fixed != text:
        json.loads(fixed)
        open(path, 'w').write(fixed)
        say('.claude/settings.json: old script names in rules and hooks replaced')


def _agents_md(root, say):
    path = os.path.join(root, 'AGENTS.md')
    if os.path.isfile(path):
        text = open(path).read()
        fixed = re.sub(r'(?m)^<!-- super-board:(begin|end)', r'<!-- factory-pack:\1', text)
        if fixed != text:
            open(path, 'w').write(fixed)
            say('AGENTS.md: block markers renamed')


def _gitignore(root, say):
    path = os.path.join(root, '.gitignore')
    if not os.path.isfile(path):
        return
    lines, out = open(path).read().split('\n'), []
    for line in lines:
        if line.startswith(STATE_DIR + '/'):
            line = NEW_STATE_DIR + line[len(STATE_DIR):]
        out.append(line)
        twin = EVIDENCE_DIR.replace('super-board', 'factory-pack') + line[len(EVIDENCE_DIR):]
        if line.startswith(EVIDENCE_DIR + '/') and twin not in lines:
            out.append(twin)
    if out != lines:
        open(path, 'w').write('\n'.join(out))
        say('.gitignore: state and evidence lines follow the new names')


def _user(pack, user_home, say):
    base = os.path.join(user_home, '.claude')
    old, new = os.path.join(base, 'super-board', 'usage.json'), os.path.join(base, 'factory-pack', 'usage.json')
    if os.path.isfile(old) and not os.path.lexists(new):
        os.makedirs(os.path.dirname(new), exist_ok=True)
        os.rename(old, new)
        say('~/.claude/super-board/usage.json → ~/.claude/factory-pack/usage.json')
        try:
            os.rmdir(os.path.dirname(old))
        except OSError:
            pass
    old_path = os.path.join(pack, 'scripts', 'super-board-usage.sh')
    new_path = os.path.join(pack, 'scripts', 'factory-pack-usage.sh')
    settings = os.path.join(base, 'settings.json')
    try:
        command = json.load(open(settings)).get('statusLine', {}).get('command') or ''
    except (OSError, ValueError, AttributeError):
        return
    stamp = time.strftime('%Y%m%dT%H%M%S')
    targets = []
    if old_path in command:
        targets.append((settings, json.dumps(command)[1:-1], json.dumps(command.replace(old_path, new_path))[1:-1]))
    else:
        for token in shlex.split(command) if command else []:
            token = os.path.expanduser(token)
            if token.startswith(user_home) and os.path.isfile(token) and old_path in open(token, errors='replace').read():
                targets.append((token, old_path, new_path))
    for file, was, now in targets:
        shutil.copy2(file, '%s.bak-%s' % (file, stamp))
        text = open(file).read()
        open(file, 'w').write(text.replace(was, now))
        say('%s: the usage script path follows the new name (backup %s.bak-%s)' % (file, os.path.basename(file), stamp))


def migrate(root, pack, user_home=None, out=print):
    """Move the project at `root` to the new names; returns the exit code (0, 66, 73, 1 when interrupted)."""
    root, user_home = os.path.realpath(root), user_home or os.path.expanduser('~')
    try:
        _check_state(root)
    except (Refused, paths.Planted) as why:
        out('🛑 %s' % why)
        return getattr(why, 'code', 66)
    reasons = busy(root, pack)
    if reasons:
        out('🛑 not migrating: the board is not idle')
        for reason in reasons:
            out('   - ' + reason)
        return 73
    done, left = [], []
    out('🔁 moving this project to the factory-pack names')
    say = lambda line: (done.append(line), out('   ✓ ' + line))
    try:
        _move_state(root, say)
        _backup(root, say)
        _skills(root, say, left)
        _scripts(root, say)
        _settings(root, say, left)
        _agents_md(root, say)
        _gitignore(root, say)
        _user(pack, user_home, say)
    except paths.Planted as why:
        out('🛑 %s' % why)
        return 66
    except OSError as why:
        out('🛑 stopped half way (%s): fix that and run `factory-pack install .` again; it carries on where it stopped' % why)
        return 1
    for line in left:
        out('   ! ' + line)
    for config in _listing(os.path.join(root, NEW_STATE_DIR, 'configs'), '*.json'):
        if EVIDENCE_DIR in (_read(root, os.path.relpath(config, root)) or ''):
            out('   ! %s names %s as its evidence folder: left as it is (an explicit paths.runs_dir is the board\'s own; '
                'that folder keeps being read)' % (os.path.relpath(config, root), EVIDENCE_DIR))
    remaining = pending(root)
    if remaining:
        out('🛑 still old after the move: %s; fix that and run `factory-pack install .` again' % ', '.join(remaining))
        return 1
    out('📌 commit what changed and merge it to the base branch: .agents/ .claude/ AGENTS.md .gitignore '
        '(`git add -A .agents .claude AGENTS.md .gitignore`)')
    return 0


def ensure(root, verb, environ=None):
    """The check every verb but `install` runs: (exit code, sentence). `verb` may carry its first argument
    ("autopilot stop"). `stop` is never refused for an old variable: it is how a board ends."""
    words = verb.split()
    first = words[0] if words else ''
    old = [] if first == 'stop' else old_env(environ)
    if old:
        return 64, '; '.join('%s is no longer read: set %s' % pair for pair in old)
    if first in ('stop', 'install', 'onboard') or (first == 'autopilot' and words[1:2] in (['stop'], ['uninstall'])):
        return 0, ''
    if not detect(root):
        return 0, ''
    return 78, ENSURE_SENTENCE


def main(argv):
    command, args = (argv[:1] or [''])[0], argv[1:]
    if command == 'project' and len(args) == 1:
        if not detect(args[0]):
            return 0
        return migrate(args[0], os.path.dirname(os.path.dirname(os.path.dirname(os.path.realpath(__file__)))))
    if command == 'ensure' and len(args) == 2:
        code, sentence = ensure(args[0], args[1])
        if sentence:
            print('factory-pack: ' + sentence, file=sys.stderr)
        return code
    if command == 'state-dir' and len(args) == 1:
        print(state_dir(args[0]))
        return 0
    if command == 'worker-pattern' and not args:
        print(worker_pattern())
        return 0
    if command == 'dispatcher-pattern' and not args:
        print(DISPATCHER_PATTERN + r'|factory-pack-run\.sh')
        return 0
    if command == 'normalize' and not args:
        sys.stdout.write(normalize(sys.stdin.read()))
        return 0
    if command == 'wave-pattern' and not args:
        print('factory-pack-codex-wave|super-board-codex-wave')
        return 0
    print(__doc__.splitlines()[-1], file=sys.stderr)
    return 64
