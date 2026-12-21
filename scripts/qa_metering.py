"""A missed completion write must not permanently consume a concurrency slot."""
import secrets
from qa_flows import db
from acceptance import Client,wait,passed

def check():
    admin=Client().login()
    alias="stale"+secrets.token_hex(5)
    agent=admin.call("/ai/agents")["items"][0]["id"]
    db(f"INSERT INTO ai_usage(agent_id,service,kind,state,created_at) VALUES ({agent},'{alias}','probe','running',now()-interval '6 minutes');")
    wait(lambda:db(f"SELECT state FROM ai_usage WHERE service='{alias}'")=="interrupted",limit=28)
    assert db(f"SELECT coalesce(output_tokens, output_reserved) FROM ai_usage WHERE service='{alias}'")=="1600"
    admin.call("/ai/costs?from=2020-01-01&to=2020-12-31",want=400)
    passed("超时计数回收，保留输出预留、拒绝超长成本查询")
if __name__=="__main__":
    check()
