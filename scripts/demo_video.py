#!/usr/bin/env python3
"""Record the demo video: ARW with its example soldier, and nobody's real data.

    python3 scripts/demo_video.py out.mp4

It builds ARW, starts it with an empty home folder and an empty data folder,
loads the example data, and records a tour. Your own data folder is never
opened. Nothing leaves the computer: every request to another host is blocked.
Needs Go, ffmpeg, Google Chrome and `pip install playwright`.
"""
import json
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parent.parent
PORT = 5397
SITE = f"http://127.0.0.1:{PORT}"
FPS = 30
WIDTH, HEIGHT, SCALE = 1280, 800, 1.5

OVERLAY = """() => {
  const bar = document.createElement('div');
  bar.id = 'tour-bar';
  bar.style.cssText = 'position:fixed;left:0;right:0;bottom:0;height:64px;z-index:2147483646;display:flex;align-items:center;'
    + 'justify-content:space-between;padding:0 28px;background:#0b0b0d;border-top:2px solid #f4c542;font-family:inherit';
  bar.innerHTML = '<span id="tour-say" style="color:#fff;font-size:25px;font-weight:600"></span>'
    + '<span style="color:#a9a9b2;font-size:15px">Example data. Fictional soldier.</span>';
  const dot = document.createElement('div');
  dot.id = 'tour-dot';
  dot.style.cssText = 'position:fixed;width:26px;height:26px;margin:-13px;border-radius:50%;z-index:2147483647;pointer-events:none;'
    + 'background:rgba(244,197,66,.35);border:2px solid #f4c542;left:-50px;top:-50px';
  document.body.append(bar, dot);
}"""


class Tour:
    def __init__(self, page, sink):
        self.page, self.sink, self.frame, self.frames = page, sink, None, 0
        self.x, self.y = WIDTH / 2, HEIGHT / 2

    def shoot(self):
        self.frame = self.page.screenshot(type="jpeg", quality=95)
        self.write(1)

    def write(self, n):
        for _ in range(n):
            self.sink.write(self.frame)
        self.frames += n

    def hold(self, seconds):
        self.shoot()
        self.write(round(seconds * FPS) - 1)

    def open(self, path, say):
        self.page.goto(SITE + path)
        self.page.evaluate(OVERLAY)
        self.say(say)
        self.page.wait_for_timeout(1800)  # let the numbers finish counting up
        self.dot()

    def say(self, text):
        self.page.evaluate("t => document.getElementById('tour-say').textContent = t", text)

    def dot(self):
        self.page.evaluate("([x, y]) => { const d = document.getElementById('tour-dot'); d.style.left = x + 'px'; d.style.top = y + 'px' }", [self.x, self.y])

    def glide(self, seconds, step):
        n = round(seconds * FPS)
        for i in range(1, n + 1):
            t = i / n
            step(t * t * (3 - 2 * t))
            self.shoot()

    def scroll_to(self, heading, seconds=1.0, gap=90):
        start = self.page.evaluate("scrollY")
        end = self.page.evaluate("""([text, gap]) => {
            const h = [...document.querySelectorAll('h2, h3')].find(e => e.textContent.trim().startsWith(text));
            if (!h) throw new Error('no heading: ' + text);
            return Math.max(0, Math.min(scrollY + h.getBoundingClientRect().top - gap, document.documentElement.scrollHeight - innerHeight));
        }""", [heading, gap])
        self.glide(seconds, lambda t: self.page.evaluate("y => scrollTo({top: y, behavior: 'instant'})", start + (end - start) * t))

    def move_to(self, locator, seconds=0.6):
        box = locator.bounding_box()
        x0, y0, x1, y1 = self.x, self.y, box["x"] + box["width"] / 2, box["y"] + box["height"] / 2

        def step(t):
            self.x, self.y = x0 + (x1 - x0) * t, y0 + (y1 - y0) * t
            self.dot()

        self.glide(seconds, step)


def tour(t):
    page = t.page
    t.open("/", "Army retirement, all in one place")
    t.hold(2.6)
    t.say("Every countdown on one page")
    t.scroll_to("By the Numbers")
    t.hold(2.4)
    t.scroll_to("Big Deadlines")
    t.hold(2.4)

    t.open("/timeline", "Every deadline, counted back from your date")
    t.hold(3.4)

    t.open("/packet", "Work the packet step by step")
    t.scroll_to("How to Complete the PAR")
    t.hold(2.8)

    t.open("/medical", "Track your VA claim and what is missing")
    t.scroll_to("Conditions for the Claim")
    t.hold(3.6)

    t.open("/retired-pay", "See your monthly pay after retirement")
    t.hold(3.4)

    t.open("/skillbridge", "Plan SkillBridge around your window")
    t.scroll_to("Your CSP Timeline")
    t.hold(3.6)

    t.open("/resume", "Build a resume for each job")
    t.hold(1.2)
    pick = page.get_by_text("Sidebar", exact=True).first
    t.move_to(pick)
    y = page.evaluate("scrollY")
    pick.click()
    page.wait_for_load_state()
    page.wait_for_timeout(700)
    if not page.evaluate("!!document.getElementById('tour-bar')"):
        page.evaluate(OVERLAY)
        page.evaluate("y => scrollTo(0, y)", y)
        t.say("Build a resume for each job")
        t.dot()
    t.hold(2.4)

    t.open("/", "Free. Open source. Your data stays on your computer.")
    t.hold(4.0)


def main():
    out = Path(sys.argv[1] if len(sys.argv) > 1 else "arw-demo.mp4").resolve()
    with tempfile.TemporaryDirectory() as tmp:
        app = Path(tmp) / "arw"
        subprocess.run(["go", "build", "-trimpath", "-o", app, "."], cwd=ROOT, check=True)
        server = subprocess.Popen([app, "-port", str(PORT), "-open=false", "-data", f"{tmp}/data"], cwd=tmp,
                                  env={"HOME": tmp, "PATH": "/usr/bin:/bin"}, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            for _ in range(50):
                time.sleep(0.1)
                try:
                    urllib.request.urlopen(SITE + "/healthz")
                    break
                except OSError:
                    pass
            if server.poll() is not None:
                sys.exit(f"ARW did not start. Is port {PORT} in use?")
            urllib.request.urlopen(urllib.request.Request(SITE + "/settings/demo", method="POST", headers={"Origin": SITE}))
            state = json.loads((Path(tmp) / "data/state.json").read_text())
            assert state["settings"]["name"] == "SFC John Doe", "this is not the example data"
            with sync_playwright() as p:
                browser = p.chromium.launch(channel="chrome")
                page = browser.new_context(viewport={"width": WIDTH, "height": HEIGHT}, device_scale_factor=SCALE, color_scheme="dark", locale="en-US").new_page()
                page.route(lambda url: not url.startswith(SITE), lambda route: route.abort())
                enc = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "image2pipe", "-framerate", str(FPS), "-c:v", "mjpeg", "-i", "-",
                                        "-c:v", "libx264", "-preset", "slow", "-crf", "20", "-pix_fmt", "yuv420p", "-movflags", "+faststart",
                                        "-map_metadata", "-1", str(out)], stdin=subprocess.PIPE)
                t = Tour(page, enc.stdin)
                tour(t)
                enc.stdin.close()
                if enc.wait():
                    sys.exit("ffmpeg failed")
                browser.close()
            print(f"wrote {out}: {t.frames / FPS:.0f} seconds, {out.stat().st_size / 1e6:.1f} MB")
        finally:
            server.terminate()
            server.wait()


if __name__ == "__main__":
    main()
