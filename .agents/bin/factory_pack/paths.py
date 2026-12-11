"""factory_pack.paths: where the pack keeps its private state, the one place that says so.

`home()` is `$FACTORY_PACK_HOME`, else `~/.factory-pack`: the folder every board's store, lane inputs, accounts and
autopilot state live under, and the one no lane can read or write. `work_root()` is its lane-readable sibling and
`scratch_root()` the host-only scratch folder inside it. Shell reaches the home through
`python3 -m factory_pack.paths home` (cwd or PYTHONPATH = the scripts folder).

A lane can write the project, so the host reaches a folder in it only through `project_dir`: every part is opened from
its parent's descriptor without following a link, and a part that is a link or not a folder stops the caller with a
sentence (Planted). `lane_worktrees(root)` makes the project's `.claude/worktrees` (where the lanes' worktrees live) and
its `.gitignore` (created only when absent, never through a link) that way; `remove(root, path)` deletes a host marker
the same way (`factory-pack-stop.sh`: the workflow wave lock and the Codex wave pid marker). Shell: `python3 -I -c` with
this folder on sys.path, `worktrees <root>` or `remove <root> <path>...`: exit 66 and the sentence when a part is a link
or not a folder. `real_dir(root, path)` (shell: `dir <root> <path>`, exit 0 a real folder, 1 missing, 66 a link or not
a folder) is the check before host git acts in a lane worktree. The project a host session acts on is
git_env.session_root.
"""
import os
import stat
import sys

WORKTREES = ('.claude', 'worktrees')


class Planted(Exception):
    """A path the runner writes in the project is a link or not what it must be: the run stops, nothing is written."""


def project_dir(root, parts, create=False):
    """A descriptor of `<root>/<parts...>`, each part opened from its parent's descriptor without following a link
    (with `create`, each missing part is made first); the caller closes it. None when a part is missing (and not
    created). Raises Planted when a part is a link or not a folder."""
    folder = os.open(root, os.O_RDONLY | os.O_DIRECTORY)
    try:
        for depth, part in enumerate(parts):
            if create:
                try:
                    os.mkdir(part, 0o755, dir_fd=folder)
                except FileExistsError:
                    pass
            try:
                inner = os.open(part, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=folder)
            except OSError as error:
                if isinstance(error, FileNotFoundError) and not create:
                    os.close(folder)
                    return None
                raise Planted('%s in the project is a link or not a folder: the host writes nothing through it; '
                              'remove it and start again' % '/'.join(parts[:depth + 1])) from None
            os.close(folder)
            folder = inner
    except BaseException:
        os.close(folder)
        raise
    return folder


def real_dir(root, path):
    """Whether `<root>/<path>` (a relative path) is a real folder, every part reached through `project_dir`: True, or
    False when a part is missing. Raises Planted when a part is a link or not a folder. Host git that acts in a
    folder a lane can write (a lane worktree) asks this first, and never runs through a link."""
    folder = project_dir(root, [part for part in path.split('/') if part])
    if folder is None:
        return False
    os.close(folder)
    return True


def remove(root, path):
    """Delete the file `<root>/<path>` (a relative path), reaching its folder through `project_dir`: a missing file or
    folder is nothing to do. Raises Planted when a folder on the way is a link or not a folder."""
    *parts, name = path.split('/')
    folder = project_dir(root, parts)
    if folder is None:
        return
    try:
        os.unlink(name, dir_fd=folder)
    except FileNotFoundError:
        pass
    finally:
        os.close(folder)


def lane_worktrees(root):
    """Make `<root>/.claude/worktrees` a real folder (each missing part created) holding a `.gitignore` of `*`, never
    through a link; return its path. Raises Planted when `.claude` or `.claude/worktrees` is a link or not a folder, or
    the `.gitignore` is a link or not a regular file (an existing regular one is kept as it is)."""
    folder = project_dir(root, WORKTREES, create=True)
    try:
        try:
            out = os.open('.gitignore', os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o644, dir_fd=folder)
        except FileExistsError:
            st = os.stat('.gitignore', dir_fd=folder, follow_symlinks=False)
            if not stat.S_ISREG(st.st_mode):
                raise Planted('.claude/worktrees/.gitignore in the project is a link or not a file: the runner writes '
                              'nothing through it; remove it and start again') from None
        else:
            with os.fdopen(out, 'w') as f:
                f.write('*\n')
        return os.path.join(root, *WORKTREES)
    finally:
        os.close(folder)


def home(user_home=None):
    """The pack's folder; `user_home` is another account's home (a test's, a sandbox's) in place of the real one."""
    return os.environ.get('FACTORY_PACK_HOME') or os.path.join(user_home or os.path.expanduser('~'), '.factory-pack')


def work_root():
    """The lane-readable work root beside the pack home (`<pack home>-work`: `~/.factory-pack-work` by default): each
    board's `repo.git` and lane trees (factory_pack.trees) and the lane markers (factory_pack.lanebox). Never inside the
    pack home, which every bound denies whole."""
    return home().rstrip(os.sep) + '-work'


def scratch_root():
    """The host-only scratch root, `<pack home>/scratch`: every tree no lane may read (gate, base check, holdout,
    author, revert) and the import quarantine. Inside the pack home, so a bound that misses a rule fails closed."""
    return os.path.join(home(), 'scratch')


EVIDENCE_DIR = 'docs/factory-pack/runs'


def evidence_dir(config):
    """The project's evidence folder, relative to the repository (`paths.runs_dir`, default docs/factory-pack/runs): the
    QA evidence a branch commits and the receipts a supervising skill host writes. Not the runner's own logs, which are
    in the board's private folder (`Store.runs_dir`, `factory-pack-board.py runs-dir`) and never inside the project."""
    return str(((config.get('paths') or {}).get('runs_dir')) or EVIDENCE_DIR)


def runs_dir_problems(config):
    """Why `paths.runs_dir` cannot be the evidence folder (board_config.problems refuses the config at approve): it is
    a path inside the repository, relative, with a folder in it, never `/`, `.`, empty, absolute or with a `..` part.
    The merge gate exempts `<runs_dir>/**` from the size cap, so `/` or `.` would exempt every file."""
    raw = (config.get('paths') or {}).get('runs_dir') if isinstance(config.get('paths'), dict) else None
    if raw is None:
        return []
    parts = raw.split('/') if isinstance(raw, str) else []
    if not isinstance(raw, str) or raw.startswith('/') or '..' in parts or not [p for p in parts if p not in ('', '.')]:
        return ['`paths.runs_dir` must be a folder inside the repository (relative, no `..`, not `/` or `.`): %r' % (raw,)]
    return []


def main(argv):
    if argv[:1] == ['dir'] and len(argv) == 3:
        try:
            return 0 if real_dir(argv[1], argv[2]) else 1
        except (Planted, OSError) as why:
            print(why, file=sys.stderr)
            return 66
    if (argv[:1] == ['worktrees'] and len(argv) == 2) or (argv[:1] == ['remove'] and len(argv) > 2):
        try:
            if argv[0] == 'worktrees':
                lane_worktrees(argv[1])
            for path in argv[2:]:
                remove(argv[1], path)
        except (Planted, OSError) as why:
            print(why, file=sys.stderr)
            return 66
        return 0
    if argv != ['home']:
        print('usage: python3 -m factory_pack.paths home | worktrees <project root> | remove <project root> <path>...',
              file=sys.stderr)
        return 64
    print(home())
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
