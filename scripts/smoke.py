"""Exercise the public classroom endpoints, including the optional approval lifecycle."""
import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import time
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen


ROOT = Path(__file__).resolve().parents[1]
API = "/api/v1/"


def require(condition, detail):
    if not condition:
        raise ValueError(detail)


class Classroom:
    def __init__(self):
        self.base = os.getenv("ASTERFLOW_URL", "http://127.0.0.1:" + os.getenv("ASTERFLOW_PORT", "18765")).rstrip("/")
        self.token = None
        self.token = self.json(API + "auth/login", body={
            "email": os.getenv("TEACHER_EMAIL", "teacher@asterflow.local"),
            "password": os.getenv("TEACHER_PASSWORD", "admin12345"),
        })["token"]
        self.workspaces = {w["name"]: w["id"] for w in self.json(API + "workspaces")}

    def open(self, path, workspace=None, body=None, media="application/json", accept="application/json"):
        headers = {"Accept": accept}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        if workspace:
            headers["X-Workspace-ID"] = workspace
        data = None
        if body is not None:
            headers["Content-Type"] = media
            data = json.dumps(body, ensure_ascii=False).encode()
        return urlopen(Request(self.base + path, data=data, headers=headers), timeout=40)

    def json(self, path, workspace=None, body=None, media="application/json"):
        with self.open(path, workspace, body, media, media) as response:
            return json.load(response)

    def chat(self, workspace, agent, body):
        with self.open("/stream/agents/" + agent + "/chat", workspace, body, accept="text/event-stream") as stream:
            require(stream.headers.get_content_type() == "text/event-stream", "未收到 SSE 响应")
            events = [json.loads(line[5:]) for line in stream if line.startswith(b"data:")]
        failures = [event.get("text") for event in events if event["type"] == "error"]
        require(not failures, f"会话执行失败 {failures}")
        require(events and events[0]["type"] == "started" and events[-1]["type"] == "done", "缺少会话起始或终止事件")
        return events

    def verify(self, sample):
        ws = self.workspaces[sample["workspace"]]
        if sample.get("mode") == "chat":
            agents = self.json(API + "agents", ws)
            agent = next(a for a in agents if a["name"] == sample["agent"])
            events = self.chat(ws, agent["id"], sample["input"])
            calls = [e["text"] for e in events if e["type"] == "tool_call"]
            results = [e["data"] for e in events if e["type"] == "tool_result"]
            require(calls == results == sample["expected_tools"], f"工具执行顺序不符 {calls} / {results}")
            require(any(e["type"] == "answer_done" for e in events), "缺少最终答复")
            answer = "".join(e.get("text", "") for e in events if e["type"] == "answer_delta")
            require(sample["expected_text"] in answer, f"答复不符合预期 {answer}")
            cid = events[0]["data"]["conversation_id"]
            messages = self.json(API + "conversations/" + cid, ws)["messages"]
            require(any(m["role"] == "assistant" and sample["expected_text"] in m["content"] for m in messages), "答复没有持久化")
            return " → ".join(calls) + " · " + cid
        tools = self.json(API + "tools", ws)
        tool = next(t for t in tools if t["name"] == sample["tool"])
        run = self.json(API + "tools/" + tool["id"] + "/test", ws, {"input": sample["input"]})
        if sample.get("expected_error"):
            require(run["status"] == "error" and run.get("error"), "错误订单未返回失败记录")
            return run["error"]
        require(run["status"] == "success", f"试跑失败 {run.get('error')}")
        record = json.loads(run["output"])
        for key, expected in sample["expected"].items():
            require(record.get(key) == expected, f"{key} 应为 {expected}，实际为 {record.get(key)}")
        return json.dumps(sample["expected"], ensure_ascii=False)

    def evaluations(self):
        for project, workspace in [("crossborder", "跨境电商运营平台"), ("insurance", "保险理赔与反欺诈平台")]:
            ws = self.workspaces[workspace]
            name = project + "-offline-golden"
            datasets = self.json(API + "eval/datasets", ws)
            matches = [d for d in datasets if d["name"] == name]
            require(len(matches) == 1, f"应存在一个 {name}")
            actual = self.json(API + "eval/datasets/" + matches[0]["id"] + "/cases", ws)
            seed = [json.loads(line) for line in (ROOT / "datasets/backend" / (project + "-eval.jsonl")).read_text().splitlines()]
            for case in (c for c in seed if not c.get("requires_approval")):
                require(any(row["input"] == case["input"] and row["expected"] == case["expected"] for row in actual), "缺少评测用例 " + case["id"])
            print("通过", name, "·", len(actual), "条在线评测用例")

    def approval(self):
        ws = self.workspaces["跨境电商运营平台"]
        agent = next(a for a in self.json(API + "agents", ws) if a["name"] == "供应链协同 Agent")
        spec = self.json(API + "agents/" + agent["id"] + "/input-schema?agent_env=dev", ws)
        require(spec["enabled"], "管理台首轮任务表单未启用")
        properties = json.loads(spec["variables_schema"])["properties"]
        fields = {name: definition["default"] for name, definition in properties.items() if "default" in definition}
        fields["execution_mode"] = "execute_after_approval"
        events = self.chat(ws, agent["id"], {"message": "", "agent_env": "dev",
                           "user_prompt_version_id": spec["prompt_version_id"], "user_prompt_variables": fields})
        calls = [e["text"] for e in events if e["type"] == "tool_call"]
        require(calls == ["get_order", "get_inventory", "get_shipping_options", "create_inventory_transfer"], f"表单调用了意外的工具 {calls}")
        cid = events[0]["data"]["conversation_id"]
        pending = next(e for e in events if e["type"] == "await_approval")
        aid = pending["text"]
        require(pending["data"] == "create_inventory_transfer", "审批工具与调拨请求不一致")
        require(any(e["type"] == "a2ui" for e in events), "缺少审批卡")
        require(not any(e["type"] == "tool_result" and e.get("data") == pending["data"] for e in events), "审批前出现写工具结果")
        action = {"name": "approval.approve", "surfaceId": "approval-" + aid, "sourceComponentId": "approve-action",
                  "timestamp": datetime.now(timezone.utc).isoformat(), "context": {"approval_id": aid, "conversation_id": cid}}
        path = API + "conversations/" + cid
        a2ui = "application/a2ui+json"
        with self.open(path + "/a2ui/actions", ws, {"version": "v0.9", "action": action}, a2ui, a2ui) as response:
            updates = [json.loads(line) for line in response if line.strip()]
        require(any("updateDataModel" in update for update in updates), "审批卡未返回状态更新")
        for _ in range(55):
            messages = self.json(path, ws)["messages"]
            if any(m["role"] == "assistant" and "调拨已经创建" in m["content"] for m in messages):
                print("通过 人工审批 → Worker 恢复 → 调拨完成 · 会话", cid)
                print("Langfuse Session ID", cid.replace("-", "").lower())
                with self.open(API + "audit/exports?download=1", ws, {"conversation_id": cid, "format": "csv"}, accept="text/csv") as response:
                    require(response.headers.get_content_type() == "text/csv" and response.readline().startswith(b"id,actor,action,"), "未收到审计 CSV")
                    print("通过 对象存储归档和同源 CSV 下载")
                return
            time.sleep(1)
        raise ValueError("审批已提交，但等待 Worker 恢复会话超时 " + cid)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--approval", action="store_true", help="在模拟数据上批准一笔幂等的库存调拨")
    args = parser.parse_args()
    classroom = Classroom()
    for sample in json.loads((ROOT / "datasets/frontend/scenarios.json").read_text()):
        print("通过", sample["title"], "·", classroom.verify(sample))
    classroom.evaluations()
    if args.approval:
        classroom.approval()


if __name__ == "__main__":
    try:
        main()
    except HTTPError as error:
        raise SystemExit(f"HTTP {error.code} {error.read(700).decode(errors='replace')}")
    except (URLError, KeyError, ValueError, StopIteration) as error:
        raise SystemExit(f"验收失败 · {type(error).__name__} {error}")
