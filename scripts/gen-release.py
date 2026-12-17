#!/usr/bin/env python3
"""Generate an APT Release index file without requiring apt-ftparchive."""

import email.utils
import hashlib
import os
import sys


def main() -> None:
    if len(sys.argv) != 2:
        print(f"Usage: {sys.argv[0]} <dists/stable dir>", file=sys.stderr)
        sys.exit(1)

    dist_dir = os.path.abspath(sys.argv[1])
    files = []
    for root, _, names in os.walk(dist_dir):
        for name in sorted(names):
            if name in ("Release", "Release.gpg", "InRelease"):
                continue
            full = os.path.join(root, name)
            rel = os.path.relpath(full, dist_dir).replace(os.sep, "/")
            files.append((rel, full))
    files.sort(key=lambda x: x[0])

    algos = [
        ("MD5Sum", hashlib.md5),
        ("SHA1", hashlib.sha1),
        ("SHA256", hashlib.sha256),
        ("SHA512", hashlib.sha512),
    ]

    lines = [
        "Origin: Geckoo",
        "Label: Geckoo",
        "Suite: stable",
        "Codename: stable",
        "Architectures: amd64 arm64",
        "Components: main",
        "Description: Geckoo Agentless Infrastructure Monitor APT Repository",
        f"Date: {email.utils.formatdate(usegmt=True)}",
    ]

    for label, fn in algos:
        lines.append(f"{label}:")
        for rel, full in files:
            with open(full, "rb") as f:
                data = f.read()
            digest = fn(data).hexdigest()
            lines.append(f" {digest} {len(data):>16} {rel}")

    out_path = os.path.join(dist_dir, "Release")
    with open(out_path, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(lines) + "\n")


if __name__ == "__main__":
    main()
