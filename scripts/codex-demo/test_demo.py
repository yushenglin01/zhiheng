import unittest
from unittest.mock import Mock, patch

from demo import ALIAS, wait_for_bridge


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
