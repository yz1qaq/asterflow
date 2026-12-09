"""Serve a portable copy of the classroom, including while switching Git branches."""
import argparse
import functools
import http.server
import io
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
RELEASE = "codex/asterflow-final"

def git(*args):
    return subprocess.run(["git", "-C", str(ROOT), *args], capture_output=True)

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=int(os.environ.get("STUDY_PORT", "18764")))
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="asterflow-course-") as directory:
        source = ROOT / "study" / "site"
        if (source / "catalog.json").is_file():
            shutil.copytree(source, directory, dirs_exist_ok=True)
        else:
            for ref in (RELEASE, "origin/" + RELEASE):
                result = git("archive", "--format=tar", ref + ":study/site")
                if result.returncode == 0:
                    with tarfile.open(fileobj=io.BytesIO(result.stdout)) as archive:
                        for member in archive:
                            if member.isfile():
                                dest = Path(directory, member.name)
                                if not dest.resolve().is_relative_to(Path(directory).resolve()):
                                    raise ValueError("invalid lesson path")
                                dest.parent.mkdir(parents=True, exist_ok=True)
                                dest.write_bytes(archive.extractfile(member).read())
                    break
            else:
                raise SystemExit("请先运行 git fetch origin codex/asterflow-final:refs/remotes/origin/codex/asterflow-final")
        branch = git("branch", "--show-current").stdout.decode().strip() if shutil.which("git") else ""
        lesson = branch.split("/")[-1] if branch.startswith("course/") else "01"
        class Handler(http.server.SimpleHTTPRequestHandler):
            def do_GET(self):
                if self.path == "/" and lesson != "01":
                    self.send_response(302)
                    self.send_header("Location", "/index.html#" + lesson)
                    self.end_headers()
                else:
                    super().do_GET()
        handler = functools.partial(Handler, directory=directory)
        with http.server.ThreadingHTTPServer(("127.0.0.1", args.port), handler) as server:
            print(f"课程 http://127.0.0.1:{args.port}/    Ctrl+C 停止", flush=True)
            server.serve_forever()

if __name__ == "__main__":
    main()
