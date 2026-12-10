"""Generate the portable reader from the actual lesson refs and final source tree."""
from pathlib import Path
import json
import re
import subprocess
from patch_notes import guides

ROOT = Path(__file__).resolve().parents[1]
SITE = ROOT / "study/site"
RELEASE = "codex/asterflow-final"
PROJECT = "https://github.com/yz1qaq/asterflow"
COMMANDS = [
    "go test ./...", "make -C projects/crossborder test", "make -C projects/crossborder test",
    "go test ./internal/platform/iam ./internal/api/...", "go test ./internal/runtime/llm ./internal/runtime/engine",
    "go test ./internal/runtime/engine ./internal/api", "go test ./internal/platform/tool ./internal/api",
    "go test ./internal/runtime/tooling ./internal/runtime/sandbox", "go test ./internal/runtime/engine",
    "go test ./internal/connector/... ./internal/platform/kb", "go test ./internal/runtime/retriever ./internal/runtime/tooling",
    "go test ./internal/platform/prompt ./internal/platform/modelconfig ./internal/runtime/...", "go test ./internal/platform/skill ./internal/runtime/skillrunner ./internal/runtime/engine",
    "go test ./internal/platform/agent ./internal/runtime/engine ./internal/api", "go test ./cmd/migrate ./internal/infrastructure/postgres ./internal/platform/agent ./internal/platform/iam",
    "go test ./internal/platform/approval ./internal/runtime/engine", "go test ./internal/a2ui ./internal/platform/approval ./internal/runtime/engine ./internal/api",
    "go test ./internal/runtime/guard ./internal/api", "go test ./internal/infrastructure/otel ./internal/platform/audit ./internal/runtime/engine ./cmd/langfuse-demo",
    "go test ./internal/platform/eval ./internal/platform/agent ./internal/api", "make lesson21-test", "make lesson22-test", "make verify", "make smoke",
]

def git(*args):
    return subprocess.check_output(["git", "-c", "core.quotepath=false", *args], cwd=ROOT).decode()

def resolve(branch):
    for ref in ("refs/heads/"+branch, "refs/remotes/origin/"+branch):
        result = subprocess.run(["git","rev-parse","--verify","--quiet",ref],cwd=ROOT,capture_output=True)
        if result.returncode==0:
            return result.stdout.decode().strip()
    raise SystemExit("缺少课程分支 "+branch+"，请执行 git fetch origin '+refs/heads/course/*:refs/remotes/origin/course/*' --tags")

def jsonfile(name, data):
    path=SITE/name
    path.parent.mkdir(parents=True,exist_ok=True)
    path.write_text(json.dumps(data,ensure_ascii=False,separators=(",",":"))+"\n")

def snippet(node, ref, branch):
    path=node["file"]
    source=(ROOT/path).read_text() if ref is None else git("show",ref+":"+path)
    lines=source.splitlines()
    symbol, _, anchor=node["symbol"].partition("@")
    match=re.compile(r"^func (?:\([^)]*\) )?"+re.escape(symbol)+r"\(")
    start=next((i for i,line in enumerate(lines) if match.search(line)),None)
    if start is None:
        raise ValueError(f"{branch}:{path} has no function {symbol}")
    end=start
    while end<len(lines)-1 and not (lines[end]=="}" or (end==start and lines[end].rstrip().endswith("}"))):
        end+=1
    focus=start
    if anchor:
        focus=next((i for i in range(start,end+1) if anchor in lines[i]),None)
        if focus is None:raise ValueError(f"{branch}:{path}:{symbol} lacks {anchor}")
    parts = []
    for part in node.get("parts", []):
        number = next((i + 1 for i in range(start, end + 1) if part["match"] in lines[i]), None)
        if number is None:
            raise ValueError(f"{branch}:{path}:{symbol} lacks {part['match']}")
        parts.append({"line": number, "meaning": part["meaning"]})
    return {**node,"symbol":symbol,"branch":branch,"start":start+1,"focus":focus+1,"lines":lines[start:end+1],"parts":parts}

def changes(base, head):
    # Exclude generated copies of the same diffs to keep a clean-clone rebuild stable.
    scope=["--",".",":(exclude)study/site/data/**",":(exclude)study/site/catalog.json",":(exclude)study/site/scenarios.json"]
    endpoints=[base,head] if head else [base]
    common=["diff","--no-renames","--no-ext-diff","--no-color","--full-index",*endpoints]
    stats=git(*common,"--numstat",*scope)
    records=[]
    for line in stats.splitlines():
        add,delete,path=line.split("\t",2)
        records.append({"path":path,"added":int(add) if add.isdigit() else 0,"removed":int(delete) if delete.isdigit() else 0})
    patches=git(*common,"-U3",*scope)
    blocks=re.split(r"(?m)^diff --git ",patches)[1:]
    if len(blocks)!=len(records):raise ValueError("git patch and numstat disagree")
    return records,["diff --git "+block for block in blocks]

def main():
    manifest=json.loads((ROOT/"study/lessons.json").read_text())
    catalog=[]
    for idx,unit in enumerate(manifest["lessons"]):
        num=unit["id"]
        final=num=="24"
        branch=RELEASE if final else "course/"+num
        head=None if final else resolve(branch)
        base=resolve("course/23") if final else "lesson-"+num+"-start"
        files,patches=changes(base,head)
        lesson={**unit,"branch":branch,"commit":head,"base":("course/23" if final else base),"command":COMMANDS[idx],"files":files}
        lesson["course"]=[snippet(node,head,branch) for node in unit["course"]]
        lesson["flow"]=[snippet(node,None,RELEASE) for node in unit["flow"]]
        curated = {(node["file"], node["symbol"]): node["note"] for node in lesson["course"]}
        jsonfile("data/"+num+"-guide.json", [guides(file["path"], patch, curated) for file, patch in zip(files, patches)])
        jsonfile("data/"+num+".json",lesson)
        jsonfile("data/"+num+"-diff.json",patches)
        catalog.append({key:lesson[key] for key in ["id","chapter","title","goal","branch","gesture"]})
    jsonfile("catalog.json",{"chapters":manifest["chapters"],"lessons":catalog,"repo":PROJECT,"release":RELEASE})
    jsonfile("scenarios.json",json.loads((ROOT/"datasets/frontend/scenarios.json").read_text()))
    print(f"{len(catalog)} 课的分支差异和源码锚点已生成。")

if __name__=="__main__":main()
