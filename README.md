# PersistTTYD

PersistTTYD is a local web terminal gateway that keeps tmux as the source of truth and renders ttyd inside a single mobile-friendly web page.

## Current behavior
- PersistTTYD-created tmux sessions are the default list.
- An **All tmux** toggle lets you inspect every tmux session on the machine.
- New sessions created in the UI are tracked as PersistTTYD-managed sessions.
- Newly created sessions start in `~/Dev` by default when that directory exists.
- Managed sessions can be deleted from the UI.
- Any listed session can be opened inline in the same page instead of a new tab.
- The terminal stays persistent because tmux owns the session state.
- Managed sessions show an activity badge: **Live** or **Idle**.

## Prerequisites
- Go 1.26+
- `tmux`
- `ttyd`

Verified locally on macOS with:
- `tmux 3.6a`
- `ttyd 1.7.7`
- `go 1.26.1`

## Run
```bash
go run .
```

Default address:
```bash
http://0.0.0.0:8787
```

### Background scripts
```bash
./scripts/start.sh
./scripts/stop.sh
```

- PID file: `.tmp/persistttyd.pid`
- Log file: `.tmp/persistttyd.log`

### Optional environment variables
```bash
PERSISTTTYD_HOST=0.0.0.0
PERSISTTTYD_PORT=8787
PERSISTTTYD_MANAGED_FILE=.tmp/persistttyd-managed-sessions.json
PERSISTTTYD_SETTINGS_FILE=.tmp/persistttyd-settings.json
PERSISTTTYD_SESSION_DIR=~/Dev
TMUX_BIN=tmux
TTYD_BIN=ttyd
```

## Usage
1. Start PersistTTYD.
2. Open `http://<host-ip>:8787`.
3. Create a session from the form, or switch to **All tmux** to inspect external sessions.
4. Press **Open** to load the terminal inline.
5. Press **Delete** to remove a PersistTTYD-managed session.

## Session naming
Allowed characters:
- letters
- numbers
- `.`
- `_`
- `-`

Maximum length: 64 characters.

## Verify
```bash
go test ./...
go vet ./...
go build ./...
```

## Notes
- The **Dashboard** section in the sidebar menu can update the default start path for future sessions without restarting the server.
- Set `PERSISTTTYD_SESSION_DIR` to override the default starting directory for newly created tmux sessions.
- The current build is exposed on all host interfaces by default and does not include auth.
- Only PersistTTYD-managed sessions can be deleted from the UI.
- If a managed session disappears outside the app, it is pruned from the managed registry on refresh.

## Activity badges

Managed sessions expose a lightweight activity signal in the list:

- **Live**: the freshest tmux session/window activity timestamp is within the last 10 seconds.
- **Idle**: no tmux session/window activity was detected within the last 10 seconds.

The signal is intentionally lightweight:

- only managed sessions are evaluated
- both human-driven and LLM-driven shell sessions are tracked
- tmux session/window activity timestamps are the primary signal
- pane content is not sampled for activity classification
