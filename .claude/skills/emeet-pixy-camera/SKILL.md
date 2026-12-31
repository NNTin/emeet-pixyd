---
name: emeet-pixy-camera
description: Connect this Linux development machine over SSH to a remote host (typically a Raspberry Pi) running emeet-pixyd for an EMEET PIXY camera, and use the camera's web UI, JSON API and command line through an SSH tunnel. Use when the user asks to set up or connect to a camera, an EMEET PIXY or an emeet-pixyd host, to open or close a camera tunnel, to control or test the camera on real hardware, or asks what this machine's public key for the cameras is.
---

# EMEET PIXY camera on a remote emeet-pixyd host

emeet-pixyd (this repository) runs as a service account, usually `pixy`. It
listens on the host's `127.0.0.1:8090` only and has no authentication. This
skill reaches it from this machine over SSH with a key of its own and an SSH
tunnel. The repo-side facts below (commands, routes, limits) come from
`commands.go`, `main.go` (`helpText`), `handlers.go` (`newWebMux`), `api.go`
and `website/public/openapi.json`; when they disagree with this file, the code
wins.

Scope:

- The skill works on this machine only: its key, `~/.ssh/config` and the tunnels
  it starts. It never changes the host's system configuration.
- The host's authorized SSH keys were chosen by whoever set it up. Every
  development machine has its own key, so this machine's public key must be
  authorized on each host it connects to. Tell the user the key; do not try to
  install it on the host.
- Tested against a real PIXY (`328f:00c0`) on a Raspberry Pi 4 running NixOS
  and an emeet-pixyd build of v0.7.0 plus one stream fix (2026-12-22). The
  JSON API described for current builds was checked against the source, not
  against that device (see "Which build is it?").

Run the scripts from this skill's `scripts/` directory (`<skill>` below,
`.claude/skills/emeet-pixy-camera` in this repository). They need Linux and
the OpenSSH client.

## The key

`~/.ssh/emeet-pixy-camera_ed25519` (and `.pub`) is this machine's key for the
cameras. Do not use, show or change any other key.

- `<skill>/scripts/pubkey` prints the public key and its fingerprint, creating
  the key first if it is missing (no passphrase, ssh-keygen's default comment
  `user@host`). Use it when the user asks for the public key.

## Set up a camera

`<skill>/scripts/setup USER@HOST[:PORT]`

- `USER` is your own login user on the host. `pixy` is refused: it is the
  daemon's service account. `PORT` defaults to 22. Use a host name or IPv4
  address; IPv6 literals are not supported.
- Appends, without asking, an entry `Host pixy-HOST` to `~/.ssh/config` between
  marker comments (`# >>> emeet-pixy-camera skill: ...`), with the user, port,
  this key, `IdentitiesOnly yes` and `StrictHostKeyChecking accept-new`.
- Running it again for the same host replaces only that marked entry. If any
  other entry, in `~/.ssh/config` or a file it includes, already names
  `pixy-HOST`, it changes nothing and prints that entry: tell the user and let
  them decide.
- It warns when an earlier entry (such as `Host *`) overrides a value, since ssh
  uses the first value it finds.

After setup, remind the user that this machine's public key (printed by setup)
must be authorized for that user on the host. If a reinstalled host has new
host keys, ssh refuses to connect; remove the old one with the
`ssh-keygen -R ...` command setup prints, after the user confirms the host was
reinstalled.

## See what is configured

`<skill>/scripts/ssh-info` lists the entries this skill wrote: alias, user,
host name, port and identity file as ssh resolves them (`ssh -G`), whether the
key file exists, and the URL of an open tunnel. Entries the user wrote by hand
are not listed.

Test the login: `ssh pixy-HOST true`. "Permission denied (publickey)" means the
key is not authorized on the host for that user.

## Tunnels

`<skill>/scripts/tunnel open ALIAS`, `tunnel close ALIAS`, `tunnel list [ALIAS]`

- One tunnel per camera, shared by every worktree and agent on this machine:
  `open` reuses a running tunnel and prints its URL, `http://127.0.0.1:PORT`.
  The local port is chosen when the tunnel opens, so tunnels to several cameras
  do not collide. Always take the URL from `open`, `list` or `ssh-info`; do not
  assume a port.
- A tunnel stays open until `close`. Close a tunnel only when the user asks, or
  when you opened it for a one-off task and nobody else uses it: other agents
  may share it.
- State is kept in `${XDG_STATE_HOME:-~/.local/state}/emeet-pixy-camera/`. Every
  script run removes records of tunnels whose ssh process exited or no longer
  listens; scripts only stop ssh processes they started.
- The tunnel is bound to 127.0.0.1, but the camera API has no authentication:
  any local user or process on this machine can control the camera while it is
  open.

## Which build is it?

The HTTP surface changed after v0.7.0, so check before using it:

```sh
curl -s -o /dev/null -w '%{http_code}\n' URL/openapi.json
curl -s URL/api/status   # "version": a vX.Y.Z tag or, for nix builds, a git SHA
```

- `200`: current build. `/api/*` is the JSON API described by `/openapi.json`
  (and `/openapi.yaml`); the web panel's own Datastar transport is `/ui/*`.
- `404`: v0.7.0 or earlier. There is no JSON action API: the `/api/*` POST
  routes are the web panel's Datastar endpoints (see the v0.7.0 section).

The command line (below) works the same way on both.

## Using the camera

### Web UI (through the tunnel)

`URL/` is the panel (live preview, modes, PTZ sliders, speeds, presets). Give
the user the URL. While the camera is in privacy mode the panel shows a
"Privacy mode: lens covered" placeholder instead of the preview.

### JSON API, current builds (through the tunnel)

`curl -s URL/openapi.json` is the authoritative contract; read it instead of
guessing a route. Summary:

- `GET /api/status`: always 200 while the daemon runs. `camera` is the
  *desired* mode (`idle`, `tracking`, `privacy`; never `offline`), `online` =
  video node present, `controllable` = HID node present, plus `device`,
  `model`, `inCall`, `auto`, `audio`, `gesture`, `version`, `degraded`,
  `reasons`, and when known `trackMode`, `speeds`, `presets`, `battery`,
  `batteryPercent`, `batteryCharging`, `unsupportedHint`,
  `update`. Optional fields are omitted, never `null`.
- `GET /api/health`: 200 when the camera is online, 503 when it is not (a
  liveness probe; use `/api/status` to tell "daemon down" from "camera off").
- `GET /api/ptz`: current pan, tilt, zoom. `GET /api/preset`: saved presets.
- Actions, `POST` with no body: `/api/track`, `/api/idle`, `/api/privacy`,
  `/api/toggle-privacy`, `/api/center`, `/api/sync`, `/api/probe`,
  `/api/gesture` (toggle), `/api/gesture-on`, `/api/gesture-off`, `/api/auto`
  (toggle), `/api/auto/{off|full|tracking-only|privacy-only}`,
  `/api/audio/{nc|live|original}`, `/api/tracking/{none|face|halfbody|fullbody}`,
  `/api/preset/{save|load|delete|push}/NAME`, `/api/preset/pull`
  (`?dryRun=true` reports without storing). They answer JSON
  `{"message": ..., "status": {...}}` (plus `ptz` when the camera moved).
- Moves, `POST` with a JSON body (`Content-Type: application/json`):
  `/api/ptz/pan` `{"pan": -150..150}`, `/api/ptz/tilt` `{"tilt": -90..90}`,
  `/api/ptz/zoom` `{"zoom": 100..150}`, absolute, integer degrees / percent.
  Speeds: `/api/speed/{pan|tilt|zoom}` with `{"speedPan": N}`,
  `{"speedTilt": N}`, `{"speedZoom": N}` (0..10000, unit unverified, 0 clears).
  Out-of-range or malformed bodies answer 422 and never reach the camera.
- Errors are RFC 9457 `application/problem+json`: `title`, `status`, `detail`,
  `code` (for example `device.not_found` while the camera is offline or has no
  HID node, `pixy.not_connected` when a present camera stopped answering,
  `stream.privacy`), `family`, `errors[]`.
- Images: `GET /api/stream` is MJPEG (`multipart/x-mixed-replace`), one viewer
  at a time. `GET /api/snapshot` does not capture by itself: it returns the
  stream's last frame only if it is at most 2 s old, so keep a stream open
  (in another request) while taking a snapshot, otherwise it answers 503
  `stream.no_frame`. Both answer 503 `stream.privacy` in privacy mode.
- `GET /metrics`: Prometheus metrics.

Example: `curl -s -X POST -H 'Content-Type: application/json' -d '{"pan":20}' URL/api/ptz/pan`.

### HTTP on v0.7.0 and earlier

- `GET /api/status` and `/api/health` exist with the same core fields
  (`trackMode`, `speeds`, `presets` are missing).
- The `POST /api/...` action routes are the panel's Datastar endpoints: they
  answer `text/event-stream` with HTML or signal patches, not JSON. Read
  `/api/status` afterwards to see the result. `POST /api/ptz/{axis}` accepts
  `{"pan": N}` style JSON and answers a signal patch.
- `GET /api/snapshot` returns the stream's last cached frame however old it
  is, even a black frame from an earlier privacy session: open
  `/api/stream` for a current image.
- The stream and snapshot are NOT refused in privacy mode (see the privacy
  warning below). Prefer the command line on these builds.

### Command line (over SSH)

The control socket belongs to the service account (mode 0600), so the command
line runs as `pixy` through sudo. The socket lives in the daemon's state
directory, which depends on the install:

- NixOS module (`hardware.emeet-pixy`): `/run/emeet-pixyd` (the default).
  `emeet-pixyd` may not be on the login user's PATH; take the binary from the
  running daemon:

  ```sh
  ssh ALIAS 'sudo -n -u pixy sh -c '\''exec "$(readlink /proc/$(pgrep -u pixy -x emeet-pixyd)/exe)" "$@"'\'' - status'
  ```

- `.deb`/`.rpm`/Arch packages (the packaged systemd user unit sets
  `EMEET_PIXYD_STATE_DIR=%t/emeet-pixyd`):

  ```sh
  ssh ALIAS 'sudo -n -u pixy env EMEET_PIXYD_STATE_DIR="/run/user/$(id -u pixy)/emeet-pixyd" emeet-pixyd status'
  ```

Find out which: `ssh ALIAS 'test -e /etc/NIXOS && echo nixos || echo other; ls -d /run/emeet-pixyd /run/user/*/emeet-pixyd 2>/dev/null'`.
If the service account is not `pixy`, use `ps -o user= -C emeet-pixyd`.

Replace `status` with any command (`emeet-pixyd --help` lists them):

- Read-only: `status`, `version`, `device` (video node, hidraw node, model),
  `battery`, `auto`, `preset list`, `waybar`.
- Modes: `track`, `idle`, `privacy`, `toggle-privacy`,
  `tracking <none|face|halfbody|fullbody>` (names only; numeric aliases were
  removed), `audio [nc|live|org]` (no argument cycles), `gesture-on`,
  `gesture-off`, `toggle-gesture`, `auto-on`, `auto-off`, `toggle-auto`,
  `auto <off|full|tracking-only|privacy-only>`.
- PTZ: `pan N`, `tilt N`, `zoom N` are absolute; `rel+N` / `rel-N` are
  relative (`tilt rel+5`). Pan is degrees -150..150, tilt degrees -90..90
  (positive = up), zoom is a percentage 100..150 (not a multiplier: `zoom 2`
  becomes 100). The CLI clamps out-of-range values silently (`pan -400` ->
  -150); the JSON API rejects them with 422. `center` resets all three.
  `speed <pan|tilt|zoom> <value>` sets a motor speed (unit unverified).
- Presets (max 16, saved in the daemon's `state.json`): `preset save NAME`,
  `preset load NAME`, `preset delete NAME`. `preset push NAME` writes a
  hardware motor slot and moves the camera; `preset pull [--dry-run]` imports
  hardware slots as `hw-N` presets. Ask before push/pull.
- `sync` re-asserts the believed camera mode onto the hardware; `probe`
  rescans for the camera.

The CLI exits 0 even when the daemon answers an error: check stdout for a
leading `error: ` (for example `error: preset not found`). Only a socket
failure (daemon not running, permission denied) gives a non-zero exit.

On the host, `sudo journalctl _SYSTEMD_USER_UNIT=emeet-pixyd.service` shows the
daemon's logs (it runs as a systemd user unit of the service account, on
NixOS and with the packages).

sudo may ask for a password. `sudo -n` fails instead of waiting for one; if it
reports that a password is required, use the HTTP API through the tunnel,
which needs no sudo, or ask the user to run the command in their own terminal
with `ssh -t ALIAS 'sudo ...'`.

## Hardware safety

- Note the starting state first (`status`, and `sudo cat <state dir>/state.json`
  for `trackMode`) and restore it when you are done; when unsure, leave the
  camera in `privacy` with `auto` as you found it.
- Privacy mode means the camera's firmware covers the lens. `camera` in
  `/api/status` and `status` is the daemon's *belief/intent*, not an optical
  reading. On the tested wired PIXY, opening the video stream while in privacy
  uncovered the lens within about 3 s while the daemon kept reporting
  `privacy`, and the lens stayed open after the stream ended until `privacy`
  was sent again. Current builds refuse their own stream in privacy, but any
  other program opening the video node can still do this. Do not open a stream
  in privacy mode, and re-send `privacy` after any test that streamed.
- Never tilt to -85° or below while tracking or idle: the firmware's tilt-down
  privacy trap covers the lens and can drop the next mode write.
- To tell covered from open, look at frames: covered frames are near-black
  (about 1-2 KB JPEG at 640x360), open frames are tens of KB.

## Tests

`sh <skill>/tests/run.sh` runs every script with a temporary HOME and a fake ssh
(no network, no host). It needs the OpenSSH client tools and perl.
