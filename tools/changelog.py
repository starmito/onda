#!/usr/bin/env python3
"""tools/changelog.py — mantiene el CHANGELOG a partir de los commits.

La fuente de verdad son los commits convencionales (`feat:`, `fix:`, ...): el
CHANGELOG se deriva de ellos, no se copia a mano.

Uso:
  python3 tools/changelog.py --update     regenera la sección [Unreleased]
  python3 tools/changelog.py --check      falla si hay feat/fix sin reflejar
  python3 tools/changelog.py --release X.Y.Z  congela [Unreleased] como versión
  python3 tools/changelog.py --dry-run    enseña lo que escribiría

Reglas:
  - `### Novedades` es texto humano (lo que ve el usuario en el aviso) y se
    conserva tal cual. `--release` exige que no esté vacío.
  - El resto de secciones se regeneran desde los commits y llevan un marcador
    `<!-- c:sha -->` para poder comprobar que nada se queda fuera. El marcador
    desaparece al congelar la versión.
"""
from __future__ import annotations

import argparse
import datetime as dt
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CHANGELOG = ROOT / "CHANGELOG.md"
TAG_GLOB = "onda-v*"
UNRELEASED = "Unreleased"
HUMAN_SECTION = "Novedades"

SECTION_BY_TYPE = {
    "feat": "Añadido",
    "fix": "Corregido",
    "perf": "Rendimiento",
    "docs": "Interno",
    "test": "Interno",
    "build": "Interno",
    "ci": "Interno",
    "chore": "Interno",
    "refactor": "Interno",
    "style": "Interno",
}
SECTION_ORDER = ["Añadido", "Corregido", "Rendimiento", "Interno"]
SKIP_TYPES = {"chore-release"}
COMMIT_RE = re.compile(r"^(\w+)(?:\(([^)]*)\))?(!?):\s*(.+)$")
MARKER_RE = re.compile(r"\s*<!--\s*c:([0-9a-f]{7,40})\s*-->\s*$", re.MULTILINE)
HEADING_RE = re.compile(r"^##\s+\[([^\]]+)\]\s*(?:-\s*(.+?))?\s*$")


def git(*args: str) -> str:
    return subprocess.run(["git", "-C", str(ROOT), *args],
                          capture_output=True, text=True, check=True).stdout


def last_tag() -> str | None:
    tags = git("tag", "--merged", "HEAD", "--sort=-v:refname", "--list", TAG_GLOB).split()
    return tags[0] if tags else None


def commits_since_tag(since: str | None = None) -> list[tuple[str, str, str, str]]:
    """[(sha, tipo, scope, asunto)] desde el último tag, sin merges."""
    tag = since or last_tag()
    rng = f"{tag}..HEAD" if tag else "HEAD"
    out = git("log", rng, "--no-merges", "--format=%h%x09%s")
    result = []
    for line in out.splitlines():
        if "\t" not in line:
            continue
        sha, subject = line.split("\t", 1)
        if subject.startswith("merge:"):
            continue
        m = COMMIT_RE.match(subject)
        if not m:
            result.append((sha, "otros", "", subject))
            continue
        tipo, scope, _bang, desc = m.groups()
        scope = scope or ""
        if tipo == "chore" and (scope.lower() == "release" or desc.lower().startswith("release")):
            continue  # el propio commit de release no es una novedad
        if scope.lower() == "changelog":
            continue  # commits del propio automatismo (evita bucle con el hook)
        result.append((sha, tipo.lower(), scope or "", desc.strip()))
    return result


def section_of(tipo: str) -> str | None:
    if tipo == "otros":
        return "Interno"  # un asunto no convencional se documenta igual
    return SECTION_BY_TYPE.get(tipo)


def title_case(text: str) -> str:
    text = text.strip()
    if not text:
        return text
    # Deja el texto del commit tal cual salvo la inicial.
    return text[0].upper() + text[1:]


def bullet(sha: str, scope: str, desc: str) -> str:
    text = f"{scope}: {title_case(desc)}" if scope else title_case(desc)
    return f"- {text} <!-- c:{sha} -->"


def split_sections(block: list[str]) -> tuple[list[str], dict[str, list[str]]]:
    """Separa el preámbulo (antes del primer ###) y las secciones ###."""
    pre: list[str] = []
    sections: dict[str, list[str]] = {}
    current: str | None = None
    for line in block:
        if line.startswith("### "):
            current = line[4:].strip()
            sections[current] = []
        elif current is None:
            pre.append(line)
        else:
            sections[current].append(line)
    return pre, sections


def find_block(lines: list[str], version: str) -> tuple[int, int] | None:
    start = None
    for i, line in enumerate(lines):
        m = HEADING_RE.match(line.strip())
        if m and m.group(1).strip().lower() == version.lower():
            start = i
            continue
        if start is not None and line.startswith("## ["):
            return start, i
    return (start, len(lines)) if start is not None else None


def trim(block: list[str]) -> list[str]:
    while block and not block[0].strip():
        block.pop(0)
    while block and not block[-1].strip():
        block.pop()
    return block


def build_unreleased(lines: list[str], commits: list[tuple[str, str, str, str]]) -> list[str]:
    bounds = find_block(lines, UNRELEASED)
    existing_sections: dict[str, list[str]] = {}
    if bounds:
        _, existing_sections = split_sections(lines[bounds[0] + 1:bounds[1]])

    human = trim(list(existing_sections.get(HUMAN_SECTION, [])))

    generated: dict[str, list[str]] = {name: [] for name in SECTION_ORDER}
    seen: set[str] = set()
    for sha, tipo, scope, desc in commits:
        name = section_of(tipo)
        if not name:
            continue
        # no dupliques si ya estaba escrito a mano con el mismo marcador
        seen.add(sha)
        generated[name].append(bullet(sha, scope, desc))

    # conserva bullets ya presentes en secciones generadas (marcador o texto)
    for name, body in existing_sections.items():
        if name == HUMAN_SECTION:
            continue
        target = generated.setdefault(name, [])
        for line in body:
            if not line.strip().startswith("- "):
                continue
            m = MARKER_RE.search(line)
            if m and m.group(1)[:7] in {c[0][:7] for c in commits}:
                if line not in target:
                    target.append(line)

    out = [f"## [{UNRELEASED}]", ""]
    if human:
        out += [f"### {HUMAN_SECTION}", ""] + human + [""]
    else:
        out += [f"### {HUMAN_SECTION}", "",
                "<!-- Escribe aquí, en cristiano, lo que verá el usuario en el aviso. -->", ""]
    for name in SECTION_ORDER:
        body = trim(generated.get(name, []))
        if body:
            out += [f"### {name}", ""] + body + [""]
    return trim(out) + [""]


def write_unreleased(text: str, block: list[str]) -> str:
    lines = text.splitlines()
    bounds = find_block(lines, UNRELEASED)
    block = trim(block)
    if bounds:
        new = lines[:bounds[0]] + block + [""] + lines[bounds[1]:]
    else:
        # tras el título "# Changelog"
        idx = 1 if lines and lines[0].startswith("# ") else 0
        new = lines[:idx] + [""] + block + [""] + lines[idx:]
    return "\n".join(new).rstrip("\n") + "\n"


def cmd_update(dry: bool, since: str | None = None) -> int:
    text = CHANGELOG.read_text(encoding="utf-8")
    block = build_unreleased(text.splitlines(), commits_since_tag(since))
    new = write_unreleased(text, block)
    if dry:
        print("\n".join(trim(block.copy())))
        return 0
    if new != text:
        CHANGELOG.write_text(new, encoding="utf-8")
        print("CHANGELOG.md actualizado ([Unreleased])")
    else:
        print("CHANGELOG.md ya estaba al día")
    return 0


def cmd_check(since: str | None = None) -> int:
    text = CHANGELOG.read_text(encoding="utf-8")
    present = {m.group(1)[:7] for m in MARKER_RE.finditer(text)}
    missing = [(sha, tipo, desc) for sha, tipo, _s, desc in commits_since_tag(since)
               if tipo in {"feat", "fix", "perf"} and sha[:7] not in present]
    if missing:
        print("ERROR: hay cambios sin reflejar en CHANGELOG.md:", file=sys.stderr)
        for sha, tipo, desc in missing:
            print(f"  {sha} {tipo}: {desc}", file=sys.stderr)
        print("Ejecuta: python3 tools/changelog.py --update", file=sys.stderr)
        return 1
    print("CHANGELOG al día")
    return 0


def cmd_release(version: str) -> int:
    version = version if version.startswith("v") else f"v{version}"
    text = CHANGELOG.read_text(encoding="utf-8")
    lines = text.splitlines()
    bounds = find_block(lines, UNRELEASED)
    if not bounds:
        print("ERROR: no existe la sección [Unreleased]", file=sys.stderr)
        return 1
    body = lines[bounds[0] + 1:bounds[1]]
    pre, sections = split_sections(body)
    human = trim(list(sections.get(HUMAN_SECTION, [])))
    human = [l for l in human if not l.strip().startswith("<!--")]
    if not human:
        print("ERROR: '### Novedades' está vacío: es lo que verá el usuario. Escríbelo antes de publicar.",
              file=sys.stderr)
        return 1

    out = [f"## [{version}] - {dt.date.today().isoformat()}", ""]
    out += [f"### {HUMAN_SECTION}", ""] + human + [""]
    for name in SECTION_ORDER:
        sec = trim(list(sections.get(name, [])))
        sec = [MARKER_RE.sub("", l) for l in sec]
        sec = [l for l in sec if not l.strip().startswith("<!--")]
        if trim(sec.copy()):
            out += [f"### {name}", ""] + trim(sec) + [""]
    for name, sec in sections.items():
        if name in SECTION_ORDER or name == HUMAN_SECTION:
            continue
        sec = trim([MARKER_RE.sub("", l) for l in sec])
        if sec:
            out += [f"### {name}", ""] + sec + [""]

    block = trim(out) + [""]
    new = lines[:bounds[0]] + block + lines[bounds[1]:]
    # deja una sección Unreleased limpia al principio
    fresh = [f"## [{UNRELEASED}]", "", f"### {HUMAN_SECTION}", ""]
    new = new[:bounds[0]] + [""] + fresh + new[bounds[0]:]
    CHANGELOG.write_text("\n".join(new).rstrip("\n") + "\n", encoding="utf-8")
    print(f"CHANGELOG: [Unreleased] congelada como {version}")
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description="Mantiene CHANGELOG.md desde los commits")
    g = ap.add_mutually_exclusive_group(required=True)
    g.add_argument("--update", action="store_true")
    g.add_argument("--check", action="store_true")
    g.add_argument("--release", metavar="VERSION")
    g.add_argument("--dry-run", action="store_true")
    ap.add_argument("--since", metavar="TAG", help="pruebas: contar desde TAG en vez del último")
    args = ap.parse_args()
    if args.check:
        return cmd_check(args.since)
    if args.release:
        return cmd_release(args.release)
    return cmd_update(args.dry_run, args.since)


if __name__ == "__main__":
    sys.exit(main())