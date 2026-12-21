"""Durable thread history with scoped data and optimistic updates."""
from acceptance import Client,STAMP,live,passed
from qa_ai import start,finish

def check():
    c=Client().login()
    user=Client().login("chen")
    emp=next(x for x in c.call("/ai/agents")["items"] if x["code"]=="analyst")
    sid=live(c)["id"]
    a=start(c,emp,"昨天投放消耗",sourceId=sid)
    tid=a["threadId"]
    finish(c,a)
    def download(run,fmt="pdf",want=200,actor=c):
        return actor.call(f"/ai/runs/{run['id']}/export?format="+fmt,want=want,raw=True)
    for fmt in ("xlsx","docx","pptx","pdf"):
        body=download(a,fmt)
        assert body.startswith(b"%PDF" if fmt=="pdf" else b"PK")
    download(a,want=(403,404),actor=user)
    download(a,"html",400)
    p=f"/ai/threads/{tid}"
    b=start(c,emp,"按渠道呢",previousId=a["id"],sourceId=sid,threadId=tid)
    assert finish(c,b)["answer"]["result"]["plan"]["group"]=="c2"
    start(c,emp,"按渠道呢",409,previousId=a["id"],sourceId=sid,threadId=tid)
    v=c.call(p)
    assert v["thread"]["revision"]==2 and [x["run"]["id"] for x in v["items"]]==[a["id"],b["id"]]
    user.call(p,want=403 if "ai:agent:run" not in (user.user.get("codes") or []) else 404)
    edit={"pinned":True,"state":"open","revision":2,"title":"费用核对"+STAMP}
    c.call(p,edit,"PUT")
    c.call(p,edit,"PUT",409)
    row=c.call(f"/ai/agents/{emp['id']}/threads?q="+STAMP)["items"][0]
    assert row["id"]==tid and row["pinned"]
    c.call(p+"/rewind",{"runId":a["id"],"revision":3})
    assert len(c.call(p)["items"])==1
    download(b,want=404)
    assert c.call(f"/ai/runs/{b['id']}")["answer"]
    subsequent=start(c,emp,"按渠道呢",previousId=a["id"],threadId=tid,sourceId=sid)
    finish(c,subsequent)
    replacement=start(c,emp,"按渠道呢",previousId=a["id"],threadId=tid,sourceId=sid,replaceId=subsequent["id"])
    finish(c,replacement)
    assert [x["run"]["id"] for x in c.call(p)["items"]]==[a["id"],replacement["id"]]
    for rev,state in [(6,"archive"),(7,"trash"),(8,"open")]:
        c.call("/ai/threads/batch",{"state":state,"items":[{"id":tid,"revision":rev}]})
        if state!="open":start(c,emp,"按渠道呢",409,previousId=replacement["id"],sourceId=sid,threadId=tid)
        if state=="trash":
            c.call(p,want=404)
            download(a,want=404)
    assert c.call(p)["thread"]["state"]=="open"
    assert download(a).startswith(b"%PDF")
    passed("回答 PDF 与三类办公文件下载，隐藏、回收、恢复和跨账号拒绝")
    passed("持久会话、检索和置顶、并发冲突、上下文回退、重新生成、归档和恢复")
if __name__=="__main__":
    check()
