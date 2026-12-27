"""Verify a legacy release before copying its metadata into a new data root."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import sys


def verify(data):
    directory = data / "version" / "android"
    versions = []
    for path in (directory / "stable.json", directory / "android" / "stable.json"):
        if not path.exists():
            continue
        version = json.loads(path.read_text(encoding="utf-8-sig"))
        code = version.get("latestVersionCode")
        if type(code) is not int or code <= 0 or not re.fullmatch(
            r"[0-9]+\.[0-9]+\.[0-9]+", version.get("latestVersionName", "")
        ):
            raise SystemExit(f"Invalid release metadata: {path}")
        versions.append(version)
    if not versions:
        raise SystemExit(f"No stable.json found in {directory}")
    selected = max(versions, key=lambda v: v["latestVersionCode"])
    name = "OtakuMaster_" + selected["latestVersionName"] + ".apk"
    apk = data / "apks" / name
    if apk.is_symlink() or not apk.is_file() or apk.stat().st_size != selected.get("apkSizeBytes"):
        raise SystemExit(f"Missing APK or size mismatch: {apk}")
    digest = hashlib.sha256()
    with apk.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1048576), b""):
            digest.update(chunk)
    if digest.hexdigest() != selected.get("checksumSha256", "").strip().lower():
        raise SystemExit(f"SHA-256 mismatch: {apk}")
    print(f"Verified {name} ({selected['latestVersionCode']})", file=sys.stderr)
    return selected, digest.hexdigest()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("data", type=Path)
    parser.add_argument("--copy-to", type=Path)
    args = parser.parse_args()
    release, sha = verify(args.data)
    if args.copy_to:
        args.copy_to.parent.mkdir(parents=True, exist_ok=True)
        with args.copy_to.open("x", encoding="utf-8") as output:
            json.dump(release, output, ensure_ascii=False, indent=2)
    print(sha)
