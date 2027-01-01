#!/usr/bin/env python3
"""Plays a file of the room desktop's Downloads folder in VLC, fullscreen.

The CozyCast server asks (POST /play?name=<file>) on behalf of someone in
the room who may use the remote; a file played before is closed first.
GET /status says what that VLC is playing and how far it is, from VLC's own
web interface, which only listens on this machine and wants a password made
up for each VLC. While that VLC plays nothing it says what Firefox plays
instead, as Firefox tells the desktop's media keys (MPRIS, on the session
bus): the page's title and address, not a file. POST /open?url=<address>
opens a web page in the desktop's Firefox, for the watchlog's "open the next
episode": in the tab that has it already, or in one that has another
episode of its show (same=, addresses with {ep} for the number, or of a
page), or else in a new tab. Firefox does that itself (firefox/mozilla.cfg):
it waits for the pages to open (GET /opening). One that does not (yet) is
handed the page on its command line, for a new tab. POST /timezone?zone=<name>
sets the time zone that Firefox tells websites, "" for the desktop's own:
Firefox waits for that, too (GET /timezone).

supervisord runs this as the desktop's user: VLC has to open on their
desktop, and whoever holds the remote can start it by hand anyway. Every
request must carry the room's neko admin token, which only the server and
the desktop's user know: a web page open in the room's browser reaches this
port too, and must not be able to use it.
"""
import base64
import hmac
import json
import os
import re
import secrets
import subprocess
import threading
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlsplit

PORT = 8082
DIR = os.environ.get("NEKO_FILETRANSFER_DIR") or os.path.expanduser("~/Downloads")
TOKEN = os.environ.get("NEKO_SESSION_API_TOKEN", "")
VLC_PORT = 8084  # VLC's web interface, on 127.0.0.1 only

lock = threading.Lock()
player = None  # the VLC started last, replaced by the next one
password = ""  # of its web interface

# Pages for Firefox to open, oldest first, while it waits for them.
pages = threading.Condition()
pending = []  # {"url", "same", "taken": threading.Event}
waiting = 0  # Firefox's requests waiting now
OPEN_WAIT = 10  # seconds a request of Firefox's waits before it asks again
TAKE_WAIT = 3  # seconds a page waits for Firefox before the command line

# The time zone Firefox is to tell websites; None before the server said.
zones = threading.Condition()
zone = None


def path_of(name):
    """The file called name in the folder itself, or None."""
    if not name or name in (".", "..") or "/" in name or "\0" in name:
        return None
    path = os.path.join(DIR, name)
    # A link may point out of the folder: it is left alone.
    if os.path.islink(path) or not os.path.isfile(path):
        return None
    return path


def play(path):
    global player, password
    with lock:
        if player and player.poll() is None:
            player.terminate()
            try:
                player.wait(timeout=5)
            except subprocess.TimeoutExpired:
                player.kill()
                player.wait()
        password = secrets.token_urlsafe(24)
        player = subprocess.Popen(
            ["vlc", "--fullscreen", "--no-qt-privacy-ask", "--no-qt-error-dialogs",
             "--extraintf", "http", "--http-host", "127.0.0.1", "--http-port", str(VLC_PORT),
             "--http-password", password, "--", path],
            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            start_new_session=True)
        # Reap it when it is closed on the desktop.
        threading.Thread(target=player.wait, daemon=True).start()


def firefox_running():
    """Whether the Firefox supervisord runs, with the default profile, is up."""
    for pid in os.listdir("/proc"):
        try:
            with open(f"/proc/{pid}/cmdline", "rb") as f:
                args = f.read().split(b"\0")
        except OSError:
            continue
        if args and os.path.basename(args[0]).startswith(b"firefox") and b"-contentproc" not in args \
                and b"-P" in args and b"default" in args:
            return True
    return False


def open_page(address, same=()):
    """Opens address, a web page's, in the Firefox supervisord runs: Firefox
    itself, while it waits for pages (next_page), in the tab that has it or
    another episode of the show (same); or else in a new tab, as a second
    Firefox with its profile hands it over and exits. Without that Firefox up
    it would stay, holding the profile, and is not started. "bad" if it is
    not a web page's address, "down" if Firefox is not up."""
    parts = urlsplit(address)
    if parts.scheme not in ("http", "https") or not parts.netloc or len(address) > 2000:
        return "bad"
    if not firefox_running():
        return "down"
    page = {"url": address, "same": [s for s in same if 0 < len(s) <= 2000][:4], "taken": threading.Event()}
    with pages:
        queued = waiting > 0
        if queued:
            pending.append(page)
            pages.notify_all()
    if queued:
        page["taken"].wait(TAKE_WAIT)
        with pages:
            if page["taken"].is_set():
                return "opened"
            pending.remove(page)  # Firefox did not come for it
    subprocess.run(["firefox", "-P", "default", "--new-tab", address],
                   stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=10)
    return "opened"


def next_page():
    """The page Firefox is to open next, waiting for one up to OPEN_WAIT
    seconds; None if none came."""
    global waiting
    with pages:
        waiting += 1
        try:
            pages.wait_for(lambda: pending, timeout=OPEN_WAIT)
            if not pending:
                return None
            page = pending.pop(0)
            page["taken"].set()  # with the lock: open_page looks at both
        finally:
            waiting -= 1
    return {"url": page["url"], "same": page["same"]}


def set_zone(name):
    """Whether name can be a time zone's, which Firefox is then told."""
    global zone
    if not re.fullmatch(r"[A-Za-z0-9_+/-]{0,64}", name):
        return False
    with zones:
        zone = name
        zones.notify_all()
    return True


def next_zone(have):
    """The time zone, once it is another than Firefox has; None if it was not
    within OPEN_WAIT seconds."""
    with zones:
        if zones.wait_for(lambda: zone not in (None, have), timeout=OPEN_WAIT):
            return zone
    return None


def status():
    """What plays on the desktop: the VLC started last, or else Firefox."""
    vlc = vlc_status()
    if vlc["state"] in ("playing", "unknown"):
        return vlc
    page = firefox_status()
    if page and (page["state"] == "playing" or vlc["state"] == "stopped"):
        return page
    return vlc


def vlc_status():
    """What the VLC started last plays: state (playing, paused or stopped),
    time and length in seconds, and the file's name."""
    with lock:
        running = player is not None and player.poll() is None
        secret = password
    if not running:
        return {"state": "stopped"}
    req = urllib.request.Request(f"http://127.0.0.1:{VLC_PORT}/requests/status.json")
    req.add_header("Authorization", "Basic " + base64.b64encode((":" + secret).encode()).decode())
    try:
        with urllib.request.urlopen(req, timeout=2) as res:
            vlc = json.load(res)
    except (OSError, ValueError):
        return {"state": "unknown"}  # starting, or busy
    meta = (vlc.get("information") or {}).get("category", {}).get("meta", {})
    return {"state": vlc.get("state", "stopped"), "time": vlc.get("time", 0),
            "length": vlc.get("length", 0), "file": meta.get("filename", "")}


def buses():
    """The session buses a Firefox of the desktop's user may be on: None for
    the one found through the display, where supervisord's Firefox is, and
    the address a Firefox opened from the desktop's menu was given."""
    found = {None}
    for pid in os.listdir("/proc"):
        try:
            with open(f"/proc/{pid}/comm") as f:
                if not f.read().startswith("firefox"):
                    continue
            with open(f"/proc/{pid}/environ", "rb") as f:
                env = f.read().split(b"\0")
        except (OSError, ValueError):
            continue  # gone, or not ours
        for var in env:
            if var.startswith(b"DBUS_SESSION_BUS_ADDRESS="):
                found.add(var.split(b"=", 1)[1].decode(errors="replace"))
    return found


def dbus(bus, dest, path, method, *args):
    """dbus-send's printed reply, or "" if there was none."""
    env = dict(os.environ)
    env.pop("DBUS_SESSION_BUS_ADDRESS", None)
    if bus:
        env["DBUS_SESSION_BUS_ADDRESS"] = bus
    try:
        result = subprocess.run(
            ["dbus-send", "--session", "--print-reply", "--reply-timeout=1000", "--dest=" + dest, path, method, *args],
            env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=2)
    except (OSError, subprocess.TimeoutExpired):
        return ""
    return result.stdout.decode(errors="replace") if result.returncode == 0 else ""


def firefox_status():
    """What Firefox plays, or None: state, time and length in seconds, and
    the title and address of the page. A playing Firefox wins over a paused
    one. Both texts are the page's to choose."""
    best = None
    for bus in buses():
        names = dbus(bus, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.ListNames")
        for name in re.findall(r'"(org\.mpris\.MediaPlayer2\.firefox[^"]*)"', names):
            reply = dbus(bus, name, "/org/mpris/MediaPlayer2", "org.freedesktop.DBus.Properties.GetAll",
                         "string:org.mpris.MediaPlayer2.Player")

            def value(key, kind):
                m = re.search(r'string "%s"\s+variant\s+%s (.*)' % (re.escape(key), kind), reply)
                return m.group(1) if m else ""

            def seconds(key):
                v = value(key, "int64")
                return int(v) // 1000000 if v.isdigit() else 0

            state = value("PlaybackStatus", "string").strip('"').lower()
            if state not in ("playing", "paused"):
                continue
            found = {"state": state, "source": "firefox", "time": seconds("Position"), "length": seconds("mpris:length"),
                     "title": value("xesam:title", "string")[1:-1][:300], "url": value("xesam:url", "string")[1:-1][:500]}
            if state == "playing":
                return found
            best = best or found
    return best


class Handler(BaseHTTPRequestHandler):
    timeout = 5  # a client that stops talking does not keep its thread

    def allowed(self):
        given = self.headers.get("Authorization", "")
        return TOKEN and hmac.compare_digest(given.encode(), ("Bearer " + TOKEN).encode())

    def do_GET(self):
        url = urlsplit(self.path)
        path = url.path
        if path not in ("/status", "/opening", "/timezone"):
            return self.answer(404, "Unknown action.")
        if not self.allowed():
            return self.answer(403, "Not allowed.")
        if path == "/opening":
            page = next_page()
            return self.answer(200, json.dumps(page), "application/json") if page else self.answer(204, "")
        if path == "/timezone":
            name = next_zone(parse_qs(url.query).get("have", [""])[0])
            return self.answer(204, "") if name is None else self.answer(200, json.dumps({"zone": name}), "application/json")
        self.answer(200, json.dumps(status()), "application/json")

    def do_POST(self):
        url = urlsplit(self.path)
        if url.path not in ("/play", "/open", "/timezone"):
            return self.answer(404, "Unknown action.")
        if not self.allowed():
            return self.answer(403, "Not allowed.")
        if url.path == "/timezone":
            if not set_zone(parse_qs(url.query).get("zone", [""])[0]):
                return self.answer(400, "Not a time zone.")
            return self.answer(204, "")
        if url.path == "/open":
            query = parse_qs(url.query)
            try:
                result = open_page(query.get("url", [""])[0], query.get("same", []))
            except (OSError, subprocess.TimeoutExpired) as e:
                return self.answer(500, getattr(e, "strerror", None) or "Failed.")
            if result == "bad":
                return self.answer(400, "Not a web page's address.")
            if result == "down":
                return self.answer(503, "Firefox is not running.")
            return self.answer(204, "")
        path = path_of(parse_qs(url.query).get("name", [""])[0])
        if path is None:
            return self.answer(404, "That file is not in Downloads.")
        try:
            play(path)
        except OSError as e:
            return self.answer(500, e.strerror or "Failed.")
        self.answer(204, "")

    def answer(self, code, text, kind="text/plain; charset=utf-8"):
        body = text.encode()
        self.send_response(code)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, format, *args):
        pass


if __name__ == "__main__":
    server = ThreadingHTTPServer(("", PORT), Handler)
    server.daemon_threads = True
    server.serve_forever()
