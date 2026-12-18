#!/usr/bin/env python3
"""tokens.json (+ extensoes) -> tokens.css. So stdlib: o console (ADR-0023) nao admite dependencia de runtime.
Uso: tokens_to_css.py tokens.json saida.css [extensao.json ...]"""
import json, sys
src, out, exts = sys.argv[1], sys.argv[2], sys.argv[3:]
t = json.load(open(src, encoding="utf-8"))
for e in exts:
    t["color"]["tokens"] += json.load(open(e, encoding="utf-8"))["color"]["tokens"]
themes = [x["id"] for x in t["color"]["themes"]]
block = lambda th: "".join(f"  --{c['name']}: {c['value'][th]};\n" for c in t["color"]["tokens"])
css = ["/* GERADO por tokens_to_css.py a partir de tokens.json. Nao editar. */\n"]
for f in t["type"]["fonts"]:
    css.append(f"@font-face {{ font-family: \"{f['family']}\"; font-weight: {f['weight']}; font-style: normal; font-display: swap; src: url(\"{f['file']}\") format(\"woff2\"); }}\n")
shared = "".join(f"  --font-{k}: {v};\n" for k, v in t["type"]["families"].items())
for key in ("spacing", "radius", "canvas", "safe"):
    shared += "".join(f"  --{x['name']}: {x['value']};\n" for x in t[key]["tokens"])
css.append(f":root {{\n{shared}{block('noite')}  color-scheme: dark;\n}}\n")
css.append(f"@media (prefers-color-scheme: light) {{\n  :root:not([data-theme]) {{\n{block('papel')}  color-scheme: light;\n  }}\n}}\n")
for th in themes:
    css.append(f":root[data-theme=\"{th}\"] {{\n{block(th)}  color-scheme: {'dark' if th=='noite' else 'light'};\n}}\n")
open(out, "w", encoding="utf-8").write("\n".join(css))
