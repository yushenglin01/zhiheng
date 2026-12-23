"""Deterministic, isolated crew contracts. No external model or user data."""
import secrets

from acceptance import passed, wait


def verify(admin, model_id):
    route = "/ai/teams/autonomous"
    assert admin.call(route)["allowed"]
    goal = "自主协作联调"
    request = dict(key=secrets.token_hex(16), goal=goal, modelId=model_id, tools=[], share=True)
    admin.call(route, {**request, "share": False}, want=400)
    admin.call(route, {**request, "tools": [987654321]}, want=400)
    before = {v["id"] for v in admin.call("/ai/agents")["items"]}
    board = admin.call(route, request)
    assert admin.call(route, request)["id"] == board["id"]
    admin.call(route, {**request, "goal": goal + "重复"}, want=409)
    url = "/ai/team-runs/" + str(board["id"])
    admin.call(url + "/delivery?format=docx", want=403)

    def state(path, expected):
        def status():
            b = admin.call(path + "?summary=1")["board"]
            assert b["state"] in ("working", expected), (b["state"], b.get("issue"), b["steps"][-1])
            return b if b["state"] == expected else None
        return wait(status, limit=75)

    b = state(url, "completed")
    plan = b["planning"]
    c = plan["crew"]
    assert plan["round"] == 2 and c["revisions"] == 1 and plan["phase"] == "finished"
    assert len(c["staff"]) == 4 and len({m["agentId"] for m in c["staff"]} - before) == 4
    assert any(v["kind"] == "returned" for v in b["journal"])
    actions = [s for s in b["steps"] if s["planRole"] == "action"]
    assert [s["task"]["agentId"] for s in actions] == [m["agentId"] for m in c["staff"][2:]]
    assert not actions[0]["task"]["needs"] and len(actions[1]["task"]["needs"]) == 3
    assert "完整成品七" not in str(b)
    answers = admin.call(url)["answers"]
    final = answers[str(c["delivery"])]["text"]
    assert "完整成品七" in final and "初稿缺编号" not in final
    assert admin.call(url + "/delivery?format=md", raw=True).decode().strip() == final
    for fmt, prefix in (("docx", b"PK"), ("pptx", b"PK"), ("pdf", b"%PDF")):
        assert admin.call(url + "/delivery?format=" + fmt, raw=True).startswith(prefix)
    passed("一句话组队、重复请求复用、独立审稿退回、动态换人补查、再次验收与四种交付")

    completed = b
    for case, members in (("无权工具", 2), ("越界派工", 4)):
        x = admin.call(route, {**request, "key": secrets.token_hex(16), "goal": goal + case})
        path = "/ai/team-runs/" + str(x["id"])
        paused = state(path, "paused")
        assert paused["planning"]["repairs"] == 1 and len(paused["planning"]["crew"]["staff"]) == members
        assert all(s["planRole"] in ("staff", "dispatch") for s in paused["steps"])
        if case == "无权工具":
            assert all(t["id"] != paused["teamId"] for t in admin.call("/ai/teams"))
            admin.call(f"/ai/teams/{paused['teamId']}/start",
                       dict(goal="原名单不得发起手工任务", key=secrets.token_hex(12), revision=1), want=409)
        admin.call(path + "/delivery?format=md", want=403)
        admin.call(path + "/action", dict(revision=paused["revision"], action="runtime", runtime="local"), want=409)
        admin.call(path + "/action", dict(revision=paused["revision"], action="cancel"))
    passed("禁止擅自扩展能力、批内无部分执行、无效提案仅纠正一次、暂停期间禁止导出")
    return completed


def rejection(admin, client_type, model_id):
    # There is deliberately no executor in this fixture. The action must
    # remain pending through a self-approval attempt, then stop on denial.
    admin.call("/ai/extensions/bridge", {"service": "test_lab"})
    codes = ["ai:team:view", "ai:team:manage", "ai:team:run", "ai:team:discuss",
             "ai:agent:view", "ai:agent:create", "ai:agent:run", "ai:agent:guide",
             "ai:tool:execute", "ai:tool:sandbox", "ai:review:view", "ai:review:decide", "ai:agent:memory", "ai:tool:project"]
    role = admin.call("/system/roles", dict(code="crew_test", name="隔离的协作测试", active=True,
                      grant=dict(scope="self", clearance="member", selected=True, sources=[], documents=[], codes=codes)))
    initial, password = secrets.token_hex(18), secrets.token_hex(18)
    admin.call("/users", dict(name="合成发起人", login="crew.tester", department=admin.call("/me")["user"]["department"],
                              active=True, roleIds=[role["id"]], password=initial))
    user = client_type().login("crew.tester", initial)
    user.call("/password", dict(old=initial, new=password))
    user.login("crew.tester", password)
    path = "/ai/teams/autonomous"
    tools = user.call(path)["tools"]
    assert len(tools) == 1 and tools[0]["kind"] == "sandbox"
    b = user.call(path, dict(goal="自主协作联调拒绝脚本", key=secrets.token_hex(12), modelId=model_id,
                             tools=[tools[0]["skillId"]], share=True))
    url = "/ai/team-runs/" + str(b["id"])
    admin.call(url, want=404)

    def step(state):
        current = user.call(url + "?summary=1")["board"]
        return current if current["steps"][-1]["state"] == state else None

    pending = wait(lambda: step("pending"), limit=45)
    action = pending["steps"][-1]
    assert action["task"]["arguments"] == {"code": "print(12+13)", "language": "python"}
    assert action["planRole"] == "action" and action["kind"] == "tool"
    review = "/ai/reviews/" + str(action["jobId"])
    user.call(review, {"decision": "approve"}, want=403)
    admin.call(review, dict(decision="reject", reason="仅验证驳回"), want=200)
    stopped = wait(lambda: step("blocked"))
    assert stopped["state"] == "blocked" and len(stopped["steps"]) == 3
    assert "审批驳回" in stopped["steps"][-1]["issue"]
    user.call(url + "/action", dict(revision=stopped["revision"], action="cancel"))
    assert user.call(url)["board"]["state"] == "cancelled"
    passed("脚本由模型拟参、跨账号隔离、拒绝自批、审批驳回停止派工与取消")
    project = dict(code="approval", name="待审批的项目", revision=0, files={"draft.txt":"YQ=="})
    user.call("/ai/lab/projects", project)
    proposal = dict(goal="自主协作联调拒绝脚本", key=secrets.token_hex(12), modelId=model_id,
                    tools=[tools[0]["skillId"]], share=True, assets={"project":"approval@1"})
    b = user.call(path, proposal)
    url = "/ai/team-runs/" + str(b["id"])
    action = wait(lambda: step("pending"), limit=45)["steps"][-1]
    assert action["task"]["arguments"]["project"] == "approval@1"
    review = "/ai/reviews/" + str(action["jobId"])
    user.call("/ai/lab/projects", {**project, "revision":1, "files":{"draft.txt":"Yg=="}})
    info = next(r["workspaceReview"] for r in admin.call("/ai/reviews") if r["id"] == action["jobId"])
    assert info.get("stale") and "Yg==" not in str(info)
    admin.call(review, dict(decision="approve"), want=409)
    user.call(review, dict(decision="reject",reason="拒绝自批"), want=403)
    admin.call(review, dict(decision="reject",reason="项目已变更"))
    stopped = wait(lambda: step("blocked"))
    assert stopped["state"] == "blocked"
    user.call(url + "/action", dict(revision=stopped["revision"], action="cancel"))
    passed("审批中替换项目后不能批准，原审批人仍能驳回旧版请求")
    return user
