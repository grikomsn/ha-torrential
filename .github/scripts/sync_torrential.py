"""Move the app to the newest torrential release it can safely take.

Run by .github/workflows/sync-torrential.yaml (see RELEASING.md). Standard
library only. It:

  1. lists torrential's GitHub releases newer than the tag in the Dockerfile,
     keeping those whose multi-arch image (amd64 + arm64) is on GHCR;
  2. rewrites the Dockerfile `FROM` (tag and index digest), `version` in
     config.yaml, the version in README.md and a new CHANGELOG section;
  3. decides whether a person has to look first: when the release is a
     breaking one (a major bump, or a minor bump before 1.0), or anything the
     packaging leans on changed upstream (the image's entrypoint, CMD,
     environment, user, working directory or ports, the config file format, or
     where torrential keeps its files).

Outputs (to $GITHUB_OUTPUT when set): `version` (empty when already
current), `review` (true/false). The pull request body goes to --body-file.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import sys
import urllib.error
import urllib.request
from pathlib import Path

UPSTREAM = "nexxeln/torrential"
IMAGE = f"ghcr.io/{UPSTREAM}"
APP = "torrential"
DOCKERFILE = Path(f"{APP}/Dockerfile")
CONFIG = Path(f"{APP}/config.yaml")
CHANGELOG = Path(f"{APP}/CHANGELOG.md")
README = Path("README.md")

FROM_RE = re.compile(
    r"^FROM ghcr\.io/nexxeln/torrential:(?P<tag>\d+\.\d+\.\d+)@(?P<digest>sha256:[0-9a-f]{64})$",
    re.M,
)
VERSION_RE = re.compile(r'^version: "[^"]*"$', re.M)
README_RE = re.compile(r"(\| torrential )\d+\.\d+\.\d+( with built-in)")
TAG_RE = re.compile(r"^v(\d+\.\d+\.\d+)$")

INDEX_TYPES = (
    "application/vnd.oci.image.index.v1+json, "
    "application/vnd.docker.distribution.manifest.list.v2+json"
)
MANIFEST_TYPES = (
    "application/vnd.oci.image.manifest.v1+json, "
    "application/vnd.docker.distribution.manifest.v2+json"
)
# What run.sh, pair.sh, commands.sh, the panel and the smoke test depend on in
# the upstream image's configuration (RELEASING.md, "The packaging leans on
# ...").
CONFIG_KEYS = ("Entrypoint", "Cmd", "Env", "User", "WorkingDir", "ExposedPorts", "Volumes")
# Upstream source files the packaging leans on, and what for.
# torrential is built from pkg/ since 0.9.0. The Rust files under crates/ are
# still in its repository, but nothing that ships is made from them. A file that
# is missing at either tag asks for a review too.
UPSTREAM_FILES = {
    "pkg/daemon/config.blood": "the config.yaml keys run.sh writes",
    "pkg/daemon/paths.blood": "where torrential keeps config.yaml and its files",
}


def key(version: str) -> tuple[int, ...]:
    return tuple(int(p) for p in version.split("."))


def http(url: str, headers: dict[str, str] | None = None) -> bytes:
    request = urllib.request.Request(url, headers={"User-Agent": "ha-torrential-sync", **(headers or {})})
    with urllib.request.urlopen(request, timeout=60) as response:
        return response.read()


def github(path: str) -> object:
    headers = {"Accept": "application/vnd.github+json"}
    token = os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN")
    if token:
        headers["Authorization"] = f"Bearer {token}"
    body = http(f"https://api.github.com/{path}", headers)
    return json.loads(body)


class Registry:
    def __init__(self) -> None:
        body = http(f"https://ghcr.io/token?scope=repository:{UPSTREAM}:pull")
        self.auth = {"Authorization": f"Bearer {json.loads(body)['token']}"}

    def get(self, path: str, accept: str | None = None) -> tuple[dict, str]:
        """The JSON at `path` and the sha256 digest of its exact bytes."""
        headers = dict(self.auth)
        if accept:
            headers["Accept"] = accept
        body = http(f"https://ghcr.io/v2/{UPSTREAM}/{path}", headers)
        return json.loads(body), f"sha256:{hashlib.sha256(body).hexdigest()}"

    def index(self, tag: str) -> tuple[str, dict] | None:
        """(digest, index) of a multi-arch tag with amd64 and arm64, else None."""
        try:
            index, digest = self.get(f"manifests/{tag}", INDEX_TYPES)
        except urllib.error.HTTPError as err:
            if err.code == 404:
                return None
            raise
        arches = {m.get("platform", {}).get("architecture") for m in index.get("manifests", [])}
        if not {"amd64", "arm64"} <= arches:
            return None
        return digest, index

    def runtime_config(self, index: dict) -> dict:
        amd64 = next(m for m in index["manifests"] if m["platform"]["architecture"] == "amd64")
        manifest, _ = self.get(f"manifests/{amd64['digest']}", MANIFEST_TYPES)
        blob, _ = self.get(f"blobs/{manifest['config']['digest']}")
        config = blob.get("config", {})
        return {k: config.get(k) for k in CONFIG_KEYS}


def breaking(old: str, new: str) -> str | None:
    """Why the step from `old` to `new` can break an install, if it can."""
    old_key, new_key = key(old), key(new)
    if new_key[0] != old_key[0]:
        return f"torrential {old} → {new} is a major release."
    if new_key[0] == 0 and new_key[1] != old_key[1]:
        return (
            f"torrential {old} → {new} is a minor release, and before 1.0 that can "
            "change the config file, the command line or the API."
        )
    return None


def upstream_lines(path: str, tag: str) -> list[str] | None:
    """`path` at a tag, without comments and blank lines."""
    try:
        body = http(f"https://raw.githubusercontent.com/{UPSTREAM}/v{tag}/{path}")
    except urllib.error.HTTPError:
        return None
    return [
        line.strip()
        for line in body.decode().splitlines()
        if line.strip() and not line.lstrip().startswith(("//", "#"))
    ]


def write_output(**values: str) -> None:
    for name, value in values.items():
        print(f"{name}={value}")
    path = os.environ.get("GITHUB_OUTPUT")
    if path:
        with open(path, "a") as out:
            for name, value in values.items():
                out.write(f"{name}={value}\n")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--body-file", default="sync-body.md")
    args = parser.parse_args()

    dockerfile = DOCKERFILE.read_text()
    current = FROM_RE.search(dockerfile)
    if current is None:
        print(f"::error file={DOCKERFILE}::No pinned `FROM {IMAGE}:<x.y.z>@sha256:...` line.")
        return 1
    tag = current.group("tag")

    releases = {}
    for page in range(1, 11):
        batch = github(f"repos/{UPSTREAM}/releases?per_page=100&page={page}")
        for release in batch:
            match = TAG_RE.match(release["tag_name"])
            if match and not release["draft"] and not release["prerelease"]:
                releases[match.group(1)] = release
        if len(batch) < 100:
            break

    newer = sorted((v for v in releases if key(v) > key(tag)), key=key)
    if not newer:
        print(f"torrential {tag} is the newest release.")
        write_output(version="", review="false")
        return 0

    registry = Registry()
    target = digest = target_index = None
    for version in reversed(newer):
        found = registry.index(version)
        if found is None:
            print(f"{version}: no multi-arch image on GHCR yet, skipped.")
            continue
        target, (digest, target_index) = version, found
        break
    if target is None:
        print(f"No release newer than {tag} has an image yet.")
        write_output(version="", review="false")
        return 0

    # Does a person have to look before it ships?
    reasons = []
    if tag in releases:
        bump = breaking(tag, target)
        if bump:
            reasons.append(
                f"{bump} Read the release notes, then check `run.sh`, `pair.sh`, "
                "`commands.sh` and the panel's API calls against it."
            )
    else:
        reasons.append(f"torrential {tag} has no GitHub release, so the change could not be compared.")

    old_index = registry.index(tag)
    if old_index is None:
        reasons.append(f"The image for {tag} is gone, so its configuration could not be compared.")
    else:
        old_config = registry.runtime_config(old_index[1])
        new_config = registry.runtime_config(target_index)
        for name in CONFIG_KEYS:
            if old_config[name] != new_config[name]:
                reasons.append(
                    f"The image's `{name}` changed: `{json.dumps(old_config[name])}` → "
                    f"`{json.dumps(new_config[name])}`."
                )
    for path, what in UPSTREAM_FILES.items():
        old_lines, new_lines = upstream_lines(path, tag), upstream_lines(path, target)
        if old_lines is None or new_lines is None:
            reasons.append(f"`{path}` could not be read at both tags.")
        elif old_lines != new_lines:
            reasons.append(
                f"`{path}` changed ({what}) "
                f"([diff](https://github.com/{UPSTREAM}/compare/v{tag}...v{target}))."
            )

    # Rewrite the files.
    DOCKERFILE.write_text(
        FROM_RE.sub(f"FROM {IMAGE}:{target}@{digest}", dockerfile, count=1)
    )
    CONFIG.write_text(VERSION_RE.sub(f'version: "{target}"', CONFIG.read_text(), count=1))
    README.write_text(README_RE.sub(rf"\g<1>{target}\g<2>", README.read_text(), count=1))

    shipped = [v for v in newer if key(v) <= key(target)]
    links = ", ".join(f"[{v}](https://github.com/{UPSTREAM}/releases/tag/v{v})" for v in shipped)
    section = f"## {target}\n\n- torrential {target}. Release notes: {links}.\n"
    changelog = CHANGELOG.read_text()
    if not re.search(rf"^## {re.escape(target)}\s*$", changelog, re.M):
        head, sep, rest = changelog.partition("\n## ")
        changelog = f"{head.rstrip()}\n\n{section}\n{sep.lstrip()}{rest}" if sep else f"{changelog.rstrip()}\n\n{section}"
        CHANGELOG.write_text(changelog)

    body = [
        f"torrential {tag} → **{target}** ({IMAGE}@`{digest}`).",
        "",
        "Release notes: " + links,
        "",
    ]
    if reasons:
        body += ["### Needs a look before merging", ""] + [f"- {r}" for r in reasons]
        body += ["", "See RELEASING.md for what the packaging depends on. Merge by hand once checked."]
    else:
        body += [
            "The image's entrypoint, CMD, environment, user and ports, the config file "
            "format and where torrential keeps its files are unchanged, so this merges "
            "itself once CI (including the smoke test) passes."
        ]
    run = os.environ.get("GITHUB_RUN_ID")
    if run:
        repo = f"{os.environ['GITHUB_SERVER_URL']}/{os.environ['GITHUB_REPOSITORY']}"
        body += ["", f"_Opened by the [Sync torrential]({repo}/actions/runs/{run}) workflow._"]
    Path(args.body_file).write_text("\n".join(body) + "\n")

    write_output(version=target, review="true" if reasons else "false")
    return 0


if __name__ == "__main__":
    sys.exit(main())
