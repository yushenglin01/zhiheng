"""Hand off pending approvals, one-use credentials and unsent jobs to a recovery drill."""
import base64
import datetime as dt
import secrets
from acceptance import Client, TZ, MODE, passed
from qa_content import raster
from qa_flows import prepare, save
from qa import sql, settings, project

def seed(admin, tenant, slot):
    assert __debug__ and MODE=="amd64" and settings(MODE)["ZH_MODE"]=="demo"
    assert settings(MODE)["ZH_PORT"]=="8714" and project(MODE).startswith("zhiheng-qa-")
    alias="drill"+secrets.token_hex(6)
    author,_=prepare(admin,"recover",["ai:content:"+code for code in ("view","edit","submit","schedule")],"department")
    img=author.call("/ai/content/images",{"data":base64.b64encode(raster()).decode(),"consent":True})
    spec={"title":"发布演练"+alias,"body":"合成资料用于检验恢复时原有排期和待复核稿件是否需要重新审核。","theme":"pine",
          "layout":"article","audience":"department","images":[{"id":img["id"],"after":0,"alt":"合成素材"}]}
    def review(scheduled):
        story=author.call("/ai/content",{"spec":{**spec,"title":("排期" if scheduled else "待审")+alias}})
        url=f"/ai/content/{story['id']}"
        args={"revision":story["revision"]}
        if scheduled:
            args["at"]=(dt.datetime.now(TZ)+dt.timedelta(days=30)).isoformat()
        queued=author.call(url+"/submit",args)
        if scheduled:
            queued=admin.call(url+"/approve",{"revision":queued["revision"]})
        return (queued,url)
    stories=[review(False),review(True)]
    bot=next(x for x in tenant.call("/ai/agents")["items"] if x["code"]=="librarian")
    node={"key":"lookup","name":"知识检索","kind":"agent","agentId":bot["id"],"skillId":bot["skillId"],"question":"ROI","needs":[]}
    f,fpath=save(tenant,{"name":"恢复演练"+alias,"nodes":[node]})
    hook=tenant.call(fpath+"/token",{"revision":f["revision"]})
    t=tenant.call("/ai/triggers",{"name":"入口演练"+alias,"enabled":True,"pattern":"webhook","spec":{
        "target":"agent","targetId":bot["id"],"skillId":bot["skillId"],"question":"ROI","filter":{"rate":10}}})
    tpath="/ai/triggers/"+str(t["id"])
    signal=tenant.call(tpath+"/token",{"revision":t["revision"]})
    # Only synthetic, unconfigured aliases with future due dates. No remote endpoint exists.
    assert type(slot) is int and 1<=slot<=8
    ident=tenant.call("/me")["user"]
    schema=f"zh_space_{slot}"
    def local(env,cmd):
        return sql(env,"SET search_path TO "+schema+";\n"+cmd,"zhiheng")
    who=f"{ident['id']},{ident['revision']}"
    skill=f"{bot['id']},{bot['skillId']}"
    local(MODE,f"""
    BEGIN;
    INSERT INTO embed_grants(alias,owner_id,owner_revision,session_digest,digest,stamp,agent_id,skill_id,expires_at)
      VALUES('{alias}',{who},'{alias}','{alias}','{alias}',{skill},now()+interval '15 minutes');
    WITH link AS (INSERT INTO im_links(alias,owner_id,owner_revision,stamp,remote_user,enabled,agent_id,skill_id)
      VALUES('{alias}',{who},'{alias}','fixture',true,{skill}) RETURNING id)
      INSERT INTO im_messages(alias,link_id,event_key,digest,state,next_at)
      SELECT '{alias}',id,'{alias}','{alias}','queued',now()+interval '1 day' FROM link;
    WITH hook AS (INSERT INTO dev_subscriptions(alias,owner_id,owner_revision,stamp,topics)
      VALUES('{alias}',{who},'{alias}','["agent.finished"]') RETURNING id)
      INSERT INTO dev_outbox(subscription_id,topic,ref_id,phase,event_key,next_at)
      SELECT id,'agent.finished',1,'ok','{alias}',now()+interval '1 day' FROM hook;
    COMMIT;
    """)
    def states(env):
        return local(env,f"""
        SELECT (SELECT revoked_at IS NULL FROM embed_grants WHERE alias='{alias}'),
          (SELECT enabled FROM im_links WHERE alias='{alias}'),
          (SELECT remote_user<>'' FROM im_links WHERE alias='{alias}'),
          (SELECT state FROM im_messages WHERE alias='{alias}'),
          (SELECT enabled FROM dev_subscriptions WHERE alias='{alias}'),
          (SELECT state FROM dev_outbox WHERE event_key='{alias}'),
          (SELECT hook_hash<>'' FROM ai_flows WHERE id={f['id']}),
          (SELECT secret_hash<>'' FROM ai_triggers WHERE id={t['id']});
        """)
    active="t|t|t|queued|t|queued|t|t"
    assert states(MODE)==active
    def verify(restored):
        assert states(restored)=="f|f|f|blocked|f|cancelled|f|f"
        assert states(MODE)==active
        probe=Client(restored)
        probe.api_prefix=tenant.api_prefix
        probe.call("/triggers/"+str(f["id"]),{"eventId":alias},headers={"Authorization":"Bearer "+hook["token"]},want=403)
        probe.call("/events/"+str(t["id"]),{"eventId":alias,"topic":"sales.closed","content":"ROI"},headers={"Authorization":"Bearer "+signal["token"]},want=403)
        passed("次空间入站令牌和门户授权失效、私聊解绑、出站消息与通知停止，源实例保持原状")
        tenant.call(fpath+"/token",{"revision":hook["revision"],"revoke":True})
        tenant.call(tpath+"/token",{"revision":signal["revision"],"revoke":True})
        local(MODE,f"""
        BEGIN;
        DELETE FROM dev_outbox WHERE event_key='{alias}';
        DELETE FROM dev_subscriptions WHERE alias='{alias}';
        DELETE FROM im_messages WHERE alias='{alias}';
        DELETE FROM im_links WHERE alias='{alias}';
        DELETE FROM embed_grants WHERE alias='{alias}';
        COMMIT;
        """)
        for story,url in stories:
            row=sql(restored,f"""SELECT p.state,p.revision,v.action,count(i.image_id)
                FROM content_posts p JOIN content_versions v ON v.post_id=p.id AND v.revision=p.revision
                JOIN content_illustrations i ON i.version_id=v.id
                WHERE p.id={story['id']} GROUP BY p.state,p.revision,v.action;""","zhiheng")
            assert row==f"blocked|{story['revision']+1}|recovery|1"
            assert author.call(url)["post"]["state"]==story["state"]
            author.call(url+"/withdraw",{"revision":story["revision"]})
        passed("备份还原后排期和待审稿件暂停、历史与配图保留，源库保持原状态")
    return verify
