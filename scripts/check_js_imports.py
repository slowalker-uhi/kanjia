#!/usr/bin/env python3
"""check_js_imports.py - catch a module that uses a name it never imported.

The frontend has no bundler: `internal/web/dist` is the source, served as plain
ES modules. A missing import is therefore not a build error - the file parses,
the browser resolves nothing at load time, and the page dies at render with
"X is not defined". v0.36.29 shipped exactly that: views/overview.js called
lensState() without importing it and the whole dashboard showed its error
banner (KJ-UI-R26-003).

`check_js_syntax.py` cannot see this because the file is valid JavaScript. This
checker compares the names a module exports against the names every other
module uses, and reports a use of an exported name that the file neither imports
nor declares itself.

Usage:
  python3 scripts/check_js_imports.py [--root internal/web/dist/assets/js]
Exit code 0 when clean, 1 when a use of a foreign export is missing its import.
"""
import argparse
import io
import os
import re
import sys

EXPORT_FN = re.compile(r'\bexport\s+(?:async\s+)?function\s+([A-Za-z_$][\w$]*)')
EXPORT_VAR = re.compile(r'\bexport\s+(?:const|let|var)\s+([A-Za-z_$][\w$]*)')
EXPORT_CLASS = re.compile(r'\bexport\s+class\s+([A-Za-z_$][\w$]*)')
EXPORT_LIST = re.compile(r'\bexport\s*\{([^}]*)\}')
IMPORT_LIST = re.compile(r'\bimport\s*\{([^}]*)\}\s*from')
IMPORT_DEFAULT = re.compile(r'\bimport\s+([A-Za-z_$][\w$]*)\s*(?:,|from)')
DECL_FN = re.compile(r'\b(?:async\s+)?function\s+([A-Za-z_$][\w$]*)')
DECL_VAR = re.compile(r'\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)')
DECL_CLASS = re.compile(r'\bclass\s+([A-Za-z_$][\w$]*)')

# Names the platform provides. A module may use them without importing.
GLOBALS = {
    "window", "document", "console", "navigator", "location", "history",
    "localStorage", "sessionStorage", "fetch", "setTimeout", "clearTimeout",
    "setInterval", "clearInterval", "requestAnimationFrame", "cancelAnimationFrame",
    "URL", "URLSearchParams", "Blob", "File", "FileReader", "FormData", "Headers",
    "Request", "Response", "AbortController", "Event", "CustomEvent", "Promise",
    "Map", "Set", "WeakMap", "WeakSet", "Array", "Object", "String", "Number",
    "Boolean", "JSON", "Math", "Date", "RegExp", "Error", "TypeError", "Symbol",
    "Intl", "BigInt", "parseInt", "parseFloat", "isNaN", "isFinite", "encodeURIComponent",
    "decodeURIComponent", "encodeURI", "decodeURI", "alert", "confirm", "prompt",
    "getComputedStyle", "matchMedia", "structuredClone", "queueMicrotask", "atob",
    "btoa", "TextEncoder", "TextDecoder", "performance", "crypto", "indexedDB",
    "RTCPeerConnection", "MediaStream", "WebSocket", "Worker", "Image", "Audio",
    "Notification", "ResizeObserver", "IntersectionObserver", "MutationObserver",
    "CSS", "DOMParser", "XMLHttpRequest", "ImageData", "Path2D", "OffscreenCanvas",
    "requestIdleCallback", "cancelIdleCallback", "reportError", "globalThis",
}


def exported_names(text):
    names = set()
    for rx in (EXPORT_FN, EXPORT_VAR, EXPORT_CLASS):
        names.update(rx.findall(text))
    for body in EXPORT_LIST.findall(text):
        for part in body.split(","):
            part = part.strip()
            if not part:
                continue
            if " as " in part:
                part = part.split(" as ", 1)[1].strip()
            names.add(part)
    names.discard("default")
    return names


def imported_names(text):
    names = set()
    for body in IMPORT_LIST.findall(text):
        for part in body.split(","):
            part = part.strip()
            if not part:
                continue
            if " as " in part:
                part = part.split(" as ", 1)[1].strip()
            names.add(part)
    names.update(IMPORT_DEFAULT.findall(text))
    return names


def declared_names(text):
    names = set()
    for rx in (DECL_FN, DECL_VAR, DECL_CLASS):
        names.update(rx.findall(text))
    # A destructuring declaration, e.g. const { a, b } = api().
    for body in re.findall(r'\b(?:const|let|var)\s*\{([^}]*)\}\s*=', text):
        for part in body.split(","):
            part = part.strip().split(":")[-1].strip()
            if re.match(r'^[A-Za-z_$][\w$]*$', part):
                names.add(part)
    # Parameters shadow an export of the same name, and they are everywhere:
    # (el) => ..., function f(emit) {}. Collecting them keeps the check honest
    # instead of reporting every callback argument as a missing import.
    for body in re.findall(r'function\s*[A-Za-z_$][\w$]*\s*\(([^)]*)\)', text):
        names.update(identifiers(body))
    names.update(arrow_params(text))
    return names


def arrow_params(text):
    """Identifiers in the parameter list of every arrow function.

    A plain regex cannot do this: in `.forEach((el) => {` the first `(` belongs
    to forEach and swallows the inner one. So walk back from each `=>` to the
    paren that actually opens the parameter list.
    """
    out = set()
    for m in re.finditer(r'=>', text):
        i = m.start() - 1
        while i >= 0 and text[i] in ' \t\r\n':
            i -= 1
        if i < 0:
            continue
        if text[i] == ')' :
            depth = 0
            j = i
            while j >= 0:
                if text[j] == ')':
                    depth += 1
                elif text[j] == '(':
                    depth -= 1
                    if depth == 0:
                        break
                j -= 1
            if j < 0:
                continue
            out.update(identifiers(text[j + 1:i]))
        else:
            # Single parameter without parens: `el => ...`
            j = i
            while j >= 0 and re.match(r'[\w$]', text[j]):
                j -= 1
            word = text[j + 1:i + 1]
            if re.match(r'^[A-Za-z_$][\w$]*$', word):
                out.add(word)
    return out


def identifiers(body):
    out = set()
    for part in body.split(","):
        part = part.strip()
        if not part:
            continue
        part = part.split("=")[0].strip()
        if re.match(r'^[A-Za-z_$][\w$]*$', part):
            out.add(part)
    return out


def strip_strings_and_comments(text):
    """Remove comments and string bodies so a mention in prose is not a use."""
    out = []
    i, n = 0, len(text)
    while i < n:
        c = text[i]
        nxt = text[i + 1] if i + 1 < n else ""
        if c == "/" and nxt == "/":
            j = text.find("\n", i)
            i = n if j < 0 else j
            continue
        if c == "/" and nxt == "*":
            j = text.find("*/", i + 2)
            i = n if j < 0 else j + 2
            continue
        if c in "'\"`":
            quote = c
            i += 1
            while i < n:
                if text[i] == "\\":
                    i += 2
                    continue
                if text[i] == quote:
                    i += 1
                    break
                i += 1
            out.append('""')
            continue
        out.append(c)
        i += 1
    return "".join(out)


def scan(root):
    files = {}
    for dirpath, _dirs, names in os.walk(root):
        for name in names:
            if not name.endswith(".js"):
                continue
            path = os.path.join(dirpath, name)
            files[path] = io.open(path, encoding="utf-8", errors="replace").read()

    all_exports = {}
    for path, text in files.items():
        for name in exported_names(text):
            all_exports.setdefault(name, set()).add(path)

    problems = []
    for path, text in files.items():
        code = strip_strings_and_comments(text)
        have = imported_names(text) | declared_names(text) | GLOBALS
        # A name declared inside the file shadows any export of the same name.
        for name in sorted(all_exports):
            if name in have:
                continue
            if path in all_exports[name]:
                continue
            # Only a bare call or a bare property read counts as a use: `emit(`
            # or `emit.x`, not `this.emit(` or `p.el.x`, which are member
            # accesses on some other object and resolve to nothing we can check.
            m = re.search(r'(?<![\w$.])%s\s*[.(]' % re.escape(name), code)
            if not m:
                continue
            # A class method definition looks identical to a call. Skip it: the
            # line starts with the name and ends with `) {`.
            line_start = code.rfind('\n', 0, m.start()) + 1
            line_end = code.find('\n', m.end())
            line = code[line_start:line_end if line_end >= 0 else len(code)]
            if re.match(r'^\s*%s\s*\([^)]*\)\s*\{\s*$' % re.escape(name), line):
                continue
            problems.append((path, name))
    return problems, len(files), len(all_exports)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--root", default="internal/web/dist/assets/js")
    a = ap.parse_args()
    problems, nfiles, nexports = scan(a.root)
    for path, name in problems:
        print("%s: uses %s but never imports it" % (path.replace(os.sep, "/"), name))
    print("check_js_imports: %d files, %d exported names, %d problem(s)"
          % (nfiles, nexports, len(problems)))
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
