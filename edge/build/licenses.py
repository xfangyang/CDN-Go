#!/usr/bin/env python3
"""Copy each bundled component's own license without replacing it with our license."""
import hashlib
import json
from pathlib import Path
import shutil

work = Path("/build/work")
output = Path("/opt/cdn-openresty/licenses")
output.mkdir(parents=True, exist_ok=True)
records = []
components = list((work / "openresty-1.31.1.1/bundle").iterdir())
components.extend(work / name for name in ("openresty-1.31.1.1", "libinjection-4.0.0",
                                         "openssl-3.5.9", "pcre2-10.49", "zlib-1.3.2"))
components.append(work / "pcre2-10.49/deps/sljit")
components.append(Path("/usr/share/licenses/libgcc"))
for component in sorted(components):
    if not component.is_dir():
        continue
    matches = [path for path in component.iterdir() if path.is_file()
               and (path.name.upper().startswith(("COPYING", "LICENSE", "LICENCE", "COPYRIGHT")))]
    if component.name == "pod":
        # This is the bundled nginx documentation, not a separate source library.
        # Preserve its attribution instructions together with the referenced license.
        matches = [component / "nginx/license_copyright.pod", component.parent / "nginx-1.31.1/LICENSE"]
    if not matches:
        # Some bundled Lua projects keep the license in their README or source header.
        matches = [path for path in component.iterdir() if path.is_file() and path.name.upper().startswith("README")]
    if not matches:
        raise RuntimeError("Missing license evidence: " + component.name)
    for source in sorted(matches):
        target = output / component.name / source.name
        target.parent.mkdir(exist_ok=True)
        shutil.copyfile(str(source), str(target))
        records.append({"component": component.name, "file": str(target.relative_to(output)),
                        "sha256": hashlib.sha256(target.read_bytes()).hexdigest()})
(output / "manifest.json").write_text(json.dumps(records, indent=2) + "\n")
