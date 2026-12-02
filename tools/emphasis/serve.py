"""Emphasis worker. Wraps words the classifier is sure about in **. Code fences stay untouched."""

import json
import os
import re
import sys
from pathlib import Path

import torch
from transformers import AutoModelForTokenClassification, AutoTokenizer

LABELS = ["O", "B-em", "I-em"]
THR = 0.93
FENCE = re.compile(r"^[ \t]{0,3}(`{3,}|~{3,})")
TICK = re.compile(r"`[^`]*`")
WORD = re.compile(r"\S+")
MAX_LEN = 160
WINDOW = 80


def prose_and_words(src: str) -> tuple[str, list[tuple[int, int]]]:
    """Text with ** removed, plus char spans of words outside code fences."""
    chars: list[str] = []
    spans: list[tuple[int, int]] = []
    fenced = False
    for raw in src.splitlines(keepends=True):
        body = raw[:-1] if raw.endswith("\n") else raw
        nl = "\n" if raw.endswith("\n") else ""
        if FENCE.match(body):
            fenced = not fenced
            chars.append(body + nl)
            continue
        if fenced:
            chars.append(body + nl)
            continue
        i = 0
        stripped: list[str] = []
        while i < len(body):
            if body.startswith("**", i):
                j = body.find("**", i + 2)
                if j != -1:
                    stripped.append(body[i + 2 : j])
                    i = j + 2
                    continue
            if body.startswith("`", i):
                j = body.find("`", i + 1)
                if j != -1:
                    stripped.append(body[i : j + 1])
                    i = j + 1
                    continue
            stripped.append(body[i])
            i += 1
        line = "".join(stripped)
        base = len("".join(chars))
        chars.append(line + nl)
        for a, b in word_spans(line):
            spans.append((base + a, base + b))
    return "".join(chars), spans


def word_spans(line: str) -> list[tuple[int, int]]:
    """Word ranges, skipping a span that already wears backticks."""
    held = [m.span() for m in TICK.finditer(line)]
    found = []
    for match in WORD.finditer(line):
        if any(match.start() < b and a < match.end() for a, b in held):
            continue
        found.append(match.span())
    return found


def predict(model, tok, words: list[str]) -> list[str]:
    labels = ["O"] * len(words)
    for start in range(0, len(words), WINDOW):
        chunk = words[start : start + WINDOW]
        enc = tok(chunk, is_split_into_words=True, truncation=True, max_length=MAX_LEN, return_tensors="pt")
        word_ids = enc.word_ids(0)
        with torch.no_grad():
            prob = torch.softmax(model(**enc).logits[0], dim=-1)
        seen: set[int] = set()
        for idx, wid in enumerate(word_ids):
            if wid is None or wid in seen:
                continue
            seen.add(wid)
            score, lab = prob[idx].max(dim=0)
            name = LABELS[int(lab)]
            if name != "O" and float(score) < THR:
                name = "O"
            labels[start + wid] = name
    return labels


def wrap(plain: str, spans: list[tuple[int, int]], labels: list[str]) -> tuple[str, int]:
    groups: list[list[int]] = []
    for (a, b), lab in zip(spans, labels, strict=True):
        if lab == "O":
            continue
        if groups and not plain[groups[-1][1] : a].strip():
            groups[-1][1] = b
            continue
        groups.append([a, b])
    out = plain
    for a, b in reversed(groups):
        out = out[:a] + "**" + out[a:b] + "**" + out[b:]
    return out, len(groups)


def emphasize(src: str, model, tok) -> tuple[str, int]:
    plain, spans = prose_and_words(src)
    if not spans:
        return plain, 0
    words = [plain[a:b] for a, b in spans]
    labels = predict(model, tok, words)
    return wrap(plain, spans, labels)


def self_check() -> None:
    plain, spans = prose_and_words("Это важное слово.\n")
    assert [plain[a:b] for a, b in spans] == ["Это", "важное", "слово."]
    text, n = wrap(plain, spans, ["O", "B-em", "I-em"])
    assert text == "Это **важное слово.**\n" and n == 1, text
    kept, kept_spans = prose_and_words("до `path/to` после\n")
    assert "`path/to`" in kept
    assert all("`" not in kept[a:b] for a, b in kept_spans)


def main() -> None:
    self_check()
    folder = os.environ.get("QUESTS_EMPHASIS_DIR") or str(Path.home() / ".cache" / "quests-emphasis")
    tok = AutoTokenizer.from_pretrained(folder)
    model = AutoModelForTokenClassification.from_pretrained(folder)
    model.eval()
    sys.stdout.write('{"ready":true}\n')
    sys.stdout.flush()
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            src = json.loads(line).get("text") or ""
            text, n = emphasize(src, model, tok)
        except Exception:
            text, n = "", 0
        sys.stdout.write(json.dumps({"text": text, "spans": n}, ensure_ascii=False) + "\n")
        sys.stdout.flush()


if __name__ == "__main__":
    main()
