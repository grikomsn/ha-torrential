#!/bin/sh
# Runs the commands sent to the app's stdin and shows what they print in the
# Log tab, so torrential's command line works without a shell on the host.
#
# Home Assistant sends them with the `hassio.app_stdin` action, which only
# administrators may use:
#
#   action: hassio.app_stdin
#   data:
#     app: <this app's slug>
#     input: devices
#
# It sends `input` as JSON, one message per line: text arrives as "devices",
# a mapping as {"args": [...]}. Plain text lines work too.
#
#   pair                         a new pairing code (pair.sh now)
#   devices                      any other text is a torrential command line,
#   devices remove 3f9a0c2e      split at spaces; "torrential" in front is
#   torrential status            optional. Nothing is run by a shell.
#   {args: [indexers, add, http://…, --key, …]}
#                                the exact arguments, for ones with spaces
set -u

# A command that takes longer than this is stopped, so that the next one runs.
LIMIT=300

log() { echo "[command] $*"; }
yaml() { yq -p json -o yaml "$1" 2>/dev/null; }

usage() {
  log "Send one of these with the hassio.app_stdin action:"
  log "  pair                     a new pairing code"
  log "  devices                  the paired devices"
  log "  devices remove <id>      lock a device out"
  log "  <any torrential command> such as: status, indexers, setup --screen tv"
  log "  {args: [...]}            the exact arguments, for ones with spaces"
  log "torrential --help lists the commands."
}

# shown ARG... -> the command line as the log shows it, without API keys.
shown() {
  out="torrential"
  hide=false
  for arg in "$@"; do
    if [ "$hide" = true ]; then
      arg="…"
      hide=false
    else
      case "$arg" in
        --key) hide=true ;;
        --key=*) arg="--key=…" ;;
      esac
    fi
    case "$arg" in
      *[[:space:]]* | "") out="$out '$arg'" ;;
      *) out="$out $arg" ;;
    esac
  done
  printf '%s' "$out"
}

running() {
  [ "$(torrential engine status --json 2>/dev/null | yaml '.engine // ""')" = "running" ]
}

# run ARG... -> run one command: the arguments after `torrential`.
run() {
  [ "${1:-}" = torrential ] && shift
  if [ "$#" -eq 0 ] || [ "$1" = help ]; then
    usage
    return
  fi

  case "$1" in
    connect) why="it would point this app's command line at another engine" ;;
    server) why="this app already runs torrential as a server" ;;
    update) why="the app updates torrential: update the app in Home Assistant" ;;
    tui | web | play) why="it needs a screen or a media player on this machine" ;;
    skill | completions) why="it is for a computer you work on" ;;
    engine)
      case "${2:-}" in
        status | "" | -h | --help) why="" ;;
        *) why="the app starts and stops the engine: restart the app instead" ;;
      esac
      ;;
    *) why="" ;;
  esac
  if [ -n "$why" ]; then
    log "Not running $(shown "$@"): $why."
    return
  fi

  # The command line starts an engine of its own when none runs.
  if ! running; then
    log "torrential isn't running yet, so $(shown "$@") wasn't run. Send it again in a moment."
    return
  fi

  if [ "$1" = pair ] && [ "$#" -eq 1 ]; then
    /ha/pair.sh now
    return
  fi

  log "$(shown "$@")"
  NO_COLOR=1 TERM=dumb timeout "$LIMIT" torrential "$@" </dev/null 2>&1
  status=$?
  case "$status" in
    0) log "done" ;;
    124) log "stopped after ${LIMIT}s" ;;
    *) log "failed (exit $status)" ;;
  esac
}

# handle LINE -> run what one line of stdin asks for.
handle() {
  line="$1"
  case "$(printf '%s' "$line" | yaml 'type')" in
    '!!str')
      text="$(printf '%s' "$line" | yaml '.')"
      ;;
    '!!map')
      if [ "$(printf '%s' "$line" | yaml '.args | type')" != '!!seq' ]; then
        log "A mapping needs args, a list of arguments, such as {args: [devices, remove, 3f9a0c2e]}."
        return
      fi
      if [ "$(printf '%s' "$line" | yaml '[.args[] | select(tag == "!!map" or tag == "!!seq")] | length')" != 0 ]; then
        log "Each of args must be one word or value, not a list or a mapping."
        return
      fi
      count="$(printf '%s' "$line" | yaml '.args | length')"
      set --
      i=0
      while [ "$i" -lt "$count" ]; do
        set -- "$@" "$(printf '%s' "$line" | yaml ".args[$i]")"
        i=$((i + 1))
      done
      run "$@"
      return
      ;;
    '')
      # Not JSON: plain text, from something other than Home Assistant.
      text="$line"
      ;;
    *)
      log "Send text, such as devices, or a mapping with args."
      return
      ;;
  esac
  set -f
  # shellcheck disable=SC2086 # split into words on purpose, without globbing
  set -- $text
  set +f
  run "$@"
}

while IFS= read -r line || [ -n "$line" ]; do
  case "$line" in
    *[![:space:]]*) handle "$line" ;;
  esac
done
