"""Pair a local worker with a Zhiheng service registry, preserving other providers."""
import argparse
import hashlib
from urllib.parse import urlsplit
import json
import os
from pathlib import Path
import re
import secrets
import stat
import tempfile
import time

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--services", required=True, type=Path)
parser.add_argument("--worker-file", required=True, type=Path)
parser.add_argument("--port", type=int, required=True)
parser.add_argument("--hosts", nargs="+", required=True, help="Exact HTTPS browser hostnames")
parser.add_argument("--synthetic-dns", action="store_true",
                    help="Allow approved hosts resolved by the local TUN proxy to 198.18.0.0/15")
parser.add_argument("--no-market", action="store_true")
parser.add_argument("--workspace", action="store_true", help="Also register separate project sandbox and multi-site browser")
parser.add_argument("--site", action="append", default=[], help="Additional approved workspace browser host")
parser.add_argument("--session-host", action="append", default=[], help="Enable per-user sessions for this host")
parser.add_argument("--upload-target", action="append", default=[], help="Exact HTTPS multipart target without query")
parser.add_argument("--wheel", action="append", default=[], help="Verified FILE.whl=SHA256 under worker's wheels/ directory")
parser.add_argument("--demo-sites", action="store_true", help="Loopback TLS fixtures for synthetic testing only")
args = parser.parse_args()
os.umask(0o077)
if not 1 <= args.port <= 65535:
    parser.error("invalid port")
if not 1 <= len(args.hosts) <= 100 or any(
    len(h) > 253 or not re.fullmatch(r"([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}", h)
    or h.split(".")[-1] in "localhost internal local lan home arpa test invalid onion".split()
    for h in args.hosts
):
    parser.error("invalid browser hostname")
target = args.services.resolve()
worker = args.worker_file.resolve()
if worker == target:
    parser.error("use two separate files")
for parent in (target.parent, worker.parent):
    parent.mkdir(exist_ok=True, parents=True, mode=0o700)
    if stat.S_IMODE(parent.stat().st_mode) & 0o077:
        parser.error("use a private directory (0700) for the registry and pairing file")
old = target.read_bytes() if target.exists() else b"{}"
registry = json.loads(old)
extensions = registry.setdefault("extensions", {})
pair = registry.get("toolWorker")
if pair:
    if not worker.exists() or json.loads(worker.read_bytes())["key"] != pair["key"]:
        parser.error("already paired with a different worker")
    key = pair["key"]
else:
    if worker.exists():
        parser.error("pairing file already exists")
    key = secrets.token_hex(32)
for alias, name, protocol, timeout in [
    ("public_search", "联网搜索员", "web_search", 30),
    ("public_browser", "网页操作员", "browser", 40),
    ("script_lab", "脚本执行员", "sandbox", 20),
]:
    if alias in registry.get("mcp", {}) or (alias in extensions and
            (not pair or extensions[alias]["protocol"] != protocol)):
        parser.error("extension alias already taken: " + alias)
    ext = extensions.setdefault(alias, dict(name=name, protocol=protocol, version="1.0", timeout=timeout))
    if protocol == "browser":
        ext["hosts"] = sorted(set(args.hosts))
registry["toolWorker"] = {"key": key, "market": not args.no_market}
config = {"key": key, "hosts": extensions["public_browser"]["hosts"], "port": args.port,
          "syntheticDNS": args.synthetic_dns}

if not args.workspace and (args.site or args.session_host or args.upload_target or args.wheel or args.demo_sites):
    parser.error("add --workspace to enable the additional services")
if args.workspace:
    sites = sorted(set(args.hosts + args.site))
    sessions = set(args.session_host)
    targets = set(args.upload_target)
    if args.demo_sites:
        for name in ("cert.pem", "key.pem"):
            if not (worker.parent / "fixtures" / name).is_file():
                parser.error("create the demo fixture certificate and private key first")
        sites = sorted(set(sites + ["session.zhiheng.example", "files.zhiheng.example"]))
        sessions.add("session.zhiheng.example")
        targets.add("https://files.zhiheng.example/submit")
    if (len(sites)>100 or any(len(h)>253 or not re.fullmatch(r"([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}",h)
            or h.split(".")[-1] in "localhost internal local lan home arpa test invalid onion".split() for h in sites)
            or not sessions.issubset(sites) or len(targets)>40):
        parser.error("invalid workspace host")
    for dest in targets:
        u = urlsplit(dest)
        if u.scheme!="https" or u.netloc not in sites or not u.path or u.query or u.fragment or "%" in dest or ".." in dest or len(dest)>300:
            parser.error("invalid upload endpoint")
    wheels = {}
    for spec in args.wheel:
        file, sep, expected = spec.partition("=")
        part = re.fullmatch(r"([A-Za-z0-9_.]+)-([a-z0-9.]+)-py3-none-any\.whl",file)
        if not part or not re.fullmatch("[0-9a-f]{64}", expected):
            parser.error("accepts pinned pure Python wheels only")
        wheel = worker.parent / "wheels" / file
        if wheel.is_symlink() or not wheel.is_file() or wheel.stat().st_size > 2*1024*1024 or hashlib.sha256(wheel.read_bytes()).hexdigest()!=expected:
            parser.error("missing/oversize wheel or SHA-256 mismatch")
        key_name = re.sub(r"[-_.]+","-",part[1].lower())+"=="+part[2]
        if key_name in wheels or len(wheels)>=40:
            parser.error("duplicate or too many wheels")
        wheels[key_name] = dict(file=file,sha256=expected)
    spaces = {
        "project_lab": dict(name="项目执行员",protocol="sandbox",version="2.0",timeout=25,
                            workspace=dict(wheels={k:v["sha256"] for k,v in wheels.items()})),
        "session_browser": dict(name="跨站网页操作员",protocol="browser",version="2.0",timeout=45,
                                hosts=sites,workspace=dict(sessionHosts=sorted(sessions),uploadTargets=sorted(targets)))
    }
    for alias, item in spaces.items():
        existing = extensions.get(alias)
        if alias in registry.get("mcp",{}) or existing and (not pair or "workspace" not in existing or item["protocol"]!=existing["protocol"]):
            parser.error("extension alias already taken: "+alias)
        for field in ("minRole","departments","keywords"):
            if existing and field in existing:
                item[field] = existing[field]
        extensions[alias]=item
    config.update(workspaceHosts=sites,sessionHosts=sorted(sessions),uploadTargets=sorted(targets),
                  wheels=wheels,demoSites=args.demo_sites)
elif "project_lab" in extensions or "session_browser" in extensions:
    parser.error("existing workspace services require --workspace and their policy options")

def write(path, value, mode):
    with tempfile.NamedTemporaryFile("w", encoding="utf-8", dir=path.parent, delete=False) as fp:
        json.dump(value, fp, ensure_ascii=False, indent=2)
        fp.write("\n")
        fp.flush()
        os.fchmod(fp.fileno(), mode)
    os.replace(fp.name, path)

# Preserve the original registry mode for a read-only, non-root container mount.
if target.exists() and registry != json.loads(old):
    backup = target.with_name(target.name + ".before-tools-" + str(time.time_ns()))
    backup.write_bytes(old)
    print("Backup:", backup)
write(worker, config, 0o600)
write(target, registry, stat.S_IMODE(target.stat().st_mode) if target.exists() else 0o644)
print("Paired with loopback port", args.port, "· recreate the app to reload its registry")
