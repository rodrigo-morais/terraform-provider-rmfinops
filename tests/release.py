"""Verify the exact Linux AMD64 distribution in a network-isolated container."""
import hashlib
import re
import subprocess
import sys
import tempfile
from pathlib import Path
import zipfile


def check(ok, message):
    if not ok:
        raise SystemExit(message)


root = Path(__file__).resolve().parents[1]
dist = Path(sys.argv[1])
version = (root / "VERSION").read_text().strip()
check(re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version), "invalid version")
check(sys.argv[2] == "v" + version, "version does not match tag")
example = (root / "examples/local/main.tf").read_text()
check(re.search(r'^\s*version\s*=\s*"' + re.escape(version) + '"', example, re.M),
      "update the example provider version")
binary = "terraform-provider-rmfinops_v" + version
prefix = "terraform-provider-rmfinops_" + version
archive = dist / (prefix + "_linux_amd64.zip")
sums = dist / (prefix + "_SHA256SUMS")
check(set(dist.iterdir()) == {archive, sums}, "unexpected distribution contents")
expected = hashlib.sha256(archive.read_bytes()).hexdigest() + "  " + archive.name + "\n"
check(sums.read_bytes() == expected.encode("ascii"), "invalid distribution checksum")
with zipfile.ZipFile(archive) as package:
    check(sorted(package.namelist()) == sorted(["LICENSE", binary]), "unexpected members")
    for entry in package.infolist():
        mode = 0o100755 if entry.filename == binary else 0o100644
        check(entry.external_attr >> 16 == mode, "invalid member mode")
    check(package.read("LICENSE") == (root / "LICENSE").read_bytes(), "invalid license")
    program = package.read(binary)
check(program[:6] == b"\x7fELF\x02\x01" and program[18:20] == b"\x3e\x00", "expected AMD64 ELF")
with tempfile.TemporaryDirectory() as work:
    exe = Path(work) / binary
    exe.write_bytes(program)
    exe.chmod(0o755)
    output = subprocess.check_output([exe, "--version"], cwd=work, timeout=30)
    check(output == f"terraform-provider-rmfinops {version}\n".encode(), "unexpected executable version")
    check(list(Path(work).iterdir()) == [exe], "version check created runtime files")
print("Verified", archive.name)
