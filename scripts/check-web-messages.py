#!/usr/bin/env python3
"""Fails when the web app uses a message id that no English catalog has.

A sync replaces web/src/locales with vio's catalogs, which lack the text of pages
only DavyFlix has. Those messages live in web/src/davyflix/locales.
Run from the repository root.
"""

import json
import pathlib
import re
import sys

SRC = pathlib.Path("web/src")
keys = set(re.findall(r'"([^"]+)"', (SRC / "locales/keys.ts").read_text()))
english = set()
for catalog in (SRC / "locales/en.json", SRC / "davyflix/locales/en.json"):
    english |= json.loads(catalog.read_text()).keys()

missing = set()
for path in SRC.rglob("*.ts*"):
    if path.parent.name == "locales" or ".test." in path.name:
        continue
    used = re.findall(r"""["'`]([a-zA-Z][\w-]*(?:\.[\w-]+)+)["'`]""", path.read_text())
    missing |= {(key, str(path)) for key in used if key in keys and key not in english}

for key, path in sorted(missing):
    print(f"{path}: {key} has no English text", file=sys.stderr)
sys.exit(1 if missing else 0)
