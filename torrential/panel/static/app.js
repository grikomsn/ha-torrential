"use strict";

// Paths are relative: Home Assistant serves this page under
// /api/hassio_ingress/<token>/, and the requests go there too.
(function () {
  var POLL_MS = 3000;
  var $ = function (id) { return document.getElementById(id); };
  var state = null;
  var busy = false;
  // The device whose Remove was pressed once, kept across refreshes.
  var confirming = null;
  var confirmTimer = null;
  var linksShown = false;

  function request(method, path, body) {
    var options = { method: method, headers: {}, credentials: "same-origin", cache: "no-store" };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().catch(function () { return {}; }).then(function (json) {
        if (!response.ok) {
          var message = (json && json.error && json.error.message) || "Request failed (" + response.status + ")";
          throw new Error(message);
        }
        return json;
      });
    });
  }

  function problem(message) {
    var el = $("problem");
    el.textContent = message ? sentence(message) : "";
    el.hidden = !message;
  }

  function sentence(text) {
    text = String(text).trim();
    text = text.charAt(0).toUpperCase() + text.slice(1);
    return /[.?!]$/.test(text) ? text : text + ".";
  }

  // torrential refuses an HTTPS visit that a page on another site started,
  // such as a click on this page inside Home Assistant (browsers say so in
  // Sec-Fetch-Site, which they send over HTTPS only). So an HTTPS address is
  // offered to copy and paste into the address bar, which it accepts; a plain
  // HTTP one stays a link.
  function address(url, label) {
    var text = url.replace(/^https?:\/\//, "");
    if (!/^https:/i.test(url)) {
      var a = document.createElement("a");
      a.href = url;
      a.target = "_blank";
      a.rel = "noopener";
      a.textContent = text;
      if (label) appendLabel(a, label);
      return a;
    }
    $("https-note").hidden = false;
    var box = document.createElement("span");
    box.className = "copy";
    var shown = document.createElement("span");
    shown.className = "address";
    shown.textContent = text;
    box.appendChild(shown);
    if (label) appendLabel(box, label);
    var button = document.createElement("button");
    button.type = "button";
    button.textContent = "Copy";
    button.title = "Copy " + url + ", then paste it into the address bar";
    button.addEventListener("click", function () {
      copy(url, shown).then(function (copied) {
        button.textContent = copied ? "Copied" : "Selected";
        setTimeout(function () { button.textContent = "Copy"; }, 2000);
      });
    });
    box.appendChild(button);
    return box;
  }

  function appendLabel(el, label) {
    el.appendChild(document.createTextNode(" "));
    var small = document.createElement("small");
    small.textContent = "(" + label.toLowerCase() + ")";
    el.appendChild(small);
  }

  // copy URL -> true once it is on the clipboard. Home Assistant's frame may
  // not allow that, and then the text is selected for the person to copy.
  function copy(url, shown) {
    var select = function () {
      var range = document.createRange();
      range.selectNodeContents(shown);
      var selection = window.getSelection();
      selection.removeAllRanges();
      selection.addRange(range);
      return false;
    };
    if (!navigator.clipboard || !navigator.clipboard.writeText) return Promise.resolve(select());
    return navigator.clipboard.writeText(url).then(function () { return true; }, select);
  }

  function link(el, url) {
    el.textContent = "";
    el.appendChild(address(url));
  }

  function ago(seconds) {
    var diff = Math.max(0, Date.now() / 1000 - seconds);
    if (diff < 90) return "just now";
    if (diff < 3600) return Math.round(diff / 60) + " min ago";
    if (diff < 86400 * 2) return Math.round(diff / 3600) + " h ago";
    return Math.round(diff / 86400) + " days ago";
  }

  function qr(rows) {
    var size = rows.length;
    var quiet = 4;
    var full = size + quiet * 2;
    var ns = "http://www.w3.org/2000/svg";
    var svg = document.createElementNS(ns, "svg");
    svg.setAttribute("viewBox", "0 0 " + full + " " + full);
    svg.setAttribute("shape-rendering", "crispEdges");
    var d = "";
    for (var y = 0; y < size; y++) {
      for (var x = 0; x < size; x++) {
        if (rows[y].charAt(x) === "1") d += "M" + (x + quiet) + " " + (y + quiet) + "h1v1h-1z";
      }
    }
    var path = document.createElementNS(ns, "path");
    path.setAttribute("d", d);
    path.setAttribute("fill", "#000000");
    svg.appendChild(path);
    return svg;
  }

  function showLinks(links) {
    if (linksShown || !links || !links.length) return;
    linksShown = true;
    var nav = $("links");
    links.forEach(function (l) {
      nav.appendChild(address(l.url, l.label));
    });
  }

  var shownCode = null;
  function showOffer(offer) {
    var live = offer && offer.expires_at > Date.now() / 1000;
    $("offer").hidden = !live;
    $("no-offer").hidden = !!live;
    $("make").textContent = live ? "Make a new code" : "Make a pairing code";
    if (!live) { shownCode = null; return; }
    if (shownCode !== offer.code) {
      shownCode = offer.code;
      $("code").textContent = offer.code.replace(/^(\d{3})(\d{3})$/, "$1 $2");
      var box = $("qr");
      box.textContent = "";
      if (offer.qr && offer.qr.length) box.appendChild(qr(offer.qr));
      link($("pair-url"), offer.url);
      link($("address"), offer.address);
      var lan = offer.lan_address && offer.lan_address !== offer.address;
      $("lan-row").hidden = !lan;
      if (lan) link($("lan"), offer.lan_address);
      $("tailnet-row").hidden = !offer.tailnet_address;
      if (offer.tailnet_address) link($("tailnet"), offer.tailnet_address);
    }
    tick();
  }

  function tick() {
    if (!state || !state.offer) return;
    var left = Math.round(state.offer.expires_at - Date.now() / 1000);
    if (left <= 0) { showOffer(null); return; }
    var m = Math.floor(left / 60), s = left % 60;
    $("expires").textContent = "Works for " + m + ":" + (s < 10 ? "0" : "") + s + " more.";
  }

  function showDevices(devices) {
    var list = $("devices");
    list.textContent = "";
    $("none").hidden = devices.length > 0;
    $("devices-title").textContent = "Paired devices" + (devices.length ? " (" + devices.length + ")" : "");
    devices.slice().reverse().forEach(function (device) {
      var li = document.createElement("li");
      var about = document.createElement("div");
      var name = document.createElement("div");
      name.className = "name";
      name.textContent = device.name || "Device";
      var meta = document.createElement("div");
      meta.className = "muted";
      var seen = "last seen " + ago(device.seen_at) + (device.seen_from ? " from " + device.seen_from : "");
      meta.textContent = "Paired " + ago(device.added_at) + " · " + seen + " · ";
      var code = document.createElement("code");
      code.textContent = device.id;
      meta.appendChild(code);
      about.appendChild(name);
      about.appendChild(meta);

      var actions = document.createElement("div");
      actions.className = "actions";
      var remove = document.createElement("button");
      remove.type = "button";
      remove.className = "danger";
      remove.textContent = "Remove";
      if (confirming === device.id) {
        remove.classList.add("sure");
        remove.textContent = "Remove " + (device.name || "it") + "?";
      }
      remove.addEventListener("click", function () {
        clearTimeout(confirmTimer);
        if (confirming !== device.id) {
          confirming = device.id;
          remove.classList.add("sure");
          remove.textContent = "Remove " + (device.name || "it") + "?";
          confirmTimer = setTimeout(function () {
            confirming = null;
            if (state) showDevices(state.devices || []);
          }, 4000);
          return;
        }
        confirming = null;
        remove.disabled = true;
        busy = true;
        request("POST", "api/devices/remove", { id: device.id })
          .then(function (json) { problem(null); render(json); })
          .catch(function (error) { problem(error.message); remove.disabled = false; })
          .then(function () { busy = false; });
      });
      actions.appendChild(remove);

      li.appendChild(about);
      li.appendChild(actions);
      list.appendChild(li);
    });
  }

  function render(next) {
    var before = state;
    // The add and remove answers carry no links; keep the ones from the list.
    if (!next.links && before) next.links = before.links;
    state = next;
    var devices = next.devices || [];
    if (before && before.offer && !next.offer && devices.length > (before.devices || []).length) {
      var newest = devices[devices.length - 1];
      $("paired").textContent = "Paired " + (newest.name || "a device") + ".";
      $("paired").hidden = false;
    } else if (next.offer) {
      $("paired").hidden = true;
    }
    showLinks(next.links);
    var unreachable = $("unreachable");
    unreachable.textContent = next.unreachable ? sentence(next.unreachable) : "";
    unreachable.hidden = !next.unreachable;
    showOffer(next.offer);
    showDevices(devices);
  }

  function refresh() {
    if (busy || document.hidden) return;
    request("GET", "api/devices")
      .then(function (json) { problem(null); render(json); })
      .catch(function (error) { problem(error.message); });
  }

  $("make").addEventListener("click", function () {
    var button = $("make");
    button.disabled = true;
    busy = true;
    $("paired").hidden = true;
    request("POST", "api/devices/add", {})
      .then(function (json) { problem(null); render(json); })
      .catch(function (error) { problem(error.message); })
      .then(function () { button.disabled = false; busy = false; });
  });

  document.addEventListener("visibilitychange", refresh);
  setInterval(refresh, POLL_MS);
  setInterval(tick, 1000);
  refresh();
})();
