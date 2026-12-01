#!/bin/sh
# Starts the image the way the Supervisor does, with the options in
# /data/options.json, and checks what the packaging relies on: above all that
# torrential makes a request that came through a proxy on 127.0.0.1 (as
# cloudflared and Tailscale Serve send them) pair before it gets in.
#
# Usage: smoke_test.sh IMAGE
set -eu

image="$1"
name=ha-torrential-smoke
host=tv.example.test
proxied="X-Forwarded-For: 203.0.113.9"

cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm -f "$name" >/dev/null 2>&1 || true
}
fail() {
  echo "FAIL: $*" >&2
  docker logs "$name" 2>&1 | tail -n 60 >&2 || true
  cleanup
  exit 1
}

# send REQUEST [PORT] -> the answer to a raw HTTP request (\r\n written out)
# sent over loopback from inside the container, which has bash but no curl.
send() {
  # shellcheck disable=SC2016 # expanded by the inner bash
  docker exec -e REQUEST="$1" -e PORT="${2:-47919}" "$name" bash -c 'exec 3<>/dev/tcp/127.0.0.1/$PORT && printf "$REQUEST" >&3 && cat <&3' 2>/dev/null || true
}
# status PATH [HEADER...] -> the status code of a GET with exactly these headers.
status() {
  path="$1"
  shift
  headers=""
  for header in "$@"; do headers="$headers$header\r\n"; done
  send "GET $path HTTP/1.1\r\n${headers}Connection: close\r\n\r\n" | head -n 1 | cut -d ' ' -f 2
}
# expect CODE DESCRIPTION PATH [HEADER...]
expect() {
  want="$1"
  what="$2"
  shift 2
  got="$(status "$@")"
  [ "$got" = "$want" ] || fail "$what: got ${got:-no answer}, expected $want"
  echo "ok: $what ($got)"
}

cleanup
docker run --rm -i -v "$name:/data" --entrypoint sh "$image" -c 'cat > /data/options.json' <<EOF
{"domain":"$host","downloads_dir":"/media/torrential","plays_max":"5GiB","pair_on_start":false,"mdns_hostname":"smoke-alias","cloudflare_tunnel_token":"","tailscale":false,"tailscale_hostname":"torrential","tailscale_funnel":false,"debug":false,"env_vars":[]}
EOF
docker run -d --init --name "$name" -v "$name:/data" "$image" >/dev/null

i=0
until [ "$(status /.well-known/torrential "Host: 127.0.0.1:47919")" = "200" ]; do
  i=$((i + 1))
  [ "$i" -ge 45 ] && fail "torrential did not answer the watchdog URL"
  sleep 2
done
echo "ok: watchdog URL answers after ~$((i * 2))s"

docker exec "$name" grep -qx "public_address: https://$host" /data/config/config.yaml || fail "config.yaml has no public_address"
docker exec "$name" grep -q "dir: /media/torrential" /data/config/config.yaml || fail "config.yaml has no downloads.dir"
echo "ok: options are in config.yaml"

expect 200 "the machine itself needs no pairing" /api/devices "Host: 127.0.0.1:47919"
expect 401 "a proxied request has to pair" /api/devices "Host: $host" "$proxied"
expect 401 "a proxied request can't pass for the machine by its Host" /api/devices "Host: 127.0.0.1:47919" "$proxied"
expect 303 "a proxied visitor is sent to the pairing page" / "Host: $host" "$proxied"

i=0
until code="$(docker logs "$name" 2>&1 | sed -n "s#.*https://$host/pair\#\([0-9]\{6\}\)\$#\1#p" | tail -n 1)" && [ -n "$code" ]; do
  i=$((i + 1))
  [ "$i" -ge 30 ] && fail "no pairing code for https://$host in the log"
  sleep 2
done
echo "ok: the log shows a pairing link for https://$host"
docker logs "$name" 2>&1 | grep -q '^\[mdns\] announcing smoke-alias.local as ' || fail "smoke-alias.local was not announced"
docker logs "$name" 2>&1 | grep -q '^\[pairing\]   or    http://smoke-alias.local:47919 ' || fail "the pairing lines don't name smoke-alias.local"
echo "ok: mdns_hostname is announced and named in the pairing lines"

body="{\"code\":\"$code\"}"
answer="$(send "POST /api/pair HTTP/1.1\r\nHost: $host\r\n$proxied\r\nOrigin: https://$host\r\nContent-Type: application/json\r\nContent-Length: ${#body}\r\nConnection: close\r\n\r\n$body")"
printf '%s' "$answer" | head -n 1 | grep -q " 200 " || fail "pairing through https://$host was refused: $(printf '%s' "$answer" | head -n 1)"
printf '%s' "$answer" | grep -qi '^set-cookie: torrential_device=.*; Secure' || fail "pairing through https://$host gave no Secure cookie"
echo "ok: a device pairs through https://$host and gets a Secure cookie"

# Commands sent with hassio.app_stdin arrive on stdin as JSON, one per line.
out="$(printf '%s\n' '"pair"' '{"args":["devices","--json"]}' '"torrential update"' \
  '"indexers add http://127.0.0.1:9/ --key smoke-secret"' 'help' |
  docker exec -i "$name" /ha/commands.sh 2>&1)"
printf '%s\n' "$out" | grep -q "^\[pairing\]   open  https://$host/pair#[0-9]\{6\}\$" || fail "the pair command made no code: $out"
printf '%s\n' "$out" | grep -q '^\[command\] torrential devices --json$' || fail "a command given as args did not run: $out"
printf '%s\n' "$out" | grep -q '"devices":\[{' || fail "devices --json printed no device: $out"
printf '%s\n' "$out" | grep -q '^\[command\] Not running torrential update: ' || fail "update was not refused: $out"
printf '%s\n' "$out" | grep -q '^\[command\] torrential indexers add http://127.0.0.1:9/ --key …$' || fail "the command line was not shown: $out"
printf '%s\n' "$out" | grep -q 'smoke-secret' && fail "an API key reached the log: $out"
printf '%s\n' "$out" | grep -q '^\[command\] Send one of these' || fail "help printed no usage: $out"
echo "ok: commands on stdin run torrential, refuse what would break the app, and hide API keys"

# The app's page. In Home Assistant it listens on the Supervisor bridge for the
# Supervisor alone; here two more copies listen on loopback.
docker exec -d "$name" torrential-panel --listen 127.0.0.1:47921 --allow 127.0.0.1 --domain "https://$host"
docker exec -d "$name" torrential-panel --listen 127.0.0.1:47922 --allow 192.0.2.1
i=0
until send "GET / HTTP/1.1\r\nHost: panel\r\nConnection: close\r\n\r\n" 47921 | head -n 1 | grep -q " 200 "; do
  i=$((i + 1))
  [ "$i" -ge 15 ] && fail "the panel did not start"
  sleep 1
done
list="$(send "GET /api/devices HTTP/1.1\r\nHost: panel\r\nConnection: close\r\n\r\n" 47921)"
printf '%s' "$list" | head -n 1 | grep -q " 200 " || fail "the panel could not list devices: $list"
printf '%s' "$list" | grep -q '"devices":\[{' || fail "the panel lists no device: $list"
printf '%s' "$list" | grep -q "\"url\":\"https://$host\"" || fail "the panel has no link to https://$host: $list"
offer="$(send "POST /api/devices/add HTTP/1.1\r\nHost: panel\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}" 47921)"
printf '%s' "$offer" | grep -q '"qr":\["[01]' || fail "the panel made no code with a QR code: $offer"
form="$(send "POST /api/devices/add HTTP/1.1\r\nHost: panel\r\nContent-Type: text/plain\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}" 47921)"
printf '%s' "$form" | head -n 1 | grep -q " 415 " || fail "the panel took a POST that isn't JSON: $(printf '%s' "$form" | head -n 1)"
gone="$(send "POST /api/devices/remove HTTP/1.1\r\nHost: panel\r\nContent-Type: application/json\r\nContent-Length: 15\r\nConnection: close\r\n\r\n{\"id\":\"00000000\"}" 47921)"
printf '%s' "$gone" | grep -q '"message"' || fail "removing an unknown device gave no message: $gone"
refused="$(send "GET /api/devices HTTP/1.1\r\nHost: panel\r\nConnection: close\r\n\r\n" 47922 | head -n 1)"
printf '%s' "$refused" | grep -q " 403 " || fail "a panel that allows another client answered: ${refused:-no answer}"
echo "ok: the panel lists devices, makes codes with a QR code, and answers only its allowed client"

docker restart "$name" >/dev/null
i=0
until docker logs "$name" 2>&1 | grep -q '^\[pairing\] 1 paired device'; do
  i=$((i + 1))
  [ "$i" -ge 45 ] && fail "after a restart the paired device is gone, or a new code was made"
  sleep 2
done
echo "ok: the device stays paired across a restart, and no new code is made"

cleanup
echo "All checks passed."
