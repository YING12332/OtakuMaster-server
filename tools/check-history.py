"""Validate the catalog against the mounted APKs, then verify imported records."""
import hashlib
import json
from pathlib import Path
import sqlite3
import sys

data = Path(sys.argv[1])
catalog = json.loads(Path(__file__).with_name("history.json").read_text(encoding="utf-8"))
db = sqlite3.connect((data / "cloud/cloud.db").as_uri() + "?mode=ro", uri=True)
releases = [json.loads(row[0]) for row in db.execute("SELECT data FROM records WHERE kind='release'")]
current, = [item for item in releases if item["state"] == "CURRENT"]
print("Current release:", current["version"]["latestVersionName"])
for entry in catalog:
    name = entry["versionName"]
    path = data / "apks" / ("OtakuMaster_" + name + ".apk")
    if sys.argv[2] == "check":
        if path.is_symlink() or not path.is_file():
            raise SystemExit(f"Missing APK: {path}")
        digest = hashlib.sha256()
        with path.open("rb") as stream:
            for block in iter(lambda: stream.read(1048576), b""):
                digest.update(block)
        if digest.hexdigest() != entry["sha256"]:
            raise SystemExit(f"Unexpected SHA-256: {path}")
    matches = [item for item in releases
               if item["version"]["latestVersionName"] == name
               or item["version"]["latestVersionCode"] == entry["versionCode"]]
    if not matches and sys.argv[2] == "check" and entry["versionCode"] < current["version"]["latestVersionCode"]:
        continue
    if len(matches) != 1 or matches[0]["state"] != "ARCHIVED":
        raise SystemExit(f"Missing record or release conflict: {name}")
    v = matches[0]["version"]
    if (v["latestVersionName"], v["latestVersionCode"], v["checksumSha256"]) != (name, entry["versionCode"], entry["sha256"]):
        raise SystemExit(f"Release metadata conflict: {name}")
print(f"Historical releases ({sys.argv[2]}): {len(catalog)} OK")
