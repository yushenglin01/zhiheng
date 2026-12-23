"""Isolated permission checks and model fixtures for projects, recall and private skills."""
import secrets
from acceptance import passed, wait


def verify(user, other, board):
    hub = "/ai/growth"
    team = next(t for t in user.call("/ai/teams") if t["id"] == board["teamId"])
    agent = team["config"]["members"][0]
    endpoint = f"/ai/agents/{agent['agentId']}/run"

    def ask(n, **extra):
        r = user.call(endpoint, dict(key=secrets.token_hex(12), skillId=agent["skillId"],
                      question=f"合成交接清单验证，请按班组列出本日合格 {n} 件，异常 2 件，给出复检建议。", **extra))
        def done():
            result = user.call("/ai/runs/" + str(r["id"]))
            if result["run"]["state"] in ("running", "queued"):
                return None
            assert result["run"]["state"] == "succeeded", result["run"].get("detail")
            return result
        return wait(done, limit=45)

    save = hub + "/notes"
    opts = dict(revision=0, recall=True, teamRecall=True, learn=True)
    user.call(hub + "/options", opts)
    user.call(hub + "/options", opts, want=409)
    other.call(hub + "/options", opts, want=403)
    user.call(save, dict(scope="personal", body="请记住密码 abc"), want=400)
    notes = [dict(scope="global",body="表头用海棠"), dict(scope="personal",body="本人尾注青山"),
             dict(scope="team",teamId=team["id"],teamRevision=team["revision"],body="优先写复检")]
    other.call(save,notes[0],want=403)
    other.call(save,notes[2],want=403)
    for n in notes:
        saved = user.call(save, {**n,"keyword":"合成交接"})
        n.update(id=saved["id"], revision=saved["revision"])
    other_notes=other.call(hub)["notes"]
    assert {n["scope"] for n in other_notes} == {"team","global"},other_notes
    other.call(save,{**notes[1],"remove":True},want=403)
    first = ask(18)
    assert first["answer"]["text"]=="三层召回" and first["run"]["sharedCount"]==3, first
    again=ask(19, threadId=first["run"]["threadId"],previousId=first["run"]["id"])
    assert again["run"]["threadId"]==first["run"]["threadId"]
    assert not user.call(hub)["skills"]
    assert ask(20)["answer"]["text"]=="三层召回"
    def match():
        items=user.call(hub)["skills"]
        if not items or items[0]["state"]=="generating":
            return None
        assert len(items)==1 and items[0]["state"]=="active",items
        return items[0]
    skill=wait(match,limit=35)
    third=ask(24)
    assert third["answer"]["text"]=="应用个人技能" and third["run"]["personalSkillId"]==skill["id"]
    assert user.call(hub)["skills"][0]["uses"]==1 and not other.call(hub)["skills"]
    url=hub+"/skills/"+str(skill["id"])
    user.call(url,dict(revision=skill["revision"],action="disabled"))
    user.call(url,dict(revision=skill["revision"],action="active"),want=409)
    assert ask(25)["answer"]["text"]=="三层召回"
    for n in notes:
        user.call(save,{**n,"remove":True})
    assert ask(27)["answer"]["text"]=="单次合成"
    assert not user.call(hub)["notes"]
    passed("跨会话识别与个人自动绑定、同会话排除、分层记忆、撤回、权限和版本冲突")
    lab="/ai/lab/projects"
    raw=dict(code="parts",name="合成项目",files={"one.txt":"YQ=="},revision=0)
    user.call(lab,{**raw,"files":{"../one":"YQ=="}},want=400)
    owner=user.call(lab,raw)
    other.call(lab+"/"+str(owner["id"]),want=404)
    updated=user.call(lab,{**raw,"revision":1,"files":{"dir/two.txt":"YmI="}})
    assert updated["revision"]==2 and len(user.call("/ai/lab")["projects"])==1
    user.call(lab,{**raw,"revision":1},want=409)
    user.call(lab,{**raw,"revision":2,"remove":True})
    assert not user.call("/ai/lab")["projects"]
    user.call(lab,raw,want=400)
    passed("个人项目增改、禁止跨人读取与目录越界、版本并发保护、删除后旧审批不能复用")
