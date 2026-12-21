import secrets
from acceptance import wait, passed

def verify(admin,user,employee,skill,db):
    path=f"/ai/agents/{employee['id']}/run"
    body={"skillId":skill["id"],"question":"回顾联调 生成封面","key":secrets.token_hex(18)}
    def submit(alias="image",want=200,**kw):
        return user.call(path,{**body,"creation":{"provider":alias,"confirm":True,**kw}},want=want)
    submit("west",403)
    submit("image",403,confirm=False)
    submit("edit",400)
    submit("stt",403)
    submit("tts",400,voice="unknown")
    task=submit()
    assert task["artifactKind"]=="image" and "artifactId" not in task
    assert submit()["id"]==task["id"]
    submit("video",409)
    def detail():
        row=user.call("/ai/runs/"+str(task["id"]))["run"]
        if row["state"] in ("queued","running"):return
        assert row["state"]=="succeeded" and row.get("artifactId"),row
        return row
    row=wait(detail)
    job="/ai/media/"+str(row["artifactId"])
    admin.call(job,want=404)
    def finish():
        current=user.call(job)
        assert current["prompt"]=="" and current["runId"]==row["id"]
        if current["state"] in ("queued","submitting","polling"):return
        assert current["state"]=="succeeded",current
        return current
    item=wait(finish)
    assert item["mime"]=="image/png" and user.call(job+"/file",raw=True).startswith(b"\x89PNG")
    history=user.call("/ai/threads/"+str(row["threadId"]))["items"]
    assert any(v["run"].get("artifactId")==item["id"] for v in history)
    assert submit()["id"]==task["id"]
    assert db(f"select count(*) from ai_media where run_id={task['id']}")=="1"
    passed("员工对话指定内网创作工具、单次同意、异步附件替换、历史恢复、重复提交不重复扣费及跨人拒绝")
