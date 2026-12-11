"""The factory-pack library: the modules the runner's host scripts share. `store` is the board's local
SQLite store, `outbox` checks and performs the forge actions a lane returns, `forge` is the real forge
behind it, `inputs` writes the files a lane reads, and `git_env` is the environment every host git call
runs under. The scripts beside this directory put it on sys.path and import it; nothing loads it by file path.
"""
