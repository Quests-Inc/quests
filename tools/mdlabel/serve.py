"""Line-role classifier. One JSON object per line in, one JSON object per line out."""

import json
import os
import re
import sys
from pathlib import Path

import torch
from transformers import AutoModelForSequenceClassification, AutoTokenizer

LABELS = ["plain", "h1", "h2", "h3", "ul", "ol"]
HEAD = re.compile(r"^(#{1,6})[ \t]+(.*\S)\s*$")
HEAD_TIGHT = re.compile(r"^(#{1,6})(\S.*\S)\s*$")
UL = re.compile(r"^[ \t]{0,3}[-*+][ \t]+\[(?: |x|X)\][ \t]+(.*\S)\s*$|^[ \t]{0,3}[-*+][ \t]+(.*\S)\s*$")
OL = re.compile(r"^[ \t]{0,3}\d{1,3}[.)][ \t]+(.*\S)\s*$")
FENCE = re.compile(r"^[ \t]{0,3}(`{3,}|~{3,})")
TABLE = re.compile(r"^[ \t]*\|")
RULE = re.compile(r"^[ \t]{0,3}([-*_])\1{2,}\s*$")
IMG = re.compile(r"!\[[^\]]*\]\([^)\s]+\)")
LINK = re.compile(r"\[([^\]]*)\]\([^)\s]+\)")
TICK = re.compile(r"`([^`]*)`")
EMPH = re.compile(r"(\*\*|__|~~)")
WS = re.compile(r"\s+")


def strip_inline(text: str) -> str:
    text = IMG.sub(" ", text)
    text = LINK.sub(lambda m: m.group(1), text)
    text = TICK.sub(lambda m: m.group(1), text)
    text = EMPH.sub("", text)
    text = text.replace("*", "").replace("_", "")
    return WS.sub(" ", text).strip()


def body_of(line: str) -> str:
    matched = HEAD.match(line) or HEAD_TIGHT.match(line)
    if matched:
        return strip_inline(matched.group(2))
    matched = OL.match(line)
    if matched:
        return strip_inline(matched.group(1))
    matched = UL.match(line)
    if matched:
        return strip_inline(matched.group(1) or matched.group(2) or "")
    return strip_inline(line)


def prepare(src: str) -> tuple[list[dict[str, str]], list[tuple[int, str]]]:
    rows: list[dict[str, str]] = []
    ask: list[tuple[int, str]] = []
    fenced = False
    for raw in src.splitlines():
        line = raw.rstrip()
        if FENCE.match(line):
            fenced = not fenced
            rows.append({"text": line, "label": "keep"})
            continue
        if fenced or TABLE.match(line) or RULE.match(line):
            rows.append({"text": line, "label": "keep"})
            continue
        text = body_of(line)
        if len(text) < 2:
            rows.append({"text": line, "label": "keep"})
            continue
        rows.append({"text": text, "label": ""})
        ask.append((len(rows) - 1, text))
    return rows, ask


def main() -> None:
    folder = os.environ.get("QUESTS_MDLABEL_DIR") or str(Path.home() / ".cache" / "quests-mdlabel")
    tok = AutoTokenizer.from_pretrained(folder)
    model = AutoModelForSequenceClassification.from_pretrained(folder)
    model.eval()
    names = [model.config.id2label[i] for i in range(len(LABELS))]
    sys.stdout.write('{"ready":true}\n')
    sys.stdout.flush()
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            src = json.loads(line).get("text") or ""
            rows, ask = prepare(src)
            if ask:
                texts = [text for _, text in ask]
                enc = tok(texts, truncation=True, max_length=96, padding=True, return_tensors="pt")
                with torch.no_grad():
                    pred = model(**enc).logits.argmax(-1).tolist()
                for (idx, _), lab in zip(ask, pred, strict=True):
                    rows[idx]["label"] = names[lab] if 0 <= lab < len(names) else "plain"
        except Exception:
            rows = []
        sys.stdout.write(json.dumps({"lines": rows}, ensure_ascii=False) + "\n")
        sys.stdout.flush()


if __name__ == "__main__":
    main()
