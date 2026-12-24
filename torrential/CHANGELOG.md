# Changelog

## 0.9.0

- torrential 0.9.0. Release notes: [0.8.0](https://github.com/nexxeln/torrential/releases/tag/v0.8.0), [0.8.1](https://github.com/nexxeln/torrential/releases/tag/v0.8.1), [0.9.0](https://github.com/nexxeln/torrential/releases/tag/v0.9.0).

## 0.7.1.1

- cloudflared 2026.12.2 (was 2026.11.2). It now needs TLS 1.3 to reach
  Cloudflare, so a firewall that inspects or downgrades TLS can stop the
  tunnel from connecting.
- Tailscale v1.106.6 (was v1.104.7) and yq 4.55.1 (was 4.54.3).
- The app's own programs are built with Go 1.27.5.
- torrential itself is unchanged, at 0.7.1.

## 0.7.1

- torrential 0.7.1. Release notes: [0.7.1](https://github.com/nexxeln/torrential/releases/tag/v0.7.1).

## 0.7.0.3

- The app's page offers an `https://` address to copy instead of as a link.
  torrential refuses an HTTPS visit that a link on another site starts, so a
  click from Home Assistant opened "torrential answers only at its own
  address" instead of torrential. Pasting it into the address bar works.
- The docs explain that error, and how to open torrential instead.

## 0.7.0.2

- torrential's own page in Home Assistant (**Open Web UI**, or the sidebar):
  make a pairing code with a QR code at any time, see the paired devices and
  remove them, without restarting the app. Only administrators see it, and it
  is served on Home Assistant's internal network only.
- Commands sent with the `hassio.app_stdin` action run torrential's command
  line, with the output in the Log tab: `pair` for a new code, `devices`,
  `indexers add …`, `setup …` and so on. API keys are hidden in the log, and
  commands that would get in the way of the app are refused.
- The docs explain how to drive the app from your own computer with
  `torrential connect`.
- **Open Web UI** now opens the app's page, which links to torrential at its
  own addresses, instead of guessing one from Home Assistant's address.

## 0.7.0.1

- New `mdns_hostname` option: an extra name on the home network, such as
  `couch-potato` for `http://couch-potato.local:47919`, next to Home
  Assistant's own. Off unless set.
- The pairing lines in the log name it too.

## 0.7.0

- First release, based on the official torrential 0.7.0 image, run as a server
  on the host's network.
- A pairing code is printed in the Log tab while no device is paired, and at
  every start with `pair_on_start`.
- Built-in cloudflared 2026.11.2 (Cloudflare Tunnel, token mode).
- Built-in Tailscale v1.104.7 (separate node; plain HTTP on the tailnet, and
  Serve or Funnel over HTTPS).
- Options for the public address, the downloads folder and the space for
  plays. Removed downloads go to a Trash folder in the downloads folder.
- Base images pinned by digest.
