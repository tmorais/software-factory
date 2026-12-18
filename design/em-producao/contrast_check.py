#!/usr/bin/env python3
"""Falha (exit 1) se algum par texto/fundo do tokens.css ficar abaixo de 4.5:1 (WCAG 2.2 AA, texto normal)."""
import re, sys
css = open(sys.argv[1], encoding="utf-8").read()
def theme(sel):
    m = re.search(re.escape(sel) + r"\s*\{(.*?)\}", css, re.S); return dict(re.findall(r"--([a-z0-9-]+):\s*(#[0-9A-Fa-f]{6})", m.group(1)))
def lum(h):
    h=h.lstrip('#'); f=lambda c:(c/255)/12.92 if c/255<=0.03928 else (((c/255)+0.055)/1.055)**2.4
    r,g,b=[int(h[i:i+2],16) for i in (0,2,4)]; return 0.2126*f(r)+0.7152*f(g)+0.0722*f(b)
cr=lambda a,b:(max(lum(a),lum(b))+.05)/(min(lum(a),lum(b))+.05)
bad=0
for name,sel in (("noite",':root[data-theme="noite"]'),("papel",':root[data-theme="papel"]')):
    t=theme(sel)
    for fg in ("ink","ink-muted","signal","data-b","status-ok","status-warn","status-danger","status-info"):
        for bg in ("ground","raised"):
            r=cr(t[fg],t[bg]); ok=r>=4.5; bad+=not ok
            print(f"{name:6} {fg:13} on {bg:7} {r:5.2f}  {'ok' if ok else 'FALHA'}")
sys.exit(1 if bad else 0)
