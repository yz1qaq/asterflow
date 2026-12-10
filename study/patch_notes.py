"""Map each Git hunk to changed declarations and short, source-grounded reading notes."""
from pathlib import PurePosixPath
import re


HUNK = re.compile(r"^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)")
GO_DECL = re.compile(r"^(?:func (?:\([^)]*\) )?|type )([\w]+)")
JS_DECL = re.compile(r"^(?:export (?:default )?)?(?:async )?(?:function|class|interface|type|const)\s+([\w$]+)")
SQL_DECL = re.compile(r"^\s*(CREATE|ALTER|DROP)\s+(?:UNIQUE\s+)?(TABLE|INDEX|TYPE|FUNCTION|VIEW)\s+(?:IF (?:NOT )?EXISTS\s+)?([\w.]+)", re.I)
CALL = re.compile(r"\b([A-Za-z_]\w*\.[A-Z]\w*)\(")
BORING = {"fmt.Errorf", "errors.New", "fmt.Sprintf", "t.Helper", "t.Fatalf", "t.Fatal", "time.Now", "fmt.Println"}


def declaration(path, line):
    ext = PurePosixPath(path).suffix
    if ext == ".go":
        match = GO_DECL.match(line)
    elif ext in {".js", ".jsx", ".ts", ".tsx", ".py"}:
        match = re.match(r"^(?:class|def) (\w+)", line) if ext == ".py" else JS_DECL.match(line)
    elif ext == ".sql":
        match = SQL_DECL.match(line)
        return " ".join(match.groups()) if match else ""
    elif ext == ".md":
        match = re.match(r"^#{1,4} (.+)", line)
    else:
        return ""
    return match.group(1) if match else ""


def describe(path, name, changes, comment, curated):
    if (path, name) in curated:
        return curated[path, name]
    additions = [s[1:].strip() for s in changes if s[0] == "+"]
    removals = [s[1:].strip() for s in changes if s[0] == "-"]
    lines = additions or removals
    code = "\n".join(lines)
    notes = []
    if comment:
        notes.append(comment[:180])
    if path.endswith(".sql") and name:
        for action, label in (("CREATE", "创建"), ("ALTER", "调整"), ("DROP", "移除")):
            if name.startswith(action + " "):
                notes.append(label + "数据库对象 " + name.split()[-1] + "。")
                break
    routes = re.findall(r'(?:HandleFunc|GET|POST|PUT|PATCH|DELETE)\("([^"]+)"', code)
    if routes:
        notes.append("涉及的 HTTP 入口包括 " + "、".join(dict.fromkeys(routes))[:125] + "。")
    calls = list(dict.fromkeys(c for c in CALL.findall(code) if c not in BORING))
    if calls and path.endswith(".go"):
        notes.append("这段变更涉及 " + "、".join(calls[:4]) + "。")
    if not notes:
        fragment = next((line for line in lines if len(line) > 3 and line not in {"import (", "return nil"}), "")
        ext = PurePosixPath(path).suffix
        purpose = {".sql": "SQL 语句", ".json": "数据字段", ".jsonl": "业务样本",
                   ".md": "文档内容", ".yaml": "配置项", ".yml": "配置项", ".css": "样式规则",
                   ".mod": "Go 模块依赖", ".sum": "模块校验和", ".sh": "脚本命令"}.get(ext, "源码语句")
        notes.append(("写入" if additions else "移除") + purpose + (" “" + fragment[:105] + "”" if fragment else "") + "。")
    return " ".join(notes)


def guides(path, patch, curated):
    result = []
    block = None
    changes = []
    comments = []
    deleted_file = "\ndeleted file mode " in patch

    def finish():
        if block and changes:
            symbol, line, row, comment = block
            result.append({"label": symbol or ("代码段 L" + str(line)), "line": line, "row": row,
                           "note": describe(path, symbol, changes, comment, curated)})

    for row, raw in enumerate(patch.splitlines()):
        hunk = HUNK.match(raw)
        if hunk:
            finish()
            old, new = int(hunk[1]), int(hunk[2])
            symbol = declaration(path, hunk[3].strip())
            block = (symbol, new or old, row, "")
            changes, comments = [], []
            continue
        if not block or not raw or raw[0] not in {" ", "+", "-"}:
            continue
        sign, content = raw[0], raw[1:]
        name = declaration(path, content)
        if name and (sign != "-" or deleted_file or not block[0]):
            finish()
            block = (name, old if sign == "-" else new, row, " ".join(comments[-2:]))
            changes = []
        if sign != " ":
            changes.append(raw)
        stripped = content.strip()
        if stripped.startswith("//"):
            comments.append(stripped[2:].strip())
        elif stripped:
            comments = []
        old += sign != "+"
        new += sign != "-"
    finish()
    if not result:
        result.append({"label": "文件变更", "row": 0, "line": 1, "note": "查看补丁头记录的文件类型、权限或二进制内容变化。"})
    return result
