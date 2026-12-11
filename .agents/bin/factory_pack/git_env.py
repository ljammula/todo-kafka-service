"""factory_pack.git_env: the environment one host git call runs under.

A lane can write the main checkout's `.git/config`, and git runs programs a config
names (a hook path, fsmonitor, a filter, a credential helper, an ssh command, a
signing program, ...). Every git call the host makes on that checkout therefore runs
with GIT_CONFIG_COUNT / GIT_CONFIG_KEY_n / GIT_CONFIG_VALUE_n entries, which outrank
every config file, so a key a lane planted is not the key git reads.

  factory-pack-git-env.py <repo>      NUL-terminated KEY=VALUE items, then FP_GIT_ENV_OK=1
                                      (a caller that does not see the sentinel runs no git)

In Python: `from factory_pack import git_env` and call `run(args, repo=...)`, or `env_for(repo)`.
Bash callers use `hgit` (factory-pack-git-env.sh). A repository the runner alone writes (a board's repo.git, an
import quarantine, a tree before it is handed over: factory_pack.trees) takes `owned_env` instead: the same pins, no
scan, and no filter, hook or fsmonitor run.

A host script never fetches, lists or pushes by a remote NAME (`origin`): the name resolves through the
repository's config, the legacy `.git/remotes/` and `.git/branches/` files, or as a path, all of which a lane
can write. It goes to the approved URL (`approved_url` of the approved config's `repo.remote`) with an explicit
refspec: `fetch_branch` (bash: `fp_fetch_branch`) fetches into refs/factory-pack/<base|head>/<branch> and
returns the commit; what the host builds on is that commit, never `origin/<branch>`.

Three kinds of entry:

1. Always overridden, whether or not the key is present now, so a key a lane adds
   between our read and git's start cannot slip through. The value is the operator's
   own (system or global config) when there is one, else git's built-in default;
   never empty for a key where empty breaks git. The operator's own settings (an ssh
   identity, signing) are therefore never replaced. A key with no default and no
   global value gets the value below that git ignores (pinned, one probe per key in
   tests/test-git-env.sh):

     core.askPass                  ""  empty: git skips the helper and prompts as before
     core.gitProxy                 ""  empty: git connects directly. git keeps the FIRST core.gitProxy line
                                       that matches the host, so an entry here cannot beat the
                                       repository's; GIT_PROXY_COMMAND, which outranks every line, is
                                       set too: the operator's unscoped value, else empty
     gpg.ssh.defaultKeyCommand     ""  empty: git reports "user.signingKey needs to be set",
                                       the same stop as when the key is unset
     core.alternateRefsCommand     "true"  empty is an error ("cannot run"); `true` prints no
                                       alternate, which is what an unset key means
     gc.recentObjectsHook          "true"  empty is an error. The key takes several values, so an
                                       entry here does not close it: any repository config that sets
                                       it is refused (below)
     diff.external                 "true"  no value is ignored: git runs any non-null value.
                                       `true` runs a harmless program, and only for patch-form
                                       diffs; no host call asks for one (name-only, numstat,
                                       stat and quiet diffs never run it)

2. credential.helper: an empty entry (clears every helper read so far, the repository's
   included), then the operator's system and global helpers again, url-scoped ones too.

3. Keys whose names a lane chooses, found with `git config --list --show-scope
   --includes` in the repository (local and worktree scope, and the includes they
   reach): credential.<url>.helper, pager.<cmd>,
   submodule.<s>.update starting with "!", trailer.<t>.{command,cmd}, filter.<x>.
   {clean,smudge,process,required}, diff.<x>.{textconv,command}, merge.<x>.driver.
   Each gets a value that runs nothing of the repository's:

     merge.<x>.driver              ""  git reports it cannot run an empty driver and leaves
                                       the file conflicted: the merge stops, nothing runs
     filter.<x>.process            ""  ignored; clean and smudge are `cat`, required false

   Keys in a worktree's own config.worktree and in each nested repository's config (a submodule's
   .git/modules/** and .git/worktrees/*/modules/** gitdirs, and every nested .git under any working
   tree) are enumerated the same way: git reads the first when extensions.worktreeConfig is on, and an
   environment entry cannot turn the extension off. submodule.<name>.ignore (in any of those or in a
   working tree's .gitmodules) is overridden to "all", so status and diff never enter a submodule.
   A nested .git file that points outside this repository's git dir is refused.

Refusal (exit 78): includes are evaluated per worktree and per branch, and gc.recentObjectsHook
takes several values, and git keeps the FIRST remote.<r>.uploadpack, receivepack and vcs it
reads ("more than one uploadpack given"), so no environment entry can neutralise them. When
.git/config, a config.worktree or a .git/modules/**/config sets include.*, includeIf.*,
gc.recentObjectsHook or remote.<r>.{uploadpack,receivepack,vcs},
nothing is built: the message names the file and key, and hgit runs no git.

   A key of this kind added after the read and before git starts is the one race left
   (closed by phase 4).

Where git acts (finding: a lane moves the work tree or points git at another repository). Every call names its
repository and work tree in GIT_DIR and GIT_WORK_TREE, found on the filesystem by `locate`, never from git's own
output or discovery (which read core.worktree, commondir and a planted `.git` link): the project is the first folder
at or above the call's folder holding a `.git` directory (not a file, not a link; a `.git` link on the way is
refused). A linked worktree on the way (a `.git` file) is the call's work tree only when its gitdir is
`<project>/.git/worktrees/<name>`, that folder's `gitdir` names this worktree's `.git` and its `commondir` resolves to
`<project>/.git`; a linked worktree with no project above it (the merge gate's scratch under the temp dir) takes the
repository its gitdir names under the same three checks. A folder under the pack's own home (paths.home) is
the pack's repository: GIT_DIR is that folder when it is a git directory, no work tree. Refused besides (exit 78):
core.worktree, and core.bare set true, in .git/config or a config.worktree; a `commondir` file in the project's
`.git`, a worktree gitdir's `commondir` that is not the project's `.git`, a `.git/objects` that is a link, and an
`objects/info/alternates` entry (followed into each alternate's own alternates) that is not inside the project's
`.git/objects` (`check_alternates`, also the forge's check); and an instruction list a continuation would replay
(`rebase-merge/git-rebase-todo`, `sequencer/todo` in the call's git dir) holding any line but pick, reword, edit,
squash, fixup, drop or noop (so no exec, break, label, reset, merge or update-ref). `rebase-apply` holds patches, no
instruction list; the session's git refuses every continuation (session_git).

Network and transport (finding: a lane steers a host push or fetch). These are repository-local, so
the pins below outrank them, and the ones no pin can beat are refused (exit 78), in the same files:

   remote.<r>.url, remote.<r>.pushurl, and the <x> of url.<x>.insteadOf / pushInsteadOf
                                       refused unless a network URL (https://, http://, ssh://, git://
                                       or user@host:path; a pushurl of DISABLED, the usual way to switch a push off, is tolerated): a local path or file:// makes git run that
                                       repository's git-receive-pack, whose hooks run as the operator
                                       (a local transport drops GIT_CONFIG_*)
   remote.<r>.proxy, http.<url>.<anything>, https.<url>.<anything>
                                       refused: a remote's or a url's setting beats an unscoped pin
   http.sslCAInfo, http.sslCAPath, http.sslBackend
                                       pinned to the operator's own value when it has one; refused when
                                       only the repository sets them (an empty value breaks TLS)
   http.sslVerify=true, http.followRedirects=initial, transfer.bundleURI=false, fetch.bundleURI="",
   http.proxy and http.cookieFile  the operator's own unscoped value, else empty
   http.extraHeader, http.curloptResolve   empty (resets the list), then the operator's own values
"""
import os
import stat
import re
import subprocess
import sys
from typing import NamedTuple

from . import paths

# key -> built-in default used when neither system nor global config sets it.
ALWAYS = (
    ("core.hooksPath", "/dev/null"),
    ("core.fsmonitor", "false"),
    ("protocol.ext.allow", "never"),
    ("core.sshCommand", "ssh"),
    ("core.pager", "cat"),
    ("core.editor", "true"),
    ("sequence.editor", "true"),
    ("core.askPass", ""),
    ("core.alternateRefsCommand", "true"),
    ("core.gitProxy", ""),
    ("diff.external", "true"),
    ("gpg.program", "gpg"),
    ("gpg.ssh.program", "ssh-keygen"),
    ("gpg.x509.program", "gpgsm"),
    ("gpg.ssh.defaultKeyCommand", ""),
    ("log.showSignature", "false"),
    # Maintenance a fetch starts on its own (`maintenance run --auto`, `gc --auto`) runs this hook.
    ("gc.auto", "0"),
    ("maintenance.auto", "false"),
    ("gc.recentObjectsHook", "true"),
    # Submodules are separate repositories with configs of their own: never recurse into them.
    ("fetch.recurseSubmodules", "false"),
    ("submodule.recurse", "false"),
    ("push.recurseSubmodules", "no"),
    ("diff.submodule", "short"),
    ("diff.ignoreSubmodules", "all"),
    ("status.submoduleSummary", "false"),
    # Network: what a lane's http.* / bundle settings could steer a fetch or push to (see the docstring).
    ("http.sslVerify", "true"),
    ("http.followRedirects", "initial"),
    ("transfer.bundleURI", "false"),
    ("fetch.bundleURI", ""),
    ("http.proxy", ""),
    ("http.cookieFile", ""),
    # A merge's strategy: a lane's `pull.twohead=ours` keeps the head and drops the base, so the gate's base merge
    # would check the head alone.
    ("pull.twohead", "ort"),
    ("pull.octopus", "octopus"),
    # Files git reads by path and can echo (blame prints the first bad line of an ignore-revs file): an empty
    # ignoreRevsFile resets the list a lane's config adds to; the others are single values, the last one wins.
    ("blame.ignoreRevsFile", ""),
    ("mailmap.file", "/dev/null"),
    ("mailmap.blob", ""),
    ("diff.orderFile", "/dev/null"),
    # git 2.50 prints a deprecation hint whenever GIT_GRAFT_FILE can be opened, empty or not: the pack sets it
    # (NO_REWRITTEN_HISTORY), so the hint is silenced here and a failed call's stderr is its own error.
    ("advice.graftFileDeprecated", "false"),
)
# Network keys a list of values: empty resets the list, then the operator's own values are appended.
NETWORK_LISTS = ("http.extraHeader", "http.curloptResolve")
# Network keys with no empty value that works: pinned to the operator's value when it has one, else refused when a repo sets it.
OPERATOR_OR_REFUSE = ("http.sslcainfo", "http.sslcapath", "http.sslbackend")
# The pushurl people write to switch a remote's push off (a relative path, which a host script never pushes to by name).
PUSH_DISABLED = "DISABLED"
# refs/replace/* and info/grafts (both in the repository a lane can write) make git read one commit's content or
# parents as another's, so a diff or an ancestry check would see what is not pushed. Every host call reads the
# real objects: replace refs off, the graft file an empty one.
NO_REWRITTEN_HISTORY = {"GIT_NO_REPLACE_OBJECTS": "1", "GIT_GRAFT_FILE": os.devnull}
# A remote url a host script may transport to: a network URL, never a path or file:// (see check_refusal). The host
# of a scheme URL (after an optional user@) never starts with "-": ssh would read it as an option.
NETWORK_URL = re.compile(r"^(?:(?:https?|ssh|git)://(?:[A-Za-z0-9_][^/@\s]*@)?[A-Za-z0-9\[][^/@\s]*(?:[:/]|$)"
                         r"|[A-Za-z0-9_][A-Za-z0-9._-]*@[A-Za-z0-9\[][A-Za-z0-9.\-\[\]]*:(?!//))")
# The branch of a fetch the host makes: no option, no refspec syntax, no parent path.
BRANCH_NAME = re.compile(r"^(?!-)[A-Za-z0-9._/+@-]+$")
# Where a host fetch lands: refs/factory-pack/<kind>/<branch>, a namespace no remote name or lane config maps onto.
FETCH_NAMESPACE = "refs/factory-pack"
FETCH_KINDS = ("base", "head")
# Seconds one host git call on a repository a lane can write may take (factory_pack.forge, factory_pack.gather).
HOST_GIT_TIMEOUT = 300
# Pinned whatever the operator's own config says (an operator's gc runs outside hgit).
FORCED = {"advice.graftFileDeprecated", "pull.twohead", "pull.octopus", "blame.ignoreRevsFile", "mailmap.file", "mailmap.blob", "http.sslVerify", "http.followRedirects", "transfer.bundleURI", "fetch.bundleURI", "gc.auto", "maintenance.auto", "fetch.recurseSubmodules", "submodule.recurse",
          "push.recurseSubmodules", "diff.submodule", "diff.ignoreSubmodules", "status.submoduleSummary"}


# Bytes of an objects/info/alternates file read (more is refused); git follows alternates five deep.
ALTERNATES_MAX = 64 * 1024
ALTERNATES_DEPTH = 5
# The instructions a rebase or sequencer todo may hold when host git runs: none runs a program or writes a ref of its
# own choosing (exec/x, break/b, label/l, reset/t, merge/m, update-ref/u are refused).
TODO_COMMANDS = {"pick", "p", "reword", "r", "edit", "e", "squash", "s", "fixup", "f", "drop", "d", "noop"}
TODO_FILES = (("rebase-merge", "git-rebase-todo"), ("sequencer", "todo"))
# Location variables git takes from the environment: set by `location_env`, dropped from every read git_env makes.
LOCATION_VARS = ("GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
                 "GIT_ALTERNATE_OBJECT_DIRECTORIES")
FALSE = ("false", "no", "off", "0", "")


class Refused(RuntimeError):
    """A repository config holds a key no environment entry can neutralise."""


class Location(NamedTuple):
    """Where one host git call acts: `git_dir` (GIT_DIR), `work_tree` (GIT_WORK_TREE, '' for the pack's bare
    repository), `common` (the repository's shared git dir: `<root>/.git`, or the bare repository) and `root` (the
    project: the folder holding `.git`; '' for the pack's bare repository)."""
    git_dir: str
    work_tree: str
    common: str
    root: str


def _pack_home():
    return os.path.realpath(paths.home())


def _is_git_dir(path):
    return os.path.isfile(os.path.join(path, "HEAD")) and os.path.isdir(os.path.join(path, "objects")) \
        and os.path.isdir(os.path.join(path, "refs"))


def _linked(folder, root):
    """The Location of the linked worktree `folder` (its `.git` is a file), whose project is `root` ('' when no project
    is above it: its gitdir names it). Raises Refused unless its gitdir is `<project>/.git/worktrees/<name>`, that
    folder's `gitdir` names `<folder>/.git` and its `commondir` resolves to `<project>/.git`."""
    dot = os.path.join(folder, ".git")
    text = small_regular_file(dot, 4096, follow=False) or ""
    no = Refused(f"factory-pack: refusing host git: {dot} is not a worktree of "
                 f"{root or 'a repository whose .git is a folder'}; remove it")
    if not text.startswith("gitdir:"):
        raise no
    git_dir = os.path.realpath(os.path.join(folder, text[len("gitdir:"):].strip()))
    common = os.path.dirname(os.path.dirname(git_dir))
    top = os.path.dirname(common)
    if os.path.basename(os.path.dirname(git_dir)) != "worktrees" or os.path.basename(common) != ".git" \
            or (root and common != os.path.realpath(os.path.join(root, ".git"))) \
            or not stat.S_ISDIR(_lstat_mode(os.path.join(top, ".git"))):
        raise no
    back = small_regular_file(os.path.join(git_dir, "gitdir"), 4096, follow=False)
    shared = small_regular_file(os.path.join(git_dir, "commondir"), 4096, follow=False)
    if back is None or shared is None or os.path.realpath(back.strip()) != os.path.realpath(dot) \
            or os.path.realpath(os.path.join(git_dir, shared.strip())) != common:
        raise no
    if root:   # as the caller spelled the project (the checks above compared real paths)
        common = os.path.join(root, ".git")
        return Location(os.path.join(common, "worktrees", os.path.basename(git_dir)), folder, common, root)
    return Location(git_dir, folder, common, top)


def _lstat_mode(path):
    try:
        return os.lstat(path).st_mode
    except OSError:
        return 0


def _spelled(path):
    """`path` made absolute as the caller spelled it (an operator's `includeIf "gitdir:..."` matches that spelling),
    or its real path when the spelling names another folder (a `..` after a link)."""
    spelled, real = os.path.abspath(path), os.path.realpath(path)
    try:
        return spelled if os.path.samefile(spelled, real) else real
    except OSError:
        return real


def _no_link_below(path, home):
    """True when no folder from `path` up to the pack home is a link: a link inside a project that points into the
    home is the project's path, never the pack's own repository."""
    folder = os.path.abspath(path)
    while os.path.realpath(folder) != home:
        if os.path.islink(folder):
            return False
        parent = os.path.dirname(folder)
        if parent == folder:
            return False
        folder = parent
    return True


def locate(path):
    """Where a host git call made in `path` acts (Location), from the filesystem alone: the first folder at or above
    the real `path` holding a `.git` directory is the project; a linked worktree on the way (its `.git` a file) is the
    call's work tree after `_linked`'s checks. A folder under the pack's home is the pack's own bare repository (or
    none). None when no repository is found. Raises Refused for a `.git` that is a link or not a file or folder, and
    for a linked worktree that fails its checks. Never asks git: git's own answer follows core.worktree, commondir
    and links a lane can plant."""
    start = _spelled(path)
    home, real = _pack_home(), os.path.realpath(start)
    if (real == home or real.startswith(home + os.sep)) and _no_link_below(start, home):
        return Location(start, "", start, "") if _is_git_dir(start) else None
    folder, linked = start, ""
    while True:
        dot = os.path.join(folder, ".git")
        mode = _lstat_mode(dot)
        if stat.S_ISDIR(mode):
            if linked:
                return _linked(linked, folder)
            return Location(dot, folder, dot, folder)
        if stat.S_ISREG(mode):
            linked = linked or folder
        elif mode:
            raise Refused(f"factory-pack: refusing host git: {dot} is a link or not a file or folder; remove it")
        parent = os.path.dirname(folder)
        if parent == folder:
            return _linked(linked, "") if linked else None
        folder = parent


def session_root(cwd=None):
    """The project a host session acts on: the real path of the work tree locate finds for `cwd` (default: the working
    directory) on the filesystem alone, the first folder above it holding a `.git` directory or the checked linked
    worktree on the way, never git's own answer (which follows a planted core.worktree), after the repository passes
    check_refusal; else the real path of `cwd` itself when it is no repository (the folder `factory-pack new`
    starts in). A session agent can pass any argument to the pack's scripts, never its own working directory, so a
    script that writes the project (factory-pack-agents-md.py, factory-pack-settings.py, the session git's `worktree`)
    takes the project from here, never from an argument. Raises Refused when the repository is refused."""
    here = os.path.realpath(cwd or os.getcwd())
    loc = locate(here)
    if loc is None or not loc.work_tree:
        return here
    check_refusal(here, loc=loc)
    return os.path.realpath(loc.work_tree)


def location_env(loc):
    """GIT_DIR and GIT_WORK_TREE of a Location ({} for None)."""
    if loc is None:
        return {}
    return {"GIT_DIR": loc.git_dir, **({"GIT_WORK_TREE": loc.work_tree} if loc.work_tree else {})}


def _read_env(loc, env_extra=None):
    """The environment of a read git_env makes itself (a config listing, the worktree list): the caller's, with
    no location variable but the Location's."""
    env = dict(os.environ)
    env.update(env_extra or {})
    for k in LOCATION_VARS:
        env.pop(k, None)
    env.update(location_env(loc))
    return env

OPERATOR_SCOPES = ("system", "global", "unknown")
REPO_SCOPES = ("local", "worktree")


def _config_list(cwd, env_extra=None, loc=None):
    """(scope, key, value) triples of `git config --list`, key lowercased in section and variable."""
    env = _read_env(loc, env_extra)
    out = []
    try:
        p = subprocess.run(["git", "config", "--list", "--show-scope", "--includes", "-z"],
                           cwd=cwd, env=env, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
    except OSError:
        return out
    if p.returncode not in (0, 1):
        return out
    parts = p.stdout.split(b"\0")
    i = 0
    while i + 1 < len(parts):
        scope = parts[i].decode("utf-8", "replace")
        item = parts[i + 1].decode("utf-8", "replace")
        i += 2
        key, _, value = item.partition("\n")
        out.append((scope, key, value))
    return out


def _split(key):
    """section, subsection or None, variable (git lowercases section and variable only)."""
    first = key.find(".")
    last = key.rfind(".")
    if first == last:
        return key[:first].lower(), None, key[first + 1:].lower()
    return key[:first].lower(), key[first + 1:last], key[last + 1:].lower()


def operator_config(repo=".", env=None, loc=None):
    """Entries from the operator's own system and global config, as read under `env` (default: this
    process's). Read from inside the repository so an `includeIf "gitdir:..."` the operator wrote
    matches, keeping only those scopes."""
    loc = locate(repo) if loc is None else loc
    return [(k, v) for s, k, v in _config_list(repo, env, loc) if s in OPERATOR_SCOPES]


def worktree_config_files(loc):
    """Every config.worktree of the repository: the main one and each linked worktree's. git reads
    a worktree's own file when extensions.worktreeConfig is on, and no environment entry turns the
    extension off, so the keys in them are enumerated like the shared config's."""
    if loc is None:
        return []
    common = loc.common
    files = [os.path.join(common, "config.worktree")]
    wt = os.path.join(common, "worktrees")
    try:
        files += [os.path.join(wt, n, "config.worktree") for n in sorted(os.listdir(wt))]
    except OSError:
        pass
    return [f for f in files if os.path.isfile(f)]


def worktree_roots(loc):
    """The main working tree and every linked one (a working tree is where nested repositories live)."""
    if loc is None:
        return []
    try:
        p = subprocess.run(["git", "worktree", "list", "--porcelain"], cwd=loc.work_tree or loc.git_dir,
                           env=_read_env(loc), stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
    except OSError:
        return []
    return [l[len("worktree "):] for l in p.stdout.splitlines() if l.startswith("worktree ")]


def _inside(path, parent):
    path, parent = os.path.realpath(path), os.path.realpath(parent)
    return path == parent or path.startswith(parent + os.sep)


def module_config_files(loc):
    """Every config of a nested repository git may run in for this repository: submodule gitdirs under
    <common>/modules and <common>/worktrees/*/modules, and every nested .git under any working tree (a
    directory, or a file naming a gitdir) except each tree's own top-level one. Raises Refused for a
    .git file that points outside the repository's common dir."""
    if loc is None:
        return []
    common = loc.common
    found = set()
    for top in [os.path.join(common, "modules")] + [os.path.join(common, "worktrees", n, "modules")
                                                     for n in _listdir(os.path.join(common, "worktrees"))]:
        for base, _dirs, names in os.walk(top):
            if "config" in names:
                found.add(os.path.join(base, "config"))
    for root in worktree_roots(loc):
        for base, dirs, names in os.walk(root, followlinks=False, onerror=_unreadable):
            if ".git" in dirs:
                dirs.remove(".git")   # a nested .git directory: its config, not its contents
                if base != root:
                    found.add(os.path.join(base, ".git", "config"))
            if ".git" in names and base != root:
                text = small_regular_file(os.path.join(base, ".git"), 4096)
                if text is None:
                    continue
                if text.startswith("gitdir:"):
                    target = os.path.normpath(os.path.join(base, text[len("gitdir:"):].strip()))
                    if not _inside(target, common):
                        raise Refused(f"factory-pack: refusing host git: {os.path.join(base, '.git')} points at {target}, "
                                      "outside this repository's git dir; remove it")
                    found.add(os.path.join(target, "config"))
    for path in found:   # git reads each of these: a FIFO or a device would hang it or fill memory
        small_regular_file(path, 1 << 20)
    return sorted(found)


def _unreadable(err):
    """os.walk's error handler: a directory the scan cannot list may still hold a .git that git opens by path.
    A directory that vanished between being seen and being listed (builds churn temp trees) holds nothing
    git can open either, so only the other errors (permission above all) refuse."""
    if isinstance(err, (FileNotFoundError, NotADirectoryError)):
        return
    raise Refused(f"factory-pack: refusing host git: cannot list {err.filename} to check it for nested repositories; "
                  "make it readable or remove it")


def small_regular_file(path, limit, follow=True):
    """The text of `path` when it is a regular file (after symlinks; with follow=False a link is refused) of at
    most `limit` bytes; None when it does not exist. Raises Refused for anything else (a FIFO, a device, a
    directory, a larger file), before reading it."""
    try:   # non-blocking open, then the type check on the open handle: no swap window, and a FIFO never blocks
        fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | (0 if follow else os.O_NOFOLLOW))
    except (FileNotFoundError, NotADirectoryError):
        return None
    except OSError as e:
        raise Refused(f"factory-pack: refusing host git: cannot open {path}: {e.strerror}; remove it")
    with os.fdopen(fd, "rb") as f:
        st = os.fstat(f.fileno())
        if not stat.S_ISREG(st.st_mode) or st.st_size > limit:
            raise Refused(f"factory-pack: refusing host git: {path} is not a regular file under {limit} bytes; remove it")
        return f.read(limit).decode("utf-8", errors="replace")


def _listdir(path):
    try:
        return sorted(os.listdir(path))
    except OSError:
        return []


def gitmodules_files(loc):
    return [p for p in (os.path.join(r, ".gitmodules") for r in worktree_roots(loc)) if os.path.isfile(p)]


def _file_entries(path, loc):
    """(key, value) of one config file; a key written with no `=` (git's true) reads as "true"."""
    try:
        p = subprocess.run(["git", "config", "--file", path, "--list", "-z"], stdout=subprocess.PIPE,
                           stderr=subprocess.DEVNULL, env=_read_env(loc), cwd=os.path.dirname(path))
    except OSError:
        return []
    out = []
    for item in p.stdout.split(b"\0"):
        key, sep, value = item.decode("utf-8", "replace").partition("\n")
        if key:
            out.append((key, value if sep else "true"))
    return out


def board_objects(common):
    """The object store of the board repository a runner-made lane tree borrows (trees.lane_tree's `--shared` clone),
    or '' for any other repository: `common` (real path) must be `<work root>/<board key>/trees/<lane id>/repo/.git`,
    the work root a folder named `*-work` (paths.work_root), and `<work root>/<board key>/repo.git/objects` a real
    folder. Read from the tree's own place, never from an environment variable or a file a lane writes."""
    real = os.path.realpath(common)
    tree, dot = os.path.split(real)
    lane_dir, repo = os.path.split(tree)
    trees_dir, _lane = os.path.split(lane_dir)
    board, trees_name = os.path.split(trees_dir)
    work, _key = os.path.split(board)
    if dot != ".git" or repo != "repo" or trees_name != "trees" or not work.endswith("-work"):
        return ""
    objects = os.path.join(board, "repo.git", "objects")
    return objects if os.path.realpath(objects) == objects and os.path.isdir(objects) else ""


def check_alternates(common, objects=None, depth=0, seen=None, allowed=None):
    """Raise Refused unless every object store `<objects>/info/alternates` names (default objects: `<common>/objects`),
    and each one's own alternates in turn, is inside `<common>/objects` (or, for a runner-made lane tree, its board's repo.git objects: board_objects). The file is opened without following a link
    and without blocking, and must be a regular file of at most ALTERNATES_MAX bytes; a quoted entry is refused. The
    one reader of alternates (git_env's check, and the forge's before it fetches from the project)."""
    own = os.path.realpath(os.path.join(common, "objects"))
    if allowed is None:   # a lane tree's own board repository is the one store outside `.git/objects` it may borrow
        allowed = [own] + ([board_objects(common)] if board_objects(common) else [])
    objects = own if objects is None else objects
    seen = {own} if seen is None else seen
    path = os.path.join(objects, "info", "alternates")
    text = small_regular_file(path, ALTERNATES_MAX, follow=False)
    if text is None:
        return
    for line in (l.strip() for l in text.splitlines()):
        if not line or line.startswith("#"):
            continue
        store = os.path.realpath(os.path.join(objects, line))
        if line.startswith('"') or not any(store == a or store.startswith(a + os.sep) for a in allowed):
            raise Refused(f"factory-pack: refusing host git: {path} names {line}, outside {own}; remove it")
        if store in seen:   # git skips an object store it already has
            continue
        if depth + 1 >= ALTERNATES_DEPTH:
            raise Refused(f"factory-pack: refusing host git: {path} nests alternates deeper than git reads; remove it")
        seen.add(store)
        check_alternates(common, store, depth + 1, seen, allowed)


def check_layout(loc):
    """Raise Refused when the repository's own files point git at another repository or hold a todo a continuation
    would replay (see the docstring): a `commondir` in the project's `.git`, a worktree gitdir's `commondir` that is
    not the project's `.git`, `objects` a link, alternates outside `.git/objects`, and a todo line outside
    TODO_COMMANDS in the call's git dir."""
    common = loc.common
    if os.path.lexists(os.path.join(common, "commondir")):
        raise Refused(f"factory-pack: refusing host git: {os.path.join(common, 'commondir')} points git at another "
                      "repository; remove it")
    if not stat.S_ISDIR(_lstat_mode(os.path.join(common, "objects"))):
        raise Refused(f"factory-pack: refusing host git: {os.path.join(common, 'objects')} is a link or not a folder; "
                      "remove it")
    for name in _listdir(os.path.join(common, "worktrees")):
        shared = os.path.join(common, "worktrees", name, "commondir")
        text = small_regular_file(shared, 4096, follow=False)
        if text is not None and os.path.realpath(os.path.join(os.path.dirname(shared), text.strip())) != \
                os.path.realpath(common):
            raise Refused(f"factory-pack: refusing host git: {shared} names {text.strip()}, not {common}; remove it")
    check_alternates(common)
    for folder, name in TODO_FILES:
        todo = os.path.join(loc.git_dir, folder, name)
        for line in (small_regular_file(todo, 1 << 22, follow=False) or "").splitlines():
            word = line.split()[0] if line.split() else ""
            if word and not word.startswith("#") and word not in TODO_COMMANDS:
                raise Refused(f"factory-pack: refusing host git: {todo} holds `{word}`, which a continuation would "
                              f"run; finish or abort it by hand, or remove {os.path.dirname(todo)}")


def _local_path(value):
    """A remote setting that is not a remote name or a network URL: git treats it as a path."""
    return not NETWORK_URL.match(value) and (value.startswith((".", "~", "file:")) or "/" in value)


def _board_repo(value, board):
    """Whether remote url `value` is exactly the lane tree's own board repository `board` (the objects folder of
    board_objects, '' for none): its real path, plain or as a file:// URL, which trees.lane_tree's clone records."""
    if not board:
        return False
    repo = os.path.dirname(board)
    path = value[len("file://"):] if value.startswith("file://") else value
    return os.path.isabs(path) and os.path.realpath(path) == repo


def _refusal_reason(key, value, worktree_keys=False, board=""):
    """Why a repository config line cannot be neutralised by an environment entry (or '')."""
    low = key.lower()
    sec, subsec, var = _split(key)
    if low.startswith("include.") or low.startswith("includeif.") or low == "gc.recentobjectshook":
        return "a lane can use it to run a command"
    if sec == "remote" and subsec is not None:
        if var in ("uploadpack", "receivepack", "vcs"):
            return "a lane can use it to run a command"
        if var == "proxy":
            return "a remote's proxy beats every unscoped pin"
        if var == "url" and _board_repo(value, board):
            return ""   # a lane tree's origin: its own board's repo.git, which the host never transports to
        if var in ("url", "pushurl") and not NETWORK_URL.match(value) and not (var == "pushurl" and value == PUSH_DISABLED):
            return "a host script must never transport to a local path or file:// chosen by the repository config"
    if sec == "remote" and subsec is None and var == "pushdefault" and _local_path(value):
        return "it names a local path a push would go to"
    if sec == "branch" and subsec is not None and var in ("pushremote", "remote") and _local_path(value):
        return "it names a local path a push or fetch would go to"
    if sec == "url" and subsec is not None and var in ("insteadof", "pushinsteadof"):
        return "a lane can use it to rewrite the approved URL of a fetch or push to another repository"
    if sec in ("http", "https") and subsec is not None:
        return "a url-scoped network setting beats every pin"
    if low == "extensions.partialclone" or (sec == "remote" and subsec is not None and var == "promisor"):
        return "a missing object is then fetched from the remote it names, not the approved URL"
    if worktree_keys and low == "core.worktree":
        return "it moves the work tree out of the project"
    if worktree_keys and low == "core.bare" and value.strip().lower() not in FALSE:
        return "it makes the project's repository a bare one"
    if low in OPERATOR_OR_REFUSE:
        return "an empty value breaks TLS, so it cannot be pinned off"
    return ""


def check_refusal(repo, operator=None, loc=None):
    """Raise Refused when a config git could read for this repository holds a key no environment entry can
    neutralise: include.*, includeIf.*, gc.recentObjectsHook, a remote's uploadpack, receivepack, vcs, pushurl,
    proxy or a non-network url, remote.pushDefault or a branch's pushRemote or remote naming a local path,
    any url.*.insteadOf / pushInsteadOf, an http.<url>.* key, or (when the operator's own config does not set
    them) http.sslCAInfo, sslCAPath and sslBackend; core.worktree or a true core.bare in .git/config or a
    config.worktree; any file under the common dir's remotes/ or branches/; and what check_layout refuses."""
    loc = locate(repo) if loc is None else loc
    if loc is None:
        return
    check_layout(loc)
    operator_keys = {k.lower() for k, _ in (operator_config(repo, loc=loc) if operator is None else operator)}
    common = loc.common
    own = [os.path.join(common, "config")] + worktree_config_files(loc)
    files = [(path, True) for path in own] + [(path, False) for path in module_config_files(loc)]
    for legacy in ("remotes", "branches"):   # git still reads these remote files: one names a url and a pull refspec
        found = _listdir(os.path.join(common, legacy))
        if found:
            raise Refused(f"factory-pack: refusing host git: {os.path.join(common, legacy, found[0])} defines a remote "
                          "outside the config; remove it")
    board = board_objects(common)
    pack_own = not loc.root   # the pack's own bare repository: bare on purpose, never a lane's to write
    for path, worktree_keys in files:
        if not os.path.isfile(path):
            continue
        for key, value in _file_entries(path, loc):
            if pack_own and key.lower() == "core.bare":
                continue
            why = _refusal_reason(key, value, worktree_keys, board)
            if why and not (key.lower() in OPERATOR_OR_REFUSE and key.lower() in operator_keys):
                raise Refused(f"factory-pack: refusing host git: {path} sets {key}, which {why}; remove it")


def repo_entries(repo, loc=None):
    loc = locate(repo) if loc is None else loc
    out = [(k, v) for s, k, v in _config_list(repo, loc=loc) if s in REPO_SCOPES]
    for f in worktree_config_files(loc) + module_config_files(loc) + gitmodules_files(loc):
        out += _file_entries(f, loc)
    return out


def build(repo, operator=None, local=None, loc=None):
    """The ordered (key, value) list for one call on `repo`."""
    if operator is None or local is None:
        loc = locate(repo) if loc is None else loc
    operator = operator_config(repo, loc=loc) if operator is None else operator
    local = repo_entries(repo, loc) if local is None else local
    last = {}
    for k, v in operator:
        last[k.lower()] = v
    entries = []
    for key, default in ALWAYS:
        entries.append((key, default if key in FORCED else last.get(key.lower(), default)))

    wild = []
    helpers = []
    for key, _ in local:
        sec, sub, var = _split(key)
        name = key
        if sec == "credential" and var == "helper" and sub is not None:
            wild.append((name, ""))
        elif sec == "pager" and sub is None:
            wild.append((name, "false"))
        elif sec == "submodule" and sub is not None and var == "ignore":
            wild.append((name, "all"))
        elif sec == "submodule" and sub is not None and var == "update":
            val = dict(local).get(key, "")
            if val.startswith("!"):
                wild.append((name, "checkout"))
        elif sec == "trailer" and sub is not None and var in ("command", "cmd"):
            wild.append((name, "true"))
        elif sec == "filter" and sub is not None and var in ("clean", "smudge", "process", "required"):
            wild.append((name, {"clean": "cat", "smudge": "cat", "process": "", "required": "false"}[var]))
        elif sec == "diff" and sub is not None and var in ("textconv", "command"):
            wild.append((name, "cat" if var == "textconv" else "true"))
        elif sec == "merge" and sub is not None and var == "driver":
            wild.append((name, ""))
    seen = set()
    for name, value in wild:
        if name not in seen:
            seen.add(name)
            entries.append((name, value))

    # Lists and operator-only keys: reset (a later entry than every file entry), then the operator's again.
    for key in NETWORK_LISTS:
        entries.append((key, ""))
        entries += [(k, v) for k, v in operator if k.lower() == key.lower() and v]
    for k, v in operator:
        if k.lower() in OPERATOR_OR_REFUSE:
            entries.append((k, v))
    entries.append(("credential.helper", ""))
    for k, v in operator:
        sec, sub, var = _split(k)
        if sec == "credential" and var == "helper":
            entries.append((k, v))
    return entries


_HOST = re.compile(r"^[A-Za-z0-9][A-Za-z0-9.\-:\[\]]*$")


def _scoped_proxy(value):
    """`<command> for <host>`: split at the last " for " when what follows looks like a host."""
    head, sep, tail = value.rpartition(" for ")
    return bool(sep) and bool(head) and bool(_HOST.match(tail.strip()))


def env_for(repo, base=None):
    """Environment overrides (dict) for one git call on `repo`, after any GIT_CONFIG_* the caller has: the pins, and
    GIT_DIR and GIT_WORK_TREE from `locate(repo)` (none when no repository is found there)."""
    base = os.environ if base is None else base
    try:
        n = int(base.get("GIT_CONFIG_COUNT", "0") or 0)
    except ValueError:
        n = 0
    pre = [(base.get(f"GIT_CONFIG_KEY_{i}", ""), base.get(f"GIT_CONFIG_VALUE_{i}", "")) for i in range(n)]
    pre = [kv for kv in pre if kv[0]]
    loc = locate(repo)
    operator = operator_config(repo, dict(base), loc)
    check_refusal(repo, operator, loc)
    return _pinned(pre + build(repo, operator=operator, loc=loc), operator, base, location_env(loc))


# The last entries of a call on a repository the runner owns: whatever the operator's config says, no hook and no
# fsmonitor run there (its content is a lane's).
OWNED_LAST = (("core.hooksPath", "/dev/null"), ("core.fsmonitor", "false"))


def _attribute_driver(key):
    """A config key a tree's .gitattributes reaches by name (`filter=x`, `diff=x`, `merge=x`): a program it runs."""
    sec, sub, var = _split(key)
    return sub is not None and (sec == "filter" or (sec == "diff" and var in ("textconv", "command"))
                                or (sec == "merge" and var == "driver"))


def owned_env(git_dir, work_tree="", base=None, place=True):
    """Environment overrides for one host git call on a repository the runner alone writes (a board's repo.git, an
    import quarantine, or a tree before it is handed over: factory_pack.trees). Its config is the runner's, so nothing
    is scanned or refused; the pins are `build`'s, every filter, diff textconv or command and merge driver the
    operator's system or global config defines is neutralised as `build` does a repository's (a tree's .gitattributes
    names them, its content is a lane's), git-lfs skips its smudge, and no hook or
    fsmonitor runs. GIT_DIR and GIT_WORK_TREE name `git_dir` and `work_tree` (with `place`; a clone, whose source is
    `git_dir`, sets neither), and every other location variable of `base` is dropped."""
    base = {k: v for k, v in (os.environ if base is None else base).items() if k not in LOCATION_VARS}
    loc = Location(git_dir, work_tree, git_dir, "")
    operator = operator_config(git_dir, base, loc)
    entries = build(git_dir, operator=operator, local=[(k, v) for k, v in operator if _attribute_driver(k)], loc=loc)
    entries += list(OWNED_LAST)
    out = _pinned(entries, operator, base, location_env(loc) if place else {})
    out["GIT_LFS_SKIP_SMUDGE"] = "1"
    return out


def _pinned(entries, operator, base, location):
    """The GIT_CONFIG_* variables of `entries`, the location, the proxy command and NO_REWRITTEN_HISTORY."""
    out = {"GIT_CONFIG_COUNT": str(len(entries)), **location}
    for i, (k, v) in enumerate(entries):
        out[f"GIT_CONFIG_KEY_{i}"] = k
        out[f"GIT_CONFIG_VALUE_{i}"] = v
    # core.gitProxy: git takes the first matching line, so the repository's unscoped line would beat
    # an entry above (and run for any host an operator's `for <host>` line does not name). The
    # environment variable outranks every line: the operator's unscoped value, else empty. An
    # operator's own `for <host>` lines are not applied under hgit (the connection is direct).
    if "GIT_PROXY_COMMAND" not in base:
        unscoped = [v for k, v in operator if k.lower() == "core.gitproxy" and not _scoped_proxy(v)]
        out["GIT_PROXY_COMMAND"] = unscoped[0] if unscoped else ""
    out.update(NO_REWRITTEN_HISTORY)
    return out



def repo_of(args, cwd=None):
    """The directory a git call acts in: its last leading -C, relative to cwd."""
    d = cwd or os.getcwd()
    i = 0
    while i + 1 < len(args) and args[i] == "-C":
        d = args[i + 1] if os.path.isabs(args[i + 1]) else os.path.join(d, args[i + 1])
        i += 2
    return d


def run(args, cwd=None, **kw):
    """subprocess.run(['git', *args]) under the host environment; `kw` as subprocess.run."""
    env = dict(kw.pop("env", None) or os.environ)
    env.update(env_for(repo_of(args, cwd), env))
    return subprocess.run(["git", *args], cwd=cwd, env=env, **kw)


GITHUB_REMOTE_PREFIX = re.compile(r"^(?:https?://github\.com/|git@github\.com:)")


def repo_slug(remote):
    """`owner/name` of a GitHub `repo.remote` written as https://github.com/o/r(.git) or git@github.com:o/r(.git): the
    text with that prefix and a `.git` suffix removed, '' for none. Not validated: a caller that needs a well-formed
    slug checks the shape. The one reading of it."""
    return re.sub(r"\.git$", "", GITHUB_REMOTE_PREFIX.sub("", remote or ""))


def carries_secret(url):
    """Whether `url` holds a login in its userinfo: any userinfo of an http(s) URL, or one with a `:` (a password) in
    a scheme URL. A board repository is lane-readable, and git records the URL it fetched, so none is ever used."""
    m = re.match(r"^([A-Za-z][A-Za-z0-9+.-]*)://([^/@\s]*)@", url or "")
    return bool(m) and (m.group(1).lower() in ("http", "https") or ":" in m.group(2))


def approved_url(remote):
    """The URL a host push or fetch goes to for the approved board config's `repo.remote`: a network URL as
    written, else the GitHub repository it names; '' when it names neither, or when it carries a login
    (`carries_secret`). The one resolver of it."""
    if carries_secret(remote):
        return ""
    if NETWORK_URL.match(remote):
        return remote
    slug = repo_slug(remote)
    return f"https://github.com/{slug}.git" if re.fullmatch(r"[\w.-]+/[\w.-]+", slug) else ""


class FetchFailed(RuntimeError):
    """The approved remote could not be fetched from."""


def fetch_branch(repo, url, branch, kind="base", run=subprocess.run, env=None):
    """Fetch `branch` from `url` (the approved URL: `approved_url(<repo.remote>)`) into
    refs/factory-pack/<kind>/<branch> of `repo` and return the fetched commit. The refspec is explicit and
    forced, so neither a remote of the repository's config, nor a refs/remotes/* ref, nor FETCH_HEAD a lane
    wrote, is read. A host script never fetches, lists or pushes by a remote NAME. `run(args, **kw)` is
    subprocess.run's signature; `env` the base environment (default os.environ)."""
    if kind not in FETCH_KINDS or not url or not BRANCH_NAME.match(branch) or ".." in branch or branch.endswith((".lock", "/")):
        raise FetchFailed(f"not a fetchable branch: {branch!r}")
    ref = f"{FETCH_NAMESPACE}/{kind}/{branch}"
    base = dict(os.environ if env is None else env)
    env = {**base, **env_for(repo, base)}
    got = run(["git", "-C", repo, "fetch", "--no-tags", "--quiet", "--", url, f"+refs/heads/{branch}:{ref}"],
              env=env, capture_output=True, text=True, timeout=HOST_GIT_TIMEOUT)
    if got.returncode:
        raise FetchFailed(f"could not fetch {branch} from the approved remote: {(got.stderr or got.stdout or '')[-300:].strip()}")
    sha = run(["git", "-C", repo, "rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}"],
              env=env, capture_output=True, text=True, timeout=60)
    if sha.returncode or not re.fullmatch(r"[0-9a-f]{40,64}", sha.stdout.strip()):
        raise FetchFailed(f"{ref} is not a commit after the fetch")
    return sha.stdout.strip()


def fetch_main(argv):
    """`fetch <repo> <repo.remote> <branch> [base|head]`: print the fetched commit. Exit 78 refused, 66 no
    approved URL, 3 the fetch failed."""
    if len(argv) not in (4, 5):
        print("usage: factory-pack-git-env.py fetch <repo> <repo.remote> <branch> [base|head]", file=sys.stderr)
        return 64
    url = approved_url(argv[2])
    if not url:
        print("factory-pack: the approved config's repo.remote names no repository", file=sys.stderr)
        return 66
    try:
        print(fetch_branch(argv[1], url, argv[3], argv[4] if len(argv) == 5 else "base"))
    except Refused as why:
        print(why, file=sys.stderr)
        return 78
    except FetchFailed as why:
        print(why, file=sys.stderr)
        return 3
    return 0


def main(argv=None):
    argv = sys.argv if argv is None else argv
    if len(argv) > 1 and argv[1] == "fetch":
        return fetch_main(argv[1:])
    if len(argv) == 3 and argv[1] == "url":
        url = approved_url(argv[2])
        print(url)
        return 0 if url else 66
    if len(argv) == 3 and argv[1] == "slug":
        slug = repo_slug(argv[2])
        print(slug)
        return 0 if slug else 66
    if len(argv) != 2:
        print("usage: factory-pack-git-env.py <repo> | fetch <repo> <repo.remote> <branch> [base|head] | url <repo.remote> | slug <repo.remote>", file=sys.stderr)
        return 64
    try:
        env = env_for(argv[1])
    except Refused as why:
        sys.stdout.buffer.write(f"FP_GIT_ENV_REFUSED={why}".encode() + b"\0")
        return 78
    sys.stdout.buffer.write(b"".join(f"{k}={v}".encode() + b"\0" for k, v in env.items()))
    sys.stdout.buffer.write(b"FP_GIT_ENV_OK=1\0")
    return 0

