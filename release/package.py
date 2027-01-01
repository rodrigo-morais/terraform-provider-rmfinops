"""Produce one byte-reproducible archive and its SHA-256 manifest."""
import hashlib
from pathlib import Path
import zipfile

version = Path("VERSION").read_text().strip()
dist = Path("/dist")
dist.mkdir()
prefix = "terraform-provider-rmfinops_" + version
archive = dist / (prefix + "_linux_amd64.zip")
program = "terraform-provider-rmfinops"
with zipfile.ZipFile(archive, "w") as package:
    for name, path, mode in [
        (program + "_v" + version, Path("/tmp") / program, 0o100755),
        ("LICENSE", Path("LICENSE"), 0o100644),
    ]:
        entry = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
        entry.create_system = 3
        entry.external_attr = mode << 16
        package.writestr(entry, path.read_bytes(), compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
digest = hashlib.sha256(archive.read_bytes()).hexdigest()
(dist / (prefix + "_SHA256SUMS")).write_text(f"{digest}  {archive.name}\n")
