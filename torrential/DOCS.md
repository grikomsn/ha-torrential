# torrential

This app runs [torrential](https://github.com/nexxeln/torrential) as a server
on Home Assistant. You search for a film or a show in its web app, press Play,
and watch it on a phone, a computer or a TV while it downloads. torrential
never seeds: it uploads nothing, and a download stops when it finishes.
Download only what you have the right to.

On the home network it works with no setup at `http://homeassistant.local:47919`.
To watch away from home without opening router ports, the app can also run
either or both of:

- **Cloudflare Tunnel** on a domain or subdomain of your choice
  (`tv.example.com`).
- **Tailscale** as its own tailnet node (`torrential.tail1234.ts.net`), for
  tailnet devices only, or with Funnel for the public internet.

> This app is not made or supported by the torrential project. Report problems
> with the app here.

## Install

1. In Home Assistant go to **Settings → Apps → Install app**, open the
   three-dot menu, choose **Repositories** and add
   `https://github.com/grikomsn/ha-torrential`.
2. Install **torrential**. Home Assistant downloads the prebuilt image
   (`ghcr.io/grikomsn/ha-torrential`, signed with Cosign).
3. Start the app, then press **Open Web UI**. That opens torrential's page in
   Home Assistant, where you pair your devices. Turn on **Show in sidebar** to
   keep it a click away.

## First run: pair a device

torrential has no accounts. A device gets in with a six-digit code, and holds
a cookie from then on. A device that isn't paired sees the pairing page and
nothing else. Only the server itself can make a code, and a paired device
can't add or remove others.

### On torrential's page in Home Assistant

Press **Open Web UI** on the app's page (**Settings → Apps → torrential**), or
choose **torrential** in the sidebar if you turned on **Show in sidebar**:

- **Make a pairing code** shows the code, a QR code for a phone's camera, and
  the addresses to open on a TV. The code works for 10 minutes and pairs one
  device. The page says so when it has.
- **Paired devices** lists each device, when it was last seen and from where,
  and **Remove** locks one out at once.
- The addresses at the top are where torrential answers: on the home
  network, and at `domain` when it is set. An `https://` address has a
  **Copy** button instead of a link: paste it into the browser's address bar
  (see [Troubleshooting](#troubleshooting) for why).

Only Home Assistant administrators see the page. It is served on Home
Assistant's internal network, port 47920 of the Supervisor's bridge, and
answers only Home Assistant's own proxy, so the home network can't reach it.

### In the Log tab

While no device is paired, the app also prints a code in the **Log** tab at
every start:

```text
[pairing] Pair a phone, computer or TV. The code works for 10 minutes:
[pairing]   open  http://homeassistant.local:47919/pair#482913
[pairing]   or    http://homeassistant.local:47919  and enter  482913
[pairing]   or    http://192.168.1.23:47919  on the home network
```

Open the link on the device, or open the address and type the code. To print
a new code without a restart, send `pair` to the app (see
[Commands from Home Assistant](#commands-from-home-assistant)). With
`pair_on_start` on, a code is printed at every start, not only while no
device is paired.

## Options

| Option | Description |
| --- | --- |
| `domain` | The one public address, for example `tv.example.com`. `https://` is added for you. Pairing links use it. Needed for Cloudflare Tunnel and for HTTPS on Tailscale. Leave empty on the home network. |
| `downloads_dir` | Where downloads you keep are saved: a folder inside `/media` or `/share`. Default `/media/torrential`. |
| `plays_max` | The most space that what you watch may take up, such as `20GiB`, or `none`. Default `20GiB`. |
| `pair_on_start` | Print a pairing code in the log at every start, not only while no device is paired. The app's page makes codes at any time without it. |
| `mdns_hostname` | An extra name on the home network, such as `couch-potato` for `http://couch-potato.local:47919`. See [A name of its own](#a-name-of-its-own). |
| `cloudflare_tunnel_token` | Turns on the built-in Cloudflare Tunnel. |
| `tailscale`, `tailscale_auth_key`, `tailscale_hostname`, `tailscale_funnel` | Turn on the built-in Tailscale node. |
| `debug` | Also show the Tailscale daemon's log. |
| `env_vars` | Extra environment variables for torrential, cloudflared and Tailscale. |

torrential answers HTTPS at **one** address only, the one in `domain`. A
browser that reaches it through any other HTTPS name gets the pairing page but
can't pair. Plain HTTP works at any name, which is how the home network and
the tailnet address below work next to a Cloudflare `domain`.

The app writes `domain`, `downloads_dir` and `plays_max` into torrential's
own `config.yaml` (`public_address`, `downloads.dir` and `plays.max`) at every
start. Everything else in that file is left alone.

## Option A: Cloudflare Tunnel on your own domain

Needs a domain whose DNS is on Cloudflare.

1. In the Cloudflare dashboard open **Zero Trust → Networks → Connectors
   (Tunnels) → Create a tunnel**, choose **Cloudflared**, and name it.
2. Copy the token from the install command (the long string after
   `--token`). Skip the install step; this app runs cloudflared itself.
3. Add a **published application** (public hostname) route:
   - Subdomain and domain: whatever you want, e.g. `tv` + `example.com`.
   - Service: `HTTP` and `localhost:47919`.
   - Leave **HTTP Host Header** empty. torrential tells a visitor from the
     tunnel apart from the server itself by the hostname it is asked for.
   Cloudflare creates the DNS record for you.
4. In the app, set `cloudflare_tunnel_token` to the token and `domain` to the
   hostname from step 3, then (re)start the app. The log should show
   `Registered tunnel connection`, and the pairing link now starts with
   `https://tv.example.com`.

Things to know:

- The hostname is public. Anyone can open its pairing page, and nobody gets
  further without a code from your log. A code stops working after five wrong
  tries or ten minutes.
- Each tunnel token should be used by one running app only.
- Cloudflare's [service-specific terms](https://www.cloudflare.com/service-specific-terms-application-services/)
  limit serving video through its network on the Free, Pro and Business
  plans. Read them before you watch films through a tunnel. Tailscale has no
  such limit.

## Option B: Tailscale

The app joins your tailnet as a separate machine (default name `torrential`).
This is independent of the Tailscale app you may already run for Home
Assistant.

1. In the Tailscale admin console under **DNS**, enable **MagicDNS**.
2. In the app, turn on `tailscale`. Either paste an auth key into
   `tailscale_auth_key`, or leave it empty and open the login URL that appears
   in the **Log** tab. Start the app.
3. The log prints the address, for example
   `Reachable on your tailnet at http://torrential.tail1234.ts.net:47919`.
   Open it on a tailnet device and pair. Use the name, not the node's
   `100.x` address, which Tailscale Serve doesn't answer for.
4. In the Tailscale admin console, disable key expiry for the new machine so
   it doesn't drop off the tailnet.

That address is plain HTTP inside Tailscale's encrypted connection, and it
works whatever `domain` is set to.

### HTTPS and Funnel

For `https://torrential.tail1234.ts.net`, or to reach it from the public
internet with Funnel:

1. In the Tailscale admin console under **DNS**, enable **HTTPS
   Certificates**.
2. For Funnel, allow it in the tailnet policy file, for example:

   ```json
   "nodeAttrs": [{ "target": ["autogroup:member"], "attr": ["funnel"] }]
   ```

3. Set `domain` to the full name the log printed
   (`torrential.tail1234.ts.net`), turn on `tailscale_funnel` if you want
   Funnel, and restart the app.

Because torrential answers HTTPS at one address, this only works while
`domain` is the node's name. With `domain` set to a Cloudflare hostname, the
tailnet keeps the `http://…:47919` address and Funnel stays off; the log says
so.

If a machine with the same name already exists in your tailnet, the new one
gets a suffix like `torrential-1`. Remove the old machine first to keep the
name. The first Funnel request can take a few minutes while Tailscale
provisions the certificate and public DNS.

### What else the node exposes

This app runs on the host's network (see below), so its Tailscale node is, in
effect, the Home Assistant host. Other tailnet devices that your tailnet
policy lets reach the node can also connect to other ports that are open on
the host, such as Home Assistant itself on 8123. With the default policy that
is every device in your tailnet. To limit the node to torrential, give it a
tag and grant only its two ports:

```json
"tagOwners": { "tag:torrential": ["autogroup:admin"] },
"grants": [
  { "src": ["autogroup:member"], "dst": ["tag:torrential"], "ip": ["tcp:443", "tcp:47919"] }
]
```

Funnel only ever exposes port 443.

## The host's network

torrential needs the host's network: it finds TVs for **Play on TV** by
multicast on the home network, the TV then fetches the film from it, and
pairing links name the host's own addresses. So:

- It listens on port **47919** on the Home Assistant host, which can't be
  changed, and on a port of its choosing for BitTorrent.
- Every device on the home network can open the pairing page. Without a code
  that is all it gets.
- torrential takes a request from `127.0.0.1` for the server itself, which
  needs no pairing, unless the request carries `X-Forwarded-For` or names the
  `domain`. The built-in tunnels both qualify. If you put **another** proxy
  on the Home Assistant host in front of it, make sure it sends
  `X-Forwarded-For`, or everyone it lets through skips pairing. The same goes
  for anything that passes outside connections to `127.0.0.1` as they are,
  which the Tailscale app for Home Assistant does in userspace networking
  mode.

### A name of its own

Because the app shares the host's network, the only `.local` name on the home
network is Home Assistant's own, so torrential is at
`http://homeassistant.local:47919`. Set `mdns_hostname` to, say,
`couch-potato` and the app also answers for `couch-potato.local`, with the
host's addresses on the home network. Home Assistant keeps its name, and the
pairing lines in the log name the new one too.

- The name is announced on the interfaces that have a default route, so not
  on the Docker networks or Tailscale, and it follows address changes.
- If another machine already has the name, the app says so in the log and
  doesn't announce it.
- It is a name for other devices. On the Home Assistant machine itself, and
  in other apps, it doesn't resolve.
- mDNS doesn't cross VLANs or reach over Tailscale or Cloudflare, and some
  TV browsers don't look up `.local` names at all. The IP address in the log
  always works.

## Downloads and disk space

- **Downloads**, what you choose to keep, are saved in `downloads_dir`. The
  default, `/media/torrential`, shows up in Home Assistant's media browser
  and in the Samba share. The folder can be on network storage you added to
  Home Assistant.
- **Names outside plain ASCII**, with letters such as `é` or `日`, are saved
  with a `.` or `_` for each of them: `Français.mkv` becomes `Fran.ais.mkv`.
  That goes for `downloads_dir` too, so `/media/Películas` ends up as
  `/media/Pel.culas`. Use a plain name there; the log warns about others.
  Don't set `LANG` in `env_vars` once you have downloads: the ones saved
  under such names are then listed, but not found.
- **Removed downloads** are moved to `<downloads_dir>/Trash`, not deleted.
  Empty that folder yourself to get the space back.
- **Plays**, what you watch, go to the app's private data folder.
  When they take up more than `plays_max`, torrential deletes the ones
  watched longest ago, but never the film you watched last or a title you
  saved.
- torrential always leaves some of the disk free (2%, at least 2 GiB).
- The first time a file needs converting for the browser, torrential fetches
  ffmpeg into its cache.

## Running torrential commands

torrential has a command line for what its web app has no button for, such as
adding indexers or changing how titles are ranked. There are three ways to
use it with this app.

### From your own computer

The command line can drive the engine on another machine. Install torrential
on your computer and connect it to the app once, with a code from the app's
page:

```sh
curl -fsSL https://raw.githubusercontent.com/nexxeln/torrential/main/install.sh | sh
torrential connect http://homeassistant.local:47919/pair#482913
```

`connect` takes the pairing link, or the address and `--code 482913`. Your
computer is then a paired device, and from then on its commands run on Home
Assistant: `torrential search`, `get`, `status`, `pause`, `rm`, `tv`,
`indexers` and the rest. `torrential connect --local` goes back to your computer's own engine.

As a paired device it can't add or remove devices, choose a download folder
(downloads go to `downloads_dir`) or read a `.torrent` file on Home
Assistant. Use the app's page for devices, and a magnet link or URL for a
torrent.

### Commands from Home Assistant

The app runs a command sent to it with the **`hassio.app_stdin`** action and
prints its output in the **Log** tab. Only administrators may use the action.
Try it in **Settings → Developer tools → Actions**, in YAML mode:

```yaml
action: hassio.app_stdin
data:
  app: abcd1234_torrential  # the app's slug
  input: devices
```

The slug is the part of the app page's address just before `/info`. On a Home
Assistant release older than the one that renamed add-ons to apps, the
action is `hassio.addon_stdin` and the key is `addon:` instead of `app:`.

`input` is a torrential command line, without `torrential` in front:

| Input | Does |
| --- | --- |
| `pair` | Prints a new pairing code, as at first start. |
| `devices` | Lists the paired devices. |
| `devices remove 3f9a0c2e` | Locks a device out. |
| `indexers` | Lists the indexers. |
| `setup --screen tv --playback hevc` | Ranks titles for a 1080p TV that plays HEVC. |
| `setup --language hindi` | Plays films and shows in Hindi when a source has it. `auto` goes back to the language each was made in. |
| `status` | Lists the downloads. |
| `help` | Lists these. |

The input is split at spaces and isn't run by a shell. For an argument with
spaces in it, give the arguments as a list:

```yaml
input:
  args: [indexers, add, "http://homeassistant.local:9696", --key, "<api key>"]
```

The log shows each command line with the value after `--key` hidden, then the
output, then `done` or `failed`. A command is stopped after five minutes.
Commands that would get in the way of the app, such as `update`, `connect`,
`server`, `tui` or `engine stop`, are refused with the reason.

You can put an action like this in a script or behind a dashboard button,
such as one that runs `pair`.

### With Docker on the host

With a shell on the host that has Docker access, for example the *Advanced
SSH & Web Terminal* app with protection mode off, the command line runs
inside the app's container as the server itself:

```sh
docker exec -it "$(docker ps -qf name=torrential)" torrential devices
```

### Private and local trackers

To search trackers torrential lacks, run Prowlarr or Jackett and give
torrential its address and API key, from your computer once it is connected:

```sh
torrential indexers add http://homeassistant.local:9696 --key <api key>
```

or from Home Assistant with `hassio.app_stdin` and the `args` list above. The
key is kept in torrential's `config.yaml`, in the app's data folder.

torrential refuses some servers with a certificate of your own, even one your
other programs accept. Use the server's `http://` address on the home network
then.

## Backups and updates

- Home Assistant backups include this app's data folder: torrential's
  `config.yaml` (with indexer keys), its database of paired devices and
  downloads, and the Tailscale state. The app is stopped briefly while it is
  backed up (`backup: cold`). Plays and the cache are left out.
- Downloads are in Home Assistant's media (or share) folder, so they are in a
  backup only when you include that folder.
- The app version follows the torrential release it is built on, with a
  fourth number for packaging-only changes (`0.7.0.1`). Updates download a
  new prebuilt image; torrential's own updater is off. Release notes:
  <https://github.com/grikomsn/ha-torrential/releases>.

## Troubleshooting

- **App stops right after start:** the log says which option is wrong, for
  example `plays.max "lots" is not a size`.
- **No pairing code in the log:** codes are printed at start while no
  device is paired, or with `pair_on_start`. Make one on the app's page, or
  send `pair` with `hassio.app_stdin`, instead of restarting.
- **The app's page doesn't open:** the log says `could not listen on
  172.30.32.1:47920` when something else on the host uses port 47920 on Home
  Assistant's internal network. torrential itself keeps working; pair from
  the log with `hassio.app_stdin` and `pair`.
- **"torrential answers only at its own address" when you open it over
  HTTPS:** torrential refuses an HTTPS visit that a link on another website
  started, such as one on Home Assistant's pages, a dashboard or a chat app.
  Type or paste the address into the address bar, open a bookmark, or scan
  the QR code; those work. A link to a plain `http://` address isn't affected.
- **Pairing fails with "torrential answers only at its own address":** you
  opened it at an HTTPS name that isn't `domain`. Use the `domain` address,
  or a plain HTTP one.
- **Port 47919 is taken:** the port can't be changed, so stop whatever else
  uses it on the Home Assistant host.
- **Logs:** the Log tab shows torrential, cloudflared and the Tailscale
  login/serve steps. Turn on `debug` for the Tailscale daemon too.
- **`tailscale serve failed`:** enable MagicDNS, and HTTPS certificates when
  `domain` is the node's name. **`tailscale funnel failed`:** add the `funnel`
  node attribute.
- **The web app stays blank on a TV:** the browser of some TVs of 2023
  (Chromium 94) can't run it. Use **Play on TV** from a phone or computer.
- **Searches fail with `unsupported scheme https`:** the proxy in
  `HTTPS_PROXY` has an address that starts with `https://`, which torrential
  can't use. Give one that starts with `http://`.
- **torrential doesn't start after the update to 0.9.0, and the log says the
  disk is too full:** it copies its database first and needs room for that.
  Nothing was changed; free some space and start the app again.
- **Play on TV finds no TV:** the TV and Home Assistant must be on the same
  network segment; DLNA discovery doesn't cross VLANs or reach over Tailscale
  or Cloudflare.
