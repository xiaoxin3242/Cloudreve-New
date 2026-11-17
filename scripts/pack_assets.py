#!/usr/bin/env python3
"""Pack the built frontend into src/application/statics/assets.zip.

Cloudreve embeds the archive and mounts it with fs.Sub("assets/build"), so the
zip must contain the prefix assets/build/* and use forward slashes. Packing
build/* directly (root-level index.html) makes the server fail to find any
static resource.
"""
import json
import os
import sys
import zipfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BUILD_DIR = os.path.join(ROOT, "web", "build")
TARGET = os.path.join(ROOT, "src", "application", "statics", "assets.zip")
PREFIX = "assets/build/"
STATIC_NAME = "cloudreve-frontend"


def write_version_file() -> None:
    """Write the identifier the backend compares at startup.

    The Vite build can emit an empty version.json (for example when the source
    tree is not a git repository), which makes the server log a static resource
    version mismatch on every boot. Always rewrite it from package.json so it
    matches BackendVersion.
    """
    with open(os.path.join(ROOT, "web", "package.json"), "r", encoding="utf-8") as handle:
        version = json.load(handle)["version"]
    payload = {"name": STATIC_NAME, "version": version}
    with open(os.path.join(BUILD_DIR, "version.json"), "w", encoding="utf-8") as handle:
        json.dump(payload, handle)
    print(f"[pack] version.json -> {payload}")


def main() -> int:
    if not os.path.isdir(BUILD_DIR):
        print(f"[pack] build directory not found: {BUILD_DIR}", file=sys.stderr)
        return 1

    write_version_file()

    os.makedirs(os.path.dirname(TARGET), exist_ok=True)
    if os.path.exists(TARGET):
        os.remove(TARGET)

    count = 0
    with zipfile.ZipFile(TARGET, "w", zipfile.ZIP_DEFLATED) as archive:
        for current, _dirs, files in os.walk(BUILD_DIR):
            for name in files:
                full = os.path.join(current, name)
                rel = os.path.relpath(full, BUILD_DIR).replace(os.sep, "/")
                archive.write(full, PREFIX + rel)
                count += 1

    size = os.path.getsize(TARGET)
    print(f"[pack] wrote {count} entries to {TARGET} ({size / 1048576:.2f} MB)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())