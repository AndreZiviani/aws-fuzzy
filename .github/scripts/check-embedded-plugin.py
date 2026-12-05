#!/usr/bin/env python3
"""Check that aws-fuzzy binaries built for release contain their plugin.

Run from the repository root, with python3 -I. Two forms:

    check-embedded-plugin.py BINARY GOOS GOARCH
        BINARY must contain, unchanged, the session-manager-plugin of that
        target. goreleaser runs this after each build, so a binary without
        its plugin stops the release before anything is published.

    check-embedded-plugin.py --dist
        The same check for every binary in dist/artifacts.json, and every
        target of plugin.sha256 must be covered by at least one binary.

The plugin is read from internal/ssm_plugin/assets/plugin and checked
against plugin.sha256 first. Any failure exits non-zero.
"""
import hashlib
import json
import os
import sys

ASSETS = "internal/ssm_plugin/assets/plugin"
SUMS = "internal/ssm_plugin/plugin.sha256"


def fail(msg):
    print("error: " + msg, file=sys.stderr)
    sys.exit(1)


def pinned_sums():
    pinned = {}
    with open(SUMS) as f:
        for line in f:
            digest, name = line.split(None, 1)
            pinned[name.strip()] = digest
    if not pinned:
        fail(SUMS + " is empty")
    return pinned


def check(pinned, path, goos, goarch):
    """Return the manifest entry of the plugin that path contains."""
    target = goos + "_" + goarch
    entry = [n for n in pinned if n.startswith(target + "/")]
    if len(entry) != 1:
        fail("%s: no plugin pinned for %s" % (path, target))
    with open(os.path.join(ASSETS, entry[0]), "rb") as f:
        plugin = f.read()
    if hashlib.sha256(plugin).hexdigest() != pinned[entry[0]]:
        fail("%s does not match %s" % (entry[0], SUMS))
    with open(path, "rb") as f:
        binary = f.read()
    if plugin not in binary:
        fail("%s does not contain the %s plugin" % (path, target))
    print("ok: %s contains %s (%d bytes)" % (path, entry[0], len(plugin)))
    return entry[0]


def main():
    pinned = pinned_sums()
    if sys.argv[1:] == ["--dist"]:
        with open("dist/artifacts.json") as f:
            artifacts = json.load(f)
        binaries = sorted(
            {a["path"]: a for a in artifacts if a["type"] == "Binary"}.values(),
            key=lambda a: a["path"],
        )
        if not binaries:
            fail("no binaries in dist/artifacts.json")
        covered = {check(pinned, a["path"], a["goos"], a["goarch"]) for a in binaries}
        missing = set(pinned) - covered
        if missing:
            fail("no release binary for: " + ", ".join(sorted(missing)))
    elif len(sys.argv) == 4:
        check(pinned, *sys.argv[1:])
    else:
        fail("usage: check-embedded-plugin.py BINARY GOOS GOARCH | --dist")


main()
