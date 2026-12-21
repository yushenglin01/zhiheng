"""Editorial lifecycle, visibility and scheduling on the disposable amd64 demo."""
import base64
import datetime as dt
import secrets
import struct
import zlib
from acceptance import Client, STAMP, passed, wait, TZ
from qa_flows import prepare, db

def raster():
    def chunk(tag,b):
        return struct.pack(">I",len(b))+tag+b+struct.pack(">I",zlib.crc32(tag+b))
    return b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",struct.pack(">2I5B",2,1,8,2,0,0,0))+chunk(b"IDAT",zlib.compress(b"\0\xcc\xb0\x22\x10\xee\x20"))+chunk(b"IEND",b"")+b"metadata-test"

def run():
    admin=Client().login()
    base="/ai/content"
    codes=["ai:content:"+x for x in ["view","edit","submit","schedule","review","export"]]+["knowledge:document:view"]
    author,_=prepare(admin,"publisher",codes,"department")
    reader,_=prepare(admin,"readpost",["ai:content:view"],"department")
    approver,revoke=prepare(admin,"approvepost",["ai:content:view","ai:content:review","knowledge:document:view"],"department")
    Client().login("chen").call(base+"?view=mine",want=403)
    reader.call(base+"/preferences",want=403)
    reader.call(base,{},want=403)
    author.call(base+"/policy",want=403)
    author.call(base+"/options",want=403)
    prefs={"voice":"短句","reader":"一线同事","topics":["新客运营"],"avoid":["稳赚"]}
    author.call(base+"/preferences",{"revision":0,"style":prefs},"PUT")
    author.call(base+"/preferences",{"revision":0,"style":prefs},"PUT",409)
    prefs["voice"]="直截了当"
    author.call(base+"/preferences",{"revision":1,"style":prefs},"PUT")
    assert author.call(base+"/preferences")["style"]==prefs
    assert any("新客运营" in v["title"] for v in author.call(base+"/ideas"))
    draft={"title":"运营回顾"+STAMP,"summary":"本期重点","topic":"一季度复盘","layout":"article","theme":"pine","audience":"department",
        "body":"值得一提的是，渠道转化率变化需要先核对入账日期，再按地区分析差异。\n下一周复查转化路径。\n下一周复查转化路径。","tags":["复盘"]}
    for field in [{"layout":"script"},{"theme":"invalid"},{"tags":["重复","重复"]},{"sources":[{"id":0,"revision":0}]}]:
        author.call(base,{"spec":{**draft,**field}},want=400)
    author.call(base,{"spec":{**draft,"audience":"workspace"}},want=403)
    author.call(base,{"spec":draft,"state":"published"},want=400)
    def scan(s):
        return author.call(base+"/check",{"spec":s})
    blue=base+"/templates"
    design={"name":"周报","layout":"cards","theme":"pine","sections":["进度","待办"]}
    reader.call(blue,want=403)
    for patch in ({"sections":["<html>"]},{"theme":"../red"},{"sections":["同一","同一"]},{"layout":"html"}):
        author.call(blue,{"design":{**design,**patch}},want=400)
    t=author.call(blue,{"design":design})
    tid=blue+"/"+str(t["id"])
    assert t["revision"]==1 and author.call(blue)[0]["design"]==design and not any(row["id"]==t["id"] for row in admin.call(blue))
    admin.call(tid,{"revision":1},"DELETE",404)
    assert author.call(tid,{"design":{**design,"name":"运营整理"},"revision":1},"PUT")["revision"]==2
    author.call(tid,{"design":design,"revision":1},"PUT",409)
    author.call(tid,{"revision":1},"DELETE",409)
    author.call(tid,{"revision":2},"DELETE")
    assert not author.call(blue)
    assert scan(draft)["score"]==76 and len(scan(draft)["signals"])==2
    assert scan(draft)["repeated"]==1 and scan(draft)["fillers"]==1
    assert scan({**draft,"summary":"稳 赚"})["blocks"]
    assert scan({**draft,"body":"只有一行","layout":"cards"})["blocks"]
    refined=author.call(base+"/suggest",{"spec":draft,"operation":"polish"})
    assert scan({**draft,**refined})["score"]==100
    assert scan({**draft,**refined})["fillers"]==0 and scan({**draft,**refined})["repeated"]==0
    assert "问题背景" in author.call(base+"/suggest",{"spec":draft,"operation":"outline"})["body"]
    author.call(base+"/images",{"consent":True,"data":"YmFk"},want=400)
    author.call(base+"/images",{"data":base64.b64encode(raster()).decode()},want=400)
    image=author.call(base+"/images",{"data":base64.b64encode(raster()).decode(),"consent":True})
    cleaned=base64.b64decode(image["body"])
    assert cleaned.startswith(b"\xff\xd8") and b"metadata-test" not in cleaned
    spec={**draft,**refined,"images":[{"id":image["id"],"after":0,"alt":"运营概览"}]}
    admin.call(base,{"spec":spec},want=403)
    def new(s):
        return author.call(base,{"spec":s})
    def url(p):
        return base+"/"+str(p["id"])
    def act(w,p,action,want=200,**data):
        return w.call(url(p)+"/"+action,{"revision":p["revision"],**data},want=want)
    def listing(w,view):
        return [v["post"]["id"] for v in w.call(base+"?view="+view)["items"]]
    p=new(spec)
    admin.call(url(p),want=404)
    reader.call(url(p),want=404)
    act(author,p,"export",409)
    act(author,p,"approve",409)
    assert author.call(url(p))["spec"]["images"]==spec["images"]
    pending=act(author,p,"submit")
    act(author,pending,"approve",403)
    act(author,p,"withdraw",409)
    author.call(url(p),{"spec":spec,"revision":pending["revision"]},"PUT",409)
    assert p["id"] in listing(approver,"review")
    rejected=act(approver,pending,"reject",note="请补充材料")
    p2=author.call(url(p),{"revision":rejected["revision"],"spec":{**spec,"summary":"已修订"}},"PUT")
    assert author.call(url(p)+"?version=1")["spec"]["summary"]=="本期重点"
    restored=act(author,p2,"restore",version=1)
    published=act(approver,act(author,restored,"submit"),"approve")
    assert published["state"]=="published" and published["id"] in listing(reader,"published")
    assert not reader.call(url(p))["history"]
    reader.call(url(p)+"?version=1",want=403)
    act(reader,published,"export",403)
    act(reader,published,"withdraw",403)
    exported=act(author,published,"export")
    assert exported["images"][0]["body"]==image["body"] and exported["spec"]["title"]==draft["title"]
    duplicate=new(spec)
    act(author,duplicate,"submit",400)
    withdrawn=act(approver,published,"withdraw")
    reader.call(url(p),want=404)
    act(author,published,"export",409)
    archived=act(author,withdrawn,"archive")
    assert archived["id"] in listing(author,"archive")
    revived=act(author,archived,"restore",version=1)
    assert revived["state"]=="draft"
    passed("内容工作室的选题偏好、素材清洗、初稿精简、禁止自审、乐观锁、查重、退回、内网发布、导出、下架和历史恢复")
    material={"title":"投放笔记"+STAMP,"body":"收款以财务确认入账日期为准。","department":"华东运营","level":"member"}
    doc=admin.call("/documents",material)
    selected={"id":doc["id"],"revision":doc["revision"]}
    sourced={**spec,"title":"来源校验"+STAMP,"sources":[selected]}
    assert author.call(base+"/materials?q="+STAMP)[0]["id"]==doc["id"]
    assert "收款以" in author.call(base+"/suggest",{"spec":sourced,"operation":"compose"})["body"]
    docpost=act(approver,act(author,new(sourced),"submit"),"approve")
    reader.call(url(docpost),want=403)
    assert docpost["id"] not in listing(reader,"published")
    admin.call("/documents/"+str(doc["id"]),{**material,"revision":doc["revision"],"body":"新定义。"},"PUT")
    assert author.call(url(docpost))["stale"]
    act(author,docpost,"export",409)
    approver.call(url(docpost),want=409)
    act(author,docpost,"withdraw")
    passed("资料权限与版本变更后，读者列表不泄露标题、详情和历史版本受限、旧版本不能导出")
    def future(seconds):return (dt.datetime.now(TZ)+dt.timedelta(seconds=seconds)).isoformat()
    def schedule(title,secs=7):
        p=new({**spec,"layout":"cards","title":title+STAMP})
        act(author,p,"submit",400,at=future(-5))
        return act(approver,act(author,p,"submit",at=future(secs)),"approve")
    def state(p,target):
        def poll():
            row=author.call(url(p))["post"]
            if row["state"]==target:return row
            assert row["state"]=="scheduled",row["state"]
        return wait(poll,limit=20)
    timed=schedule("定时刊发")
    month=timed["scheduledAt"]
    ym=dt.datetime.fromisoformat(month.replace("Z","+00:00")).astimezone(TZ).strftime("%Y-%m")
    assert timed["id"] in listing(author,"calendar&month="+ym)
    assert timed["id"] not in listing(reader,"published")
    pub=state(timed,"published")
    assert pub["id"] in listing(reader,"published")
    stop=schedule("撤销计划",25)
    act(author,stop,"withdraw")
    restricted=schedule("复核撤权")
    revoke()
    state(restricted,"blocked")
    assert restricted["id"] not in listing(reader,"published")
    passed("内容日历按上海时区定位、到点发布且只发布一次、撤回排期和复核人失权后停止")
    policy=admin.call(base+"/policy")
    def change(old,words):
        return admin.call(base+"/policy",{"revision":old["revision"],"style":{"topics":[],"avoid":words}},"PUT")
    earlier=act(author,new({**spec,"title":"必须复核"+STAMP+"a"}),"submit")
    current=change(policy,["必须复核"])
    try:
        blocks=approver.call(url(earlier))["report"]["blocks"]
        assert len(blocks)==1 and "必须复核" not in blocks[0]
        act(approver,earlier,"approve",409)
        act(author,earlier,"withdraw")
        refused=new({**spec,"title":"必 须 复 核"+STAMP})
        act(author,refused,"submit",400)
    finally:
        change(current,policy["style"]["avoid"])
    assert db("select count(*) from content_versions where action='publish' and post_id="+str(timed["id"]))=="1"
    passed("组织规则更改和强制拦截，禁用词不会被空格拆开绕过")

    # The original author can continue to read a draft after a role change,
    # but the read permission alone cannot withdraw a published version.
    role=admin.call("/system/roles",{"code":"submit"+STAMP,"name":"投稿"+STAMP,"active":True,
        "grant":{"scope":"department","clearance":"member","codes":["ai:content:view","ai:content:edit","ai:content:submit"]}})
    initial,password=secrets.token_hex(14),secrets.token_hex(16)
    data={"login":"paper"+STAMP,"name":"编辑角色变更"+STAMP,"department":"华东运营","roleIds":[role["id"]],"active":True}
    user=admin.call("/users",{**data,"password":initial})
    writer=Client().login(data["login"],initial)
    writer.call("/password",{"old":initial,"new":password})
    writer.login(data["login"],password)
    copy=writer.call(base,{"spec":draft})
    live=act(admin,act(writer,copy,"submit"),"approve")
    readonly=admin.call("/system/roles",{"code":"news"+STAMP,"name":"读者"+STAMP,"active":True,
        "grant":{"scope":"department","clearance":"member","codes":["ai:content:view"]}})
    admin.call("/users/"+str(user["id"]),{**data,"revision":writer.user["revision"],"roleIds":[readonly["id"]],"password":""},"PUT")
    writer.call(url(live),want=401)
    writer.login(data["login"],password)
    assert writer.call(url(live))["own"]
    act(writer,live,"withdraw",403)
    act(admin,live,"withdraw")
    passed("作者收回提交权限后仅能阅读，旧会话失效，下架需当前授权")

if __name__=="__main__":run()
