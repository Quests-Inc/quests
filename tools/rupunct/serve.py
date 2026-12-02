"""RUPunct_big as a one-line JSON worker. Answers which words want a comma after them."""

import json
import os
import sys

import torch
from transformers import AutoModelForTokenClassification, AutoTokenizer

NAME = os.environ.get("QUESTS_RUPUNCT_DIR") or "RUPunct/RUPunct_big"
tok = AutoTokenizer.from_pretrained(NAME, strip_accents=False, add_prefix_space=True)
model = AutoModelForTokenClassification.from_pretrained(NAME)
model.eval()
id2 = model.config.id2label


def commas(words: list[str]) -> list[bool]:
    if not words:
        return []
    enc = tok(words, is_split_into_words=True, return_tensors="pt")
    with torch.no_grad():
        pred = model(**enc).logits.argmax(-1)[0].tolist()
    seen: dict[int, str] = {}
    for i, wid in enumerate(enc.word_ids(0)):
        if wid is None or wid in seen:
            continue
        seen[wid] = id2[pred[i]]
    return [seen.get(i, "").endswith("_COMMA") for i in range(len(words))]


def main() -> None:
    sys.stdout.write('{"ready":true}\n')
    sys.stdout.flush()
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            words = json.loads(line).get("words") or []
            flags = commas([str(w) for w in words])
        except Exception:
            flags = []
        sys.stdout.write(json.dumps({"comma": flags}, ensure_ascii=False) + "\n")
        sys.stdout.flush()


if __name__ == "__main__":
    main()
