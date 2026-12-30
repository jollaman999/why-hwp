"""Write internal/engine/fontsums.txt: the SHA-256 of every font rhwp can ask for.

Usage (from the repository root, with an rhwp tree patched by patch-rhwp.sh):
  python3 wasm/font-sums.py wasm/rhwp-src > /tmp/fontsums.txt
  diff internal/engine/fontsums.txt /tmp/fontsums.txt

The URLs are the ones why_hwp_known_url in rhwp's native_webfonts.rs accepts,
which font-install checks, so no other URL can enter the font cache. Each is
downloaded once. A hash that changed for a URL already in the list means the
file behind the URL changed: find out why before committing it.
"""
import concurrent.futures
import hashlib
import json
import pathlib
import re
import sys
import urllib.request

FONT_MAGIC = (b"wOFF", b"wOF2", b"OTTO", b"\0\1\0\0", b"ttcf", b"true")
CDN = "https://cdn.jsdelivr.net/"

root = pathlib.Path(sys.argv[1])
code = (root / "src/renderer/native_webfonts.rs").read_text(encoding="utf-8")
rules = json.loads((root / "assets/font-rules/font_rule_registry_v2.json").read_text(encoding="utf-8"))["rules"]


def body(name):
    """The source of fn name, up to the closing brace in the first column."""
    start = code.index(f"fn {name}(")
    return code[start : code.index("\n}\n", start)]


constants = dict(re.findall(r'const (\w+): &str =\s*"([^"]+)"', code))
known = body("why_hwp_known_url")
sources = {constants[name] for name in re.findall(r"\b(GENERIC_\w+|NOTO_\w+)\.into\(\)", known)}
sources |= set(re.findall(r'"(fonts/[^"]+)"\.into\(\)', known))
if "WHY_HWP_TINOS.files" not in known or len(sources) != 4:
    sys.exit("why_hwp_known_url changed; bring this script in line with it")
twin = code[code.index("pub const WHY_HWP_TINOS") :]
twin = dict(re.findall(r'"(https://[^"]+)",\s*"([0-9a-f]{64})"', twin[: twin.index("\n};")]))
sources |= set(twin)
for rule in rules:
    supply = rule.get("supply") or {}
    if rule["status"] == "active" and supply.get("kind") == "canvas2d-webfont" and supply.get("unicodeRange") is None:
        sources.add(supply["sourceUrl"])

revisions = re.findall(r'"([0-9a-f]{40})"', body("source_url"))
if len(revisions) != 2:
    sys.exit("source_url changed; bring this script in line with it")
kopub = dict(zip(("KoPubBatang", "KoPubDotum"), revisions))


def source_url(source):
    """source_url of native_webfonts.rs."""
    name = source.rsplit("/", 1)[-1]
    family = name.split("-", 1)[0]
    if family in kopub and name.endswith(".woff"):
        return f"{CDN}gh/fonts-archive/{family}@{kopub[family]}/{name[:-5]}.ttf"
    if source.startswith("fonts/"):
        return f"{CDN}gh/edwardkim/rhwp@{constants['PROJECT_FONT_COMMIT']}/assets/fonts/{source[6:]}"
    if source.startswith(CDN) and not set("?#\\") & set(source):
        return source
    return None


pinned = dict(re.findall(r'"([^"/]+\.ttf)" => \{?\s*Some\("([0-9a-f]{64})"\)', body("expected_kopub_hash")))
urls = sorted(filter(None, map(source_url, sources)))


def fetch(url):
    try:
        with urllib.request.urlopen(url, timeout=120) as r:
            data = r.read()
    except OSError as e:
        return url, None, str(e)
    if not data.startswith(FONT_MAGIC):
        return url, None, f"not a font file: {data[:16]!r}"
    got = hashlib.sha256(data).hexdigest()
    want = twin.get(url) or pinned.get(url.rsplit("/", 1)[-1])
    if want and want != got:
        return url, None, f"SHA-256 {got}, but rhwp pins {want}"
    return url, got, "pinned by rhwp" if want else ""


with concurrent.futures.ThreadPoolExecutor(6) as pool:
    results = list(pool.map(fetch, urls))

print("# SHA-256 of every font the engine can ask for. Written by wasm/font-sums.py;")
print("# regenerate it when rhwp moves. A URL that is not here is not downloaded.")
bad = 0
for url, got, note in results:
    if got:
        print(f"{got}  {url}")
    else:
        bad += 1
        print(f"{url}: {note}", file=sys.stderr)
checked = sum(1 for _, got, note in results if got and note)
print(f"{len(urls)} URLs, {len(urls) - bad} hashed, {checked} of them match a hash rhwp pins, {bad} failed", file=sys.stderr)
sys.exit(1 if bad else 0)
