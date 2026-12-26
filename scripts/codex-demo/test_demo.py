import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from demo import ALIAS, Preview, compose, initialize, wait_for_bridge


def check(kind="model", service=ALIAS, state="reachable"):
    return {"items": [{"kind": kind, "service": service, "state": state}]}


class Startup(unittest.TestCase):
    @patch("demo.time.sleep")
    def test_restart_refreshes_early_failed_probe(self, sleep):
        call = Mock(side_effect=[{}, check(state="down"), check()])
        wait_for_bridge(call)
        self.assertEqual(call.call_count, 3)
        for args in call.call_args_list:
            self.assertEqual(args.args, ("/ai/diagnostics", {}))
        self.assertEqual(sleep.call_count, 2)

    @patch("demo.time.sleep")
    def test_wrong_service_cannot_enable_demo(self, _sleep):
        call = Mock(
            side_effect=[
                check(kind="tool"),
                check(service="default"),
                check(state="unknown"),
                check(state="down"),
            ]
        )
        with self.assertRaisesRegex(SystemExit, "not ready"):
            wait_for_bridge(call)
        self.assertEqual(call.call_count, 4)


class ExistingPreview(unittest.TestCase):
    def setUp(self):
        # A root-owned CI checkout can exercise template matching without
        # running Docker. Keep runtime.py's real filesystem ownership checks.
        if os.geteuid() == 0:
            self.enterContext(patch("demo.os", wraps=os)).geteuid.return_value = 1000
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.preview = Preview(8726)
        self.preview.path = Path(folder.name).resolve()
        self.preview.secrets = self.preview.path / "secrets"
        self.preview.secrets.mkdir(mode=0o700)
        for name in ("app.key", "worker.key"):
            key = self.preview.secrets / name
            key.write_text("a" * 64)
            key.chmod(0o600)
        (self.preview.secrets / "services.json").write_text(
            json.dumps({"models": {ALIAS: self.preview.service()}})
        )
        self.env = self.preview.path / ".env"
        self.settings = "".join(f"{k}={v}\n" for k, v in self.preview.settings.items())
        self.env.write_text(self.settings)
        self.file = self.preview.path / "compose.yaml"
        self.current = compose(self.preview)
        self.previous = "".join(
            line
            for line in self.current.splitlines(keepends=True)
            if not line.strip().startswith("ZH_NETWORK_MODE:")
        )
        self.assertNotEqual(self.current, self.previous)

    def test_both_templates_preserve_the_installed_file(self):
        for template in (self.previous, self.current):
            with self.subTest(legacy=template == self.previous):
                self.file.write_text(template)
                if template == self.current:
                    self.env.write_text(self.settings + "ZH_NETWORK_MODE=intranet\n")
                initialize(self.preview)
                self.assertEqual(self.file.read_text(), template)

    def test_public_mode_is_never_a_codex_demo(self):
        self.env.write_text(self.settings + "ZH_NETWORK_MODE=public\n")
        for template in (self.previous, self.current):
            self.file.write_text(template)
            with self.assertRaisesRegex(SystemExit, "non-demo"):
                initialize(self.preview)

    def test_legacy_does_not_bypass_pairing_or_loopback_checks(self):
        self.file.write_text(self.previous)
        self.env.write_text(self.settings.replace("127.0.0.1", "0.0.0.0"))
        with self.assertRaisesRegex(SystemExit, "non-demo"):
            initialize(self.preview)
        self.env.write_text(self.settings)
        (self.preview.secrets / "app.key").write_text("b" * 64)
        with self.assertRaisesRegex(SystemExit, "non-demo"):
            initialize(self.preview)

    def test_unexpected_edits_and_overrides_still_block_startup(self):
        for template in (self.previous, self.current):
            self.file.write_text(template + "# unexpected change\n")
            with self.assertRaisesRegex(SystemExit, "configuration was changed"):
                initialize(self.preview)
        self.file.write_text(self.previous)
        (self.preview.path / "compose.override.yaml").touch()
        with self.assertRaisesRegex(SystemExit, "configuration was changed"):
            initialize(self.preview)
