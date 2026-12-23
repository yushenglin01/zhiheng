#!/usr/bin/env python3
"""Create ONE redistributable Linux x86-64 bundle. No local config, test data or credentials."""

import hashlib
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile

from dist_config import IMAGES, ROOT, distribution_compose

VERSION = "1.4.0"
SKU = f"zhiheng-{VERSION}-linux-amd64"
OPS = "init common backup restore start status verify load install".split()
DEPLOY = [
    "init.sql",
    "services.example.json",
    "nginx.conf.example",
    "compose.ca.yaml",
    "sample.csv",
    "POSTGRESQL-COPYRIGHT",
]


def run(*args):
    return subprocess.check_output(args, cwd=ROOT, text=True).strip()


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def files(root):
    return sorted(p for p in root.rglob("*") if p.is_file())


def source_files():
    # Include only project paths with known suffixes, never config, caches, traces,
    # dumps or files from the operator's local deployment.
    names = [
        "Makefile",
        "README.md",
        "docs/guide.md",
        "docs/architecture.md",
        "docs/operations.md",
        "docs/acceptance.md",
        "go.mod",
        "go.sum",
        "compose.yaml",
        "compose.build.yaml",
        ".gitattributes",
        ".gitignore",
        ".dockerignore",
        ".env.example",
        "desktop/package.json",
        "desktop/package-lock.json",
        "web/package.json",
        "web/package-lock.json",
        "web/vite.config.ts",
        "web/playwright.config.ts",
        "web/tsconfig.json",
        "web/go.mod",
        "web/index.html",
        "web/public/zh-chat.js",
        "web/.prettierrc.json",
        "web/eslint.config.js",
        "internal/ui/assets/placeholder.txt",
        "deploy/App.Dockerfile",
        "deploy/Rill.Dockerfile",
    ]
    names += ["deploy/" + name for name in DEPLOY]
    for part, suffixes in (
        ("internal", (".go", ".sql")),
        ("cmd", (".go",)),
        ("sdk", (".go",)),
        ("web/src", (".ts", ".vue", ".css")),
        ("web/public", (".svg", ".txt")),
        ("web/tests", (".ts",)),
        ("scripts", (".sh", ".py", ".go", ".mjs")),
        ("desktop/app", (".cjs", ".js", ".html", ".css", ".svg")),
        ("desktop/scripts", (".cjs",)),
        ("desktop/tests", (".cjs",)),
        ("docs", (".md", ".png", ".json", ".yaml")),
    ):
        names += [str(p.relative_to(ROOT)) for p in files(ROOT / part) if p.suffix in suffixes]
    for name in sorted(set(names)):
        p = ROOT / name
        if not p.is_file() or p.is_symlink() or p.resolve() != p or ".env" in p.parts or "secrets" in p.parts:
            raise SystemExit("Unsafe or missing source file " + name)
        yield name, p


def notices(folder):
    folder.mkdir()
    shutil.copyfile(ROOT / "bin/linux_amd64/LICENSE.md", folder / "Rill-LICENSE.md")
    shutil.copyfile(ROOT / "deploy/POSTGRESQL-COPYRIGHT", folder / "PostgreSQL.txt")
    ui = json.loads((ROOT / "internal/ui/assets/.vite/license.json").read_text())
    if not ui or not all(x.get("text") for x in ui):
        raise SystemExit("Missing UI notices, rebuild the web application")
    (folder / "web.txt").write_text(
        "\n".join(f"\n{x['name']} {x['version']} ({x.get('identifier', '')})\n{x['text']}\n" for x in ui)
    )
    goroot = Path(run("go", "env", "GOROOT"))
    licensefile = goroot / "LICENSE"
    if not licensefile.exists():
        licensefile = goroot.parent / "LICENSE"
    shutil.copyfile(licensefile, folder / "Go.txt")
    deps = set(
        run(
            "go",
            "list",
            "-tags",
            "nomsgpack",
            "-deps",
            "-f",
            "{{with .Module}}{{.Path}} {{.Version}} {{.Dir}}{{end}}",
            "./cmd/platform",
        ).splitlines()
    )
    with (folder / "go-dependencies.txt").open("w") as output:
        for row in sorted(deps):
            if not row or row.startswith("zhiheng "):
                continue
            pkg, version, directory = row.split(" ", 2)
            notices = sorted(
                p
                for p in Path(directory).iterdir()
                if p.is_file() and p.name.lower().startswith(("license", "copying", "notice"))
            )
            if not notices:
                raise SystemExit("Missing upstream notice for " + pkg)
            output.write(f"\n\n{pkg} {version}\n")
            for p in notices:
                output.write(p.name + "\n" + p.read_text() + "\n")
    for binary in ("platform", "rill"):
        raw = run("go", "version", "-m", "bin/linux_amd64/" + binary)
        if "GOARCH=amd64" not in raw or "GOOS=linux" not in raw:
            raise SystemExit("Unexpected binary platform: " + binary)
        (folder / (binary + "-modules.txt")).write_text(
            "\n".join(
                line
                for i, line in enumerate(raw.splitlines())
                if i == 0 or line.startswith(("\tdep\t", "\t=>\t"))
            )
            + "\n"
        )


def check_image_binary(archive, layers, binary, expected):
    """Compare the actual files copied into our two final images with the build output."""
    for layer in reversed(layers):
        with archive.extractfile(layer) as stream, tarfile.open(fileobj=stream, mode="r|*") as tf:
            for item in tf:
                name = item.name.removeprefix("./").lstrip("/")
                if name in (".wh." + binary, ".wh..wh..opq"):
                    raise SystemExit(f"Unexpected removal of {binary} in final image")
                if name != binary:
                    continue
                if not item.isfile() or not (item.mode & 0o111):
                    raise SystemExit(f"Invalid {binary} layer entry")
                with tf.extractfile(item) as src:
                    actual = hashlib.file_digest(src, "sha256").hexdigest()
                if actual != expected:
                    raise SystemExit(f"Stale {binary} image, rebuild before packaging")
                return
    raise SystemExit(f"Could not find {binary} in the saved image")


def image_lock(stage):
    refs = []
    for ref in IMAGES.values():
        item = json.loads(run("docker", "image", "inspect", ref))[0]
        if (item["Os"], item["Architecture"]) != ("linux", "amd64"):
            raise SystemExit(f"Not linux/amd64: {ref}")
        refs.append({"image": ref, "id": item["Id"], "size": item["Size"], "os": "linux", "arch": "amd64"})
    (stage / "images.lock").write_text("".join(f"{r['image']} {r['id']}\n" for r in refs))
    return refs


def stage_files(stage):
    (stage / "compose.yaml").write_text(distribution_compose())
    for name in (
        ["scripts/" + p + ".sh" for p in OPS]
        + ["deploy/" + d for d in DEPLOY]
        + ["README.md", ".env.example"]
    ):
        dest = stage / name
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(ROOT / name, dest)
    with ZipFile(stage / "source.zip", "w", ZIP_DEFLATED, compresslevel=6) as z:
        for name, path in source_files():
            z.write(path, "zhiheng/" + name)
            if name.startswith("docs/"):
                dest = stage / name
                dest.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(path, dest)
    notices(stage / "notices")
    refs = image_lock(stage)
    manifest = {
        "name": SKU,
        "version": VERSION,
        "platform": "linux/amd64",
        "images": refs,
        "files": {p: digest(ROOT / "bin/linux_amd64" / p) for p in ("platform", "rill")},
        "source_sha256": digest(stage / "source.zip"),
    }
    (stage / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    return refs


def build():
    os.chdir(ROOT)
    (ROOT / ".local").mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=ROOT / ".local") as temp:
        stage = Path(temp) / SKU
        stage.mkdir()
        refs = stage_files(stage)
        print("Checked delivery files and 3 linux/amd64 image IDs", flush=True)
        if sys.argv[1:] == ["--check"]:
            return
        if sys.argv[1:]:
            raise SystemExit("usage: scripts/release.py [--check]")
        images = stage / "images.tar"
        subprocess.run(["docker", "image", "save", "--output", str(images), *IMAGES.values()], check=True)
        with tarfile.open(images) as src:
            manifest = json.load(src.extractfile("manifest.json"))
            by_id = {r["id"]: r["image"] for r in refs}
            binaries = {IMAGES["APP"]: "platform", IMAGES["RILL"]: "rill"}
            checksums = json.loads((stage / "manifest.json").read_text())["files"]
            seen = set()
            checked = set()
            for row in manifest:
                cfg = src.extractfile(row["Config"]).read()
                data = json.loads(cfg)
                if data["os"] != "linux" or data["architecture"] != "amd64":
                    raise SystemExit("Unexpected image variant in archive")
                identifier = "sha256:" + hashlib.sha256(cfg).hexdigest()
                seen.add(identifier)
                binary = binaries.get(by_id.get(identifier))
                if binary:
                    check_image_binary(src, row["Layers"], binary, checksums[binary])
                    checked.add(binary)
            if checked != set(binaries.values()):
                raise SystemExit("Expected exactly the built platform and the pinned engine")
            print("Saved platform and Rill binaries match their SHA-256 digests", flush=True)
            if len(manifest) != 3 or seen != {r["id"] for r in refs}:
                raise SystemExit("Image manifest does not match verified local tags")
        (stage / "SHA256SUMS").write_text(
            "".join(f"{digest(p)}  {p.relative_to(stage)}\n" for p in files(stage))
        )
        print(f"Packing {images.stat().st_size // 1048576} MiB Docker archive", flush=True)
        output = ROOT / "release" / VERSION
        output.mkdir(parents=True,exist_ok=True)
        archive = Path(temp) / (SKU + ".tar.gz")

        def safe_meta(info):
            info.uid = info.gid = 0
            info.uname = info.gname = "root"
            info.mode = 0o755 if info.isdir() or info.name.endswith(".sh") else 0o644
            return info

        with tarfile.open(archive, "w:gz", compresslevel=2) as dest:
            dest.add(stage, arcname=SKU, filter=safe_meta)
        checksum = digest(archive)
        archive.replace(output / archive.name)
        (Path(temp) / "SHA256SUMS").write_text(f"{checksum}  {archive.name}\n")
        (Path(temp) / "SHA256SUMS").replace(output / "SHA256SUMS")
        print(checksum, archive.name, flush=True)


if __name__ == "__main__":
    build()
