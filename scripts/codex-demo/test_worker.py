import json
import unittest
from worker import prompt_for, parse_output, MODEL, BASE_ROLE


def req(*texts):
    return {
        "model": MODEL,
        "temperature": 0.2,
        "max_tokens": 1600,
        "messages": [
            {
                "role": "system" if i == 0 else "user" if i % 2 else "assistant",
                "content": x,
            }
            for i, x in enumerate(texts)
        ],
    }


def events(*items):
    return b"\n".join(json.dumps(i).encode() for i in items)


class Contract(unittest.TestCase):
    def test_text(self):
        self.assertIn("只回复 OK", prompt_for(req(BASE_ROLE, "只回复 OK")))
        p = prompt_for(req(BASE_ROLE + "编辑", "测试一", "第一稿", "提炼为一句话"))
        self.assertIn("第一稿", p)
        self.assertIn("提炼为一句话", p)
        self.assertIn("讨论", prompt_for(req(BASE_ROLE + "新岗位", "讨论新样例")))

    def test_invalid(self):
        a = req(BASE_ROLE, "文本")
        for bad in [
            dict(a, model="x"),
            dict(a, tools=[]),
            dict(a, temperature=1),
            dict(a, stream=True),
            req("system", "x"),
            req(BASE_ROLE, "x", "wrong last role"),
            req(BASE_ROLE, [{"image_url": "anything"}]),
            req(BASE_ROLE, "x" * 31001),
        ]:
            with self.assertRaises(ValueError):
                prompt_for(bad)

    def test_bi_contract(self):
        p = prompt_for(req(BASE_ROLE + "知衡受控报表。", "合成字段"))
        self.assertIn("JSON 对象", p)
        self.assertNotIn("最多350字", p)
        self.assertNotIn("JSON 对象", prompt_for(req(BASE_ROLE, "知衡受控报表。")))

    def test_output(self):
        msg = {
            "type": "item.completed",
            "item": {"type": "agent_message", "phase": "final_answer", "text": "结论"},
        }
        event = {
            "type": "turn.completed",
            "usage": {"input_tokens": 31, "output_tokens": 9},
        }
        good = parse_output(events(msg, event))
        self.assertEqual(good["choices"][0]["message"]["content"], "结论")
        self.assertEqual(good["usage"], {"prompt_tokens": 31, "completion_tokens": 9})
        for bad in [
            events(msg),
            events(event),
            events(msg, {"type": "error"}, event),
            events(
                {"type": "item.started", "item": {"type": "command_execution"}},
                msg,
                event,
            ),
        ]:
            with self.assertRaises(RuntimeError):
                parse_output(bad)
