"""The shipping SKU uses only Linux x86-64 images. Source checkouts can still build natively."""

import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
IMAGES = {
    "PG": "zhiheng-pg:18.7-amd64",
    "APP": "zhiheng-platform:1.4.0-amd64",
    "RILL": "zhiheng-runtime:0.93.7-amd64",
}


def distribution_compose():
    text = (ROOT / "compose.yaml").read_text()
    for key, image in IMAGES.items():
        text, count = re.subn(
            r"^    image: \$\{ZH_" + key + r"_IMAGE:-[^}]+\}$",
            f"    image: {image}\n    platform: linux/amd64\n    pull_policy: never",
            text,
            flags=re.M,
        )
        if count != 1:
            raise SystemExit(f"Unexpected compose template for {key}")
    return text


if __name__ == "__main__":
    # The source install and the frozen release must resolve the same tags.
    for service, image in IMAGES.items():
        print(f"ZH_{service}_IMAGE={image}")
