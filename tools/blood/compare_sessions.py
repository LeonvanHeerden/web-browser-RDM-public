# Go/Blood comparison for the saved-sessions routes (GET/POST /api/sessions,
# PUT/DELETE /api/sessions/{id}). Each binary starts on its own copy of one seeded
# database; the same request sequence runs on both; statuses, normalised bodies and
# the final sessions rows are compared.
#
# Usage: GO_BIN=... BLOOD_BIN=... STATIC_DIR=... WORK_DIR=... python3 -I compare_sessions.py
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import time
import urllib.error
import urllib.request

GO_BIN = os.environ.get("GO_BIN", "./wrm-go")
BLOOD_BIN = os.environ.get("BLOOD_BIN", "./wrm-blood")
STATIC_DIR = os.environ.get("STATIC_DIR", "static")
WORK_DIR = os.environ.get("WORK_DIR", "./compare-sessions")
GO_PORT = 18101
BLOOD_PORT = 18102

# bcrypt of "hunter2" (cost 4). Invented accounts only.
HASH = "$2a$04$2gAmMVqbxY7scH3omZjj7.Z.NuNZlAd/MmumVKBhtKg.x64GM51rm"
PASS = "hunter2"
TS = "2026-01-01T00:00:00Z"
MAX_LAYOUT = 256 * 1024

TS_RE = re.compile(r"\d{4}-\d{2}-\d{2}[T ][\d:.]+(?:Z|[+-]\d{2}:\d{2})?")


def norm(v):
    if isinstance(v, dict):
        out = {}
        for k, x in v.items():
            if k.endswith("_at") and x:
                out[k] = "<TS>"
            else:
                out[k] = norm(x)
        return out
    if isinstance(v, list):
        return [norm(x) for x in v]
    if isinstance(v, str):
        return TS_RE.sub("<TS>", v)
    return v


def norm_body(text):
    try:
        return json.dumps(norm(json.loads(text)), sort_keys=True)
    except ValueError:
        return TS_RE.sub("<TS>", text.strip())


def wait_up(port, proc):
    for _ in range(120):
        if proc.poll() is not None:
            return False
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{port}/api/auth/config", timeout=2) as r:
                if r.status == 200:
                    return True
        except Exception:
            time.sleep(0.25)
    return False


def start(kind, port, db, log):
    env = dict(os.environ, PORT=str(port), DB_PATH=db)
    if kind == "blood":
        env["BLOOD_STATIC_DIR"] = STATIC_DIR
        cmd = [BLOOD_BIN, "serve"]
    else:
        cmd = [GO_BIN]
    fh = open(log, "w")
    proc = subprocess.Popen(cmd, env=env, stdout=fh, stderr=subprocess.STDOUT)
    if not wait_up(port, proc):
        proc.kill()
        raise SystemExit(f"{kind} did not start on {port}; see {log}")
    return proc


def stop(proc):
    proc.terminate()
    try:
        proc.wait(timeout=10)
    except subprocess.TimeoutExpired:
        proc.kill()


CONNECTIONS_DDL = """CREATE TABLE IF NOT EXISTS connections (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    protocol TEXT NOT NULL DEFAULT 'SSH',
    host TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    auth_method TEXT NOT NULL DEFAULT 'PASSWORD',
    password TEXT DEFAULT '',
    private_key TEXT DEFAULT '',
    key_path TEXT DEFAULT '',
    folder_id INTEGER DEFAULT NULL,
    user_id INTEGER DEFAULT NULL)"""


def seed(db):
    con = sqlite3.connect(db)
    cur = con.cursor()
    cur.execute("INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('demo-user', ?, 0, ?)", (HASH, TS))
    cur.execute("INSERT INTO users (username, password_hash, is_admin, created_at) VALUES ('demo-admin', ?, 1, ?)", (HASH, TS))
    cur.execute("INSERT OR REPLACE INTO app_settings (key, value) VALUES ('audit_enabled', '1')")
    # Go creates connections at start; Blood creates it lazily, so the seed uses Go's definition.
    cur.execute(CONNECTIONS_DDL)
    cur.execute("INSERT INTO connections (name, protocol, host, username, auth_method, user_id) VALUES ('demo-connection', 'SSH', '192.0.2.10', 'demo', 'PASSWORD', 1)")
    cur.execute("INSERT INTO connections (name, protocol, host, username, auth_method, user_id) VALUES ('demo-connection-2', 'SSH', '192.0.2.11', 'demo', 'PASSWORD', 2)")
    con.commit()
    con.close()


def login(port, user):
    body = json.dumps({"username": user, "password": PASS}).encode()
    req = urllib.request.Request(f"http://127.0.0.1:{port}/api/auth/login", data=body, method="POST",
                                 headers={"Content-Type": "application/json", "X-WRM-Request": "1"})
    with urllib.request.urlopen(req, timeout=20) as r:
        for h, v in r.headers.items():
            if h.lower() == "set-cookie" and v.startswith("wrm_session="):
                return v.split(";")[0]
    raise SystemExit(f"no session cookie for {user}")


def call(port, method, path, body=None, cookie=None, csrf=True):
    headers = {}
    if csrf:
        headers["X-WRM-Request"] = "1"
    if cookie:
        headers["Cookie"] = cookie
    data = None
    if body is not None:
        data = body.encode() if isinstance(body, str) else json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(f"http://127.0.0.1:{port}{path}", data=data, method=method, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
            return r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()


BIG_LAYOUT = json.dumps({"windows": ["x" * (MAX_LAYOUT + 1)]})
LAYOUT_A = json.dumps({"windows": [{"conn": 1, "mode": "ssh", "x": 10, "y": 20}]})
LAYOUT_B = json.dumps({"windows": [{"conn": 1, "mode": "sftp", "x": 0, "y": 0}]})

# (label, who, method, path, body, csrf). Ids assume the sessions of this sequence are created in order:
# 1 = user's first, 2 = user's locked, 3 = admin's own.
SEQ = [
    ("list empty as user", "user", "GET", "/api/sessions", None, True),
    ("create ok", "user", "POST", "/api/sessions", {"name": "Morning", "created_at": TS, "locked": False,
                                                    "pane1_conn_id": 1, "pane1_mode": "ssh", "pane2_conn_id": None,
                                                    "pane2_mode": "", "layout": LAYOUT_A}, True),
    ("create locked", "user", "POST", "/api/sessions", {"name": "Locked", "created_at": TS, "locked": True,
                                                         "pane1_conn_id": 1, "pane1_mode": "ssh", "layout": LAYOUT_A}, True),
    ("create as admin", "admin", "POST", "/api/sessions", {"name": "Admin one", "created_at": TS, "layout": ""}, True),
    ("create layout too large", "user", "POST", "/api/sessions", {"name": "Big", "created_at": TS, "layout": BIG_LAYOUT}, True),
    ("create missing pane conn", "user", "POST", "/api/sessions", {"name": "Ghost pane", "created_at": TS, "pane1_conn_id": 999, "pane1_mode": "ssh"}, True),
    ("create bad json", "user", "POST", "/api/sessions", "{not json", True),
    ("create no csrf", "user", "POST", "/api/sessions", {"name": "No csrf", "created_at": TS}, False),
    ("create no session", None, "POST", "/api/sessions", {"name": "Anon", "created_at": TS}, True),
    ("list as user", "user", "GET", "/api/sessions", None, True),
    ("list as admin", "admin", "GET", "/api/sessions", None, True),
    ("list no session", None, "GET", "/api/sessions", None, True),
    ("put rename", "user", "PUT", "/api/sessions/1", {"name": "Morning (renamed)", "locked": False, "pane1_conn_id": 1,
                                                     "pane1_mode": "sftp", "layout": LAYOUT_B}, True),
    ("put keeps layout when absent", "user", "PUT", "/api/sessions/1", {"name": "Morning kept", "locked": False}, True),
    ("put blank name", "user", "PUT", "/api/sessions/1", {"name": "   ", "locked": False}, True),
    ("put bad json", "user", "PUT", "/api/sessions/1", "{x", True),
    ("put bad id", "user", "PUT", "/api/sessions/abc", {"name": "x"}, True),
    ("put not owned", "admin", "PUT", "/api/sessions/1", {"name": "Stolen"}, True),
    ("put missing", "user", "PUT", "/api/sessions/999", {"name": "Nope"}, True),
    ("put locked, other layout", "user", "PUT", "/api/sessions/2", {"name": "Locked", "locked": True, "layout": LAYOUT_B}, True),
    ("put locked, same layout", "user", "PUT", "/api/sessions/2", {"name": "Locked again", "locked": True, "layout": LAYOUT_A}, True),
    ("put unlock with new layout", "user", "PUT", "/api/sessions/2", {"name": "Unlocked", "locked": False, "layout": LAYOUT_B}, True),
    ("put layout too large", "user", "PUT", "/api/sessions/1", {"name": "Big", "layout": BIG_LAYOUT}, True),
    ("put no csrf", "user", "PUT", "/api/sessions/1", {"name": "No csrf"}, False),
    ("put no session", None, "PUT", "/api/sessions/1", {"name": "Anon"}, True),
    ("lock session 2 again", "user", "PUT", "/api/sessions/2", {"name": "Locked final", "locked": True, "layout": LAYOUT_B}, True),
    ("delete locked without force", "user", "DELETE", "/api/sessions/2", None, True),
    ("delete locked with force", "user", "DELETE", "/api/sessions/2?force=true", None, True),
    ("delete again", "user", "DELETE", "/api/sessions/2?force=true", None, True),
    ("delete bad id", "user", "DELETE", "/api/sessions/abc", None, True),
    ("delete not owned", "admin", "DELETE", "/api/sessions/1", None, True),
    ("delete missing", "user", "DELETE", "/api/sessions/999", None, True),
    ("delete no csrf", "user", "DELETE", "/api/sessions/1", None, False),
    ("delete no session", None, "DELETE", "/api/sessions/1", None, True),
    ("patch collection", "user", "PATCH", "/api/sessions", {}, True),
    ("patch item", "user", "PATCH", "/api/sessions/1", {}, True),
    ("delete own", "user", "DELETE", "/api/sessions/1", None, True),
    ("list final as user", "user", "GET", "/api/sessions", None, True),
    ("list final as admin", "admin", "GET", "/api/sessions", None, True),
]


def run_seq(kind, port, db, log):
    proc = start(kind, port, db, log)
    try:
        cookies = {"user": login(port, "demo-user"), "admin": login(port, "demo-admin")}
        out = []
        for label, who, method, path, body, csrf in SEQ:
            status, text = call(port, method, path, body, cookies.get(who) if who else None, csrf)
            out.append((label, status, norm_body(text)))
        return out
    finally:
        stop(proc)


def rows(db):
    con = sqlite3.connect(db)
    got = con.execute("SELECT id, name, locked, pane1_conn_id, pane1_mode, pane2_conn_id, pane2_mode, user_id, layout FROM sessions ORDER BY id").fetchall()
    con.close()
    return [list(r) for r in got]


def fresh(kind, port):
    """A new database for one binary: the binary creates its own schema on an empty file, then the seed is added."""
    d = os.path.join(WORK_DIR, kind)
    shutil.rmtree(d, ignore_errors=True)
    os.makedirs(d)
    db = os.path.join(d, "wrm.db")
    proc = start(kind, port, db, os.path.join(d, "schema.log"))
    stop(proc)
    seed(db)
    return d, db


def main():
    os.makedirs(WORK_DIR, exist_ok=True)
    results = {}
    db_rows = {}
    for kind, port in (("go", GO_PORT), ("blood", BLOOD_PORT)):
        d, db = fresh(kind, port)
        log = os.path.join(d, "server.log")
        results[kind] = run_seq(kind, port, db, log)
        db_rows[kind] = rows(db)
    mismatches = 0
    for (label, gs, gb), (_, bs, bb) in zip(results["go"], results["blood"]):
        same = gs == bs and gb == bb
        if not same:
            mismatches += 1
        print(("SAME " if same else "DIFF ") + f"{label}: go={gs} blood={bs}")
        if not same:
            print(f"    go   : {gb}")
            print(f"    blood: {bb}")
    same_rows = db_rows["go"] == db_rows["blood"]
    print(f"rows {'SAME' if same_rows else 'DIFF'}: go={len(db_rows['go'])} blood={len(db_rows['blood'])}")
    if not same_rows:
        print("    go   :", db_rows["go"])
        print("    blood:", db_rows["blood"])
    print(f"{len(SEQ) - mismatches} of {len(SEQ)} responses the same")
    return 0 if mismatches == 0 and same_rows else 1


if __name__ == "__main__":
    sys.exit(main())
