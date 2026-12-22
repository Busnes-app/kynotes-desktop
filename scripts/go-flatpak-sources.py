#!/usr/bin/env python3
"""Write packaging/flatpak/go-sources.json: the Go modules, pinned for the offline build.

Run after go.mod or go.sum changes. With --check, fail if the file is out of date.
"""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import urllib.request

root = Path(__file__).resolve().parent.parent
out = root / "packaging/flatpak/go-sources.json"
raw = subprocess.check_output(["go", "mod", "download", "-json", "all"], cwd=root / "core", text=True)
decoder, modules = json.JSONDecoder(), []
while raw.strip():
    value, end = decoder.raw_decode(raw.lstrip())
    modules.append(value)
    raw = raw.lstrip()[end:]
sources = []
for module in sorted(modules, key=lambda m: m["Path"]):
    if "Error" in module:
        sys.exit(module["Error"])
    escaped = "".join("!" + c.lower() if c.isupper() else c for c in module["Path"])
    for suffix, field in [("info", "Info"), ("mod", "GoMod"), ("zip", "Zip")]:
        url = f"https://proxy.golang.org/{escaped}/@v/{module['Version']}.{suffix}"
        # Go may rewrite a cached .info, so hash what the proxy serves.
        if suffix == "info":
            with urllib.request.urlopen(url, timeout=25) as response:
                content = response.read()
        else:
            content = Path(module[field]).read_bytes()
        sources.append({"type": "file", "url": url, "sha256": hashlib.sha256(content).hexdigest(),
                        "dest": f".go-mod-cache/cache/download/{escaped}/@v",
                        "dest-filename": f"{module['Version']}.{suffix}"})
text = json.dumps(sources, indent=2) + "\n"
if "--check" in sys.argv:
    sys.exit(0 if out.read_text() == text else "go-sources.json is out of date; run scripts/go-flatpak-sources.py")
out.write_text(text)
