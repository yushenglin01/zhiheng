"""Rill roundtrip against isolated MySQL, MariaDB, ClickHouse instances.
Uses local test-engine images only, does not distribute them or open database ports.
"""
import datetime
import json
import os
import secrets
import shutil
from acceptance import Client, TODAY, YDAY, approx, passed, plan, release, spec
from qa import ROOT, INSTANCES, dc, directory, install, project, settings, wait_ready

if not __debug__ or os.environ.get("ZH_QA_ARCH")!="amd64":
    raise SystemExit("Use make database-test")
mode="recovery-connectors-"+secrets.token_hex(5)
INSTANCES[mode]=(8717,218)
root=directory(mode)
images={"mysql":"mysql:8","mariadb":"mariadb:11.4","clickhouse":"clickhouse/clickhouse-server:25.8-alpine"}
reader=secrets.token_hex(24)
owner=secrets.token_hex(23)
def prepare():
    if root.exists():
        raise SystemExit("Test directory collision")
    install(mode)
    targets={}
    overlay={"services":{}}
    for engine,image in images.items():
        click=engine=="clickhouse"
        host=engine+"-lab"
        targets[engine]={"engine":engine,"host":host,"database":"reports","port":8123 if click else 3306,"allowPlaintext":True}
        if click:
            env={"CLICKHOUSE_USER":"labadmin","CLICKHOUSE_PASSWORD":owner,"CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT":"1"}
            health='clickhouse-client --user labadmin --password "$$CLICKHOUSE_PASSWORD" -q "SELECT 1"'
        else:
            env={"MYSQL_ROOT_PASSWORD":owner}
            health='MYSQL_PWD="$$MYSQL_ROOT_PASSWORD" '+engine+' -uroot --protocol=tcp -h127.0.0.1 -e "SELECT 1"'
        service={"image":image,"pull_policy":"never","networks":["back"],"environment":env,
            "mem_limit":"1100m" if click else "640m","cpus":1.5,
            "healthcheck":{"test":["CMD-SHELL",health],"interval":"3s","timeout":"6s","retries":32}}
        if not click:
            service["command"]=["--innodb-buffer-pool-size=48M","--performance-schema=OFF","--max-connections=25"]
        overlay["services"][host]=service
    (root/"secrets/services.json").write_text(json.dumps({"databaseTargets":targets}))
    (root/"compose.override.yaml").write_text(json.dumps(overlay))
    dc(mode,"up","--pull","never","-d","db","app","rill")
    wait_ready(mode)

def setup(engine):
    name=engine+"-lab"
    dc(mode,"up","-d","--pull","never","--wait",name)
    click=engine=="clickhouse"
    if click:
        cli='clickhouse-client --user labadmin --password "$CLICKHOUSE_PASSWORD" --multiquery'
        seed=f"""CREATE DATABASE reports;
          CREATE TABLE reports.daily (day Date,dept String,city String,sales Decimal(20,4),orders Int32) ENGINE=Memory;
          CREATE USER readonly_qa IDENTIFIED WITH sha256_password BY '{reader}' SETTINGS readonly=1;
          GRANT SELECT ON reports.daily TO readonly_qa;
          CREATE USER other_qa IDENTIFIED WITH sha256_password BY '{reader}';
          GRANT SELECT ON reports.daily TO other_qa;
        """
    else:
        cli='MYSQL_PWD="$MYSQL_ROOT_PASSWORD" '+engine+' -uroot --default-character-set=utf8mb4'
        seed=f"""CREATE DATABASE reports DEFAULT CHARACTER SET utf8mb4;
          CREATE TABLE reports.daily (day DATE,dept VARCHAR(32),city VARCHAR(32),sales DECIMAL(20,4),orders INT);
          CREATE USER 'readonly_qa'@'%' IDENTIFIED BY '{reader}';
          GRANT SELECT ON reports.daily TO 'readonly_qa'@'%';
          CREATE USER 'other_qa'@'%' IDENTIFIED BY '{reader}';
          GRANT SELECT, INSERT ON reports.daily TO 'other_qa'@'%';
        """
    def run(sql):
        dc(mode,"exec","-T",name,"sh","-ec",cli,payload=sql)
    run(seed+f"""INSERT INTO reports.daily VALUES ('{YDAY}','华东运营','杭,州',101.1234,10),('{YDAY}','华南运营','深圳',201.0001,20);""")
    return run

def test(admin,member,engine):
    run=setup(engine)
    sign={"name":"隔离测试-"+engine,"target":engine,"login":"readonly_qa","password":reader}
    member.call("/connections",sign,want=403)
    admin.call("/connections",{**sign,"login":"other_qa"},want=400)
    saved=admin.call("/connections",sign)
    assert reader not in str(saved)+str(admin.call("/connections"))
    fields=["day","dept","city","sales","orders"]
    cfg={"name":engine+"-日报","kind":engine,"schema":"reports","alias":saved["alias"],"table":"daily","fields":fields}
    aliases=admin.call("/sources")["aliases"]
    assert any(v["key"]==saved["alias"] and v["kind"]==engine and v["database"]=="reports" for v in aliases)
    for bad in ({"table":"daily WHERE true"},{"schema":"system"},{"fields":["day","sum(orders)"]},{"kind":"postgres"},{"alias":"notknown"}):
        admin.call("/sources/preview",{**cfg,**bad},want=400)
    v=admin.call("/sources/preview",cfg)
    assert v["rows"]==2 and any(row[2]=="杭,州" and row[3]=="101.1234" for row in v["sample"])
    src=admin.call("/sources",cfg)
    path="/sources/"+str(src["id"])
    draft=admin.call(path+"/draft",{"revision":src["revision"],"spec":spec()},"PUT")
    release(admin,admin.call(path+"/publish",{"revision":draft["revision"],"spec":spec()}))
    q=plan(src["id"])
    approx(admin.call("/query",q)["total"]["sales"],302.1235)
    approx(member.call("/query",q)["total"]["sales"],101.1234)
    def revision():
        return admin.call(path)["source"]["revision"]
    admin.call(path+"/schedule",{"revision":revision(),"minutes":15},"PUT")
    # Preserve the existing one-day checks and provide four weeks of
    # matching business keys for cross-engine historical comparison.
    rows = [f"('{YDAY}','华东运营','南京',1.1001,1)"]
    rows.extend(f"('{TODAY - datetime.timedelta(days=i)}','华东运营','南京',20,2)" for i in range(2, 29))
    run("INSERT INTO reports.daily VALUES " + ",".join(rows) + ";")
    version = release(admin,admin.call(path+"/refresh",{"revision":revision()}))
    approx(admin.call("/query",q)["total"]["sales"],303.2236)
    admin.call(path+"/schedule",{"revision":revision(),"minutes":0},"PUT")
    admin.call("/connections/"+str(saved["id"]),{"revision":1,"active":False},"PUT")
    admin.call("/sources/preview",cfg,want=400)
    approx(member.call("/query",q)["total"]["sales"],102.2235)
    passed(engine+" 真实只读连接、拒绝高权限、精度、Rill 部门权限、发布、刷新与停用")
    dc(mode,"stop",engine+"-lab")
    return {"id": src["id"], "version": version["id"]}


def cross_engine(admin, refs):
    definition = {
        "title": "跨库销售核对", "from": str(TODAY - datetime.timedelta(days=7)), "to": YDAY,
        "compare": True, "match": "strict", "sources": refs,
        "metrics": [f"s{i + 1}_sales" for i in range(len(refs))],
        "links": [{"name": "城市", "fields": ["c2"] * len(refs)}],
    }
    saved = admin.call("/dashboards", {"plan": definition, "rolling": True})
    result = admin.call(f"/dashboards/{saved['id']}/analysis", {
        "sources": refs, "generation": saved["generation"],
        "policy": {"metric": "s1_sales", "limit": 10, "direction": "up", "horizon": 7},
    })["insight"]
    approx(result["main"]["current"], 423.2236)
    approx(result["main"]["previous"], 140)
    assert len(result["outlook"]["history"]) == 28 and len(result["outlook"]["future"]) == 7
    assert "fetch;dur=" in admin.server_timing and "merge;dur=" in admin.server_timing
    passed("MySQL、MariaDB、ClickHouse 跨库经营分析与历史补查", timing=admin.server_timing)


if __name__=="__main__":
    assert not root.exists() and root.parent==ROOT/".local"
    try:
        prepare()
        admin=Client(mode).login()
        member=Client(mode).login("chen")
        refs = [test(admin, member, engine) for engine in images]
        cross_engine(admin, refs)
    finally:
        if (root/".env").exists():
            assert root.name.startswith("qa-recovery-connectors-") and settings(mode)["COMPOSE_PROJECT_NAME"]==project(mode)
            dc(mode,"down","--volumes","--timeout","15")
            shutil.rmtree(root)
