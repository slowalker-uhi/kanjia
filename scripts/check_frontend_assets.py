#!/usr/bin/env python3
"""Static checks for frontend assets under internal/web/dist/.

Catches silent CSS/HTML/JS regressions without needing a browser:
  1. Every CSS var(--foo) referenced in dist/assets/css/*.css (and inline styles
     in HTML/JS) must either be defined in tokens.css, set as a local CSS custom
     property in CSS/JS, or carry an explicit fallback for runtime-only vars.
  2. No raw hex / rgb() / rgba() colors outside tokens.css (and offline.html
     standalone inline styles).
  3. Every stylesheet / asset precached in sw.js (SHELL_ASSETS) and linked from
     index.html / share.html exists on disk under internal/web/dist/.
  4. No known HTML/JS traps (e.g. type="pass", legacy broken tokens --fg-dim,
     --bg-soft, --muted, --surface-1, --bad, --border).
"""

from __future__ import annotations

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
DIST = ROOT / "internal" / "web" / "dist"
CSS_DIR = DIST / "assets" / "css"
JS_DIR = DIST / "assets" / "js"

# Broken legacy variable names that must never reappear.
FORBIDDEN_VARS = {
    "--fg-dim",
    "--bg-soft",
    "--muted",
    "--surface-1",
    "--bad",
    "--border",
}

# Runtime custom properties intentionally set inline by JS/templates with a CSS fallback.
RUNTIME_INLINE_VARS = {
    "--type-color",
    "--stage-ar",
    "--drawer-w",
    "--sw",
}

CSS_DEF_RE = re.compile(r"(--[a-zA-Z0-9_-]+)\s*:")
CSS_VAR_RE = re.compile(r"var\(\s*(--[a-zA-Z0-9_-]+)\s*(?:,([^)]+))?\)")
RAW_COLOR_RE = re.compile(
    r"(#[0-9a-fA-F]{3,8}\b|rgba?\s*\(\s*\d)"
)
COMMENT_RE = re.compile(r"/\*.*?\*/", re.DOTALL)
HTML_LINK_RE = re.compile(r"""(?:href|src)=["']([^"'?#]+)(?:\?[^"']*)?["']""")
SW_ARRAY_RE = re.compile(r"SHELL_ASSETS\s*=\s*\[(.*?)\]", re.DOTALL)
SW_STR_RE = re.compile(r"""["']([^"']+)["']""")
TYPE_PASS_RE = re.compile(r"""type\s*=\s*["']pass["']""", re.IGNORECASE)


def strip_css_comments(text: str) -> str:
    return COMMENT_RE.sub("", text)


def collect_defined_vars() -> set[str]:
    defined: set[str] = set()
    for p in sorted(CSS_DIR.glob("*.css")):
        clean = strip_css_comments(p.read_text(encoding="utf-8"))
        defined.update(CSS_DEF_RE.findall(clean))
    # Also scan JS for style.setProperty("--foo", ...) or inline --foo:
    for p in sorted(JS_DIR.rglob("*.js")):
        text = p.read_text(encoding="utf-8")
        for m in re.finditer(r"""setProperty\(\s*["'](--[a-zA-Z0-9_-]+)["']""", text):
            defined.add(m.group(1))
        for m in re.finditer(r"""(--[a-zA-Z0-9_-]+)\s*:""", text):
            defined.add(m.group(1))
    return defined


def check_css(defined: set[str], errors: list[str]) -> None:
    tokens_path = CSS_DIR / "tokens.css"
    if not tokens_path.exists():
        errors.append("missing internal/web/dist/assets/css/tokens.css")
        return

    for p in sorted(CSS_DIR.glob("*.css")):
        rel = p.relative_to(ROOT).as_posix()
        raw = p.read_text(encoding="utf-8")
        clean = strip_css_comments(raw)

        # 1. Check undefined or forbidden CSS variables
        for lineno, line in enumerate(raw.splitlines(), 1):
            line_clean = strip_css_comments(line)
            for m in CSS_VAR_RE.finditer(line_clean):
                name = m.group(1)
                if name in FORBIDDEN_VARS:
                    errors.append(f"{rel}:{lineno}: forbidden legacy token {name}")
                elif name not in defined and name not in RUNTIME_INLINE_VARS:
                    errors.append(f"{rel}:{lineno}: undefined CSS var({name})")

        # 2. Check no raw hex/rgb colors outside tokens.css
        if p.name != "tokens.css":
            for lineno, line in enumerate(clean.splitlines(), 1):
                for m in RAW_COLOR_RE.finditer(line):
                    errors.append(f"{rel}:{lineno}: raw color '{m.group(1)}' outside tokens.css")


def check_js_and_html_vars_and_traps(defined: set[str], errors: list[str]) -> None:
    files = list(sorted(DIST.glob("*.html"))) + list(sorted(JS_DIR.rglob("*.js")))
    for p in files:
        rel = p.relative_to(ROOT).as_posix()
        text = p.read_text(encoding="utf-8")
        for lineno, line in enumerate(text.splitlines(), 1):
            if TYPE_PASS_RE.search(line):
                errors.append(f'{rel}:{lineno}: invalid input type="pass" (must be type="password")')
            for m in CSS_VAR_RE.finditer(line):
                name = m.group(1)
                if name in FORBIDDEN_VARS:
                    errors.append(f"{rel}:{lineno}: forbidden legacy token {name}")
                elif name not in defined and name not in RUNTIME_INLINE_VARS:
                    errors.append(f"{rel}:{lineno}: undefined CSS var({name})")


def check_html_links(errors: list[str]) -> None:
    for html_name in ("index.html", "share.html"):
        p = DIST / html_name
        if not p.exists():
            errors.append(f"missing {p.relative_to(ROOT).as_posix()}")
            continue
        text = p.read_text(encoding="utf-8")
        for m in HTML_LINK_RE.finditer(text):
            ref = m.group(1)
            if not ref or ref.startswith(("http://", "https://", "#", "data:")):
                continue
            target = DIST / ref.lstrip("/")
            if not target.exists():
                errors.append(f"{html_name}: linked asset does not exist: {ref}")


def check_sw_precache(errors: list[str]) -> None:
    sw = DIST / "sw.js"
    if not sw.exists():
        errors.append("missing internal/web/dist/sw.js")
        return
    text = sw.read_text(encoding="utf-8")
    m = SW_ARRAY_RE.search(text)
    if not m:
        errors.append("sw.js: SHELL_ASSETS array not found")
        return
    assets = SW_STR_RE.findall(m.group(1))
    if not assets:
        errors.append("sw.js: SHELL_ASSETS is empty")
        return
    for asset in assets:
        if asset == "/":
            target = DIST / "index.html"
        else:
            target = DIST / asset.lstrip("/")
        if not target.exists():
            errors.append(f"sw.js: SHELL_ASSETS entry does not exist on disk: {asset}")


def main() -> int:
    errors: list[str] = []
    defined = collect_defined_vars()
    check_css(defined, errors)
    check_js_and_html_vars_and_traps(defined, errors)
    check_html_links(errors)
    check_sw_precache(errors)

    if errors:
        print(f"check_frontend_assets: FAILED ({len(errors)} issue(s))", file=sys.stderr)
        for e in errors:
            print("  " + e, file=sys.stderr)
        return 1

    css_count = len(list(CSS_DIR.glob("*.css")))
    print(f"check_frontend_assets: OK ({len(defined)} CSS tokens, {css_count} stylesheets checked)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
