"""Compare PyTorch vs ONNX fp32 vs ONNX int8 quality and latency for mdlabel, rupunct, emphasis."""

from __future__ import annotations

import argparse
import importlib.util
import time
from pathlib import Path

import numpy as np
import onnxruntime as ort
import torch
from transformers import (
    AutoModelForSequenceClassification,
    AutoModelForTokenClassification,
    AutoTokenizer,
)

ROOT = Path(__file__).resolve().parents[2]

MDLABEL_SAMPLES = [
    "План на неделю\n\nОсновные задачи\nкупить молоко\nпозвонить врачу\nподготовить отчёт\n\nСначала проверить почту\nПотом ответить коллегам\n\nЭто обычный абзац текста с несколькими словами для проверки классификатора ролей строк.",
    "Архитектура сервиса\nКомпоненты системы\nбаза данных PostgreSQL\nсервер на Go\nфронтенд на Svelte\nЭтапы внедрения\nподготовить схему\nнаписать миграции\nзапустить тесты\nВсе изменения проходят проверку в CI перед релизом.",
    "# Уже заголовок\n- уже пункт\n1. уже нумерованный\n```python\nprint('hello')\n```\n| col | val |\n| --- | --- |\n---",
    "Итоги встречи\nОбсудили сроки запуска проекта и распределение ресурсов между командами.\nРешения\nперенести релиз на пятницу\nдобавить мониторинг очередей\nобновить документацию\nСледующие шаги\nсогласовать макет\nпровести нагрузочное тестирование",
]

RUPUNCT_SAMPLES = [
    "я думаю что мы успеем сделать это до конца недели если конечно не будет проблем",
    "привет как твои дела я вчера купил новую книгу которая оказалась очень интересной",
    "когда наступит весна станет тепло и птицы вернутся из теплых краев",
    "он сказал что завтра пойдет дождь но мы все равно поедем на дачу",
    "к сожалению в этот раз у нас не получилось встретиться однако в следующий вторник я буду свободен",
    "в принципе это хорошее решение хотя нужно еще проверить несколько деталей",
    "если ты хочешь можем пойти в кино или остаться дома и посмотреть сериал",
    "во-первых это быстро во-вторых надежно а в-третьих намного дешевле",
]

EMPHASIS_SAMPLES = [
    "Это очень важное решение, которое повлияет на всю дальнейшую работу команды.",
    "Для запуска сервера необходимо установить переменную окружения DATABASE_URL и проверить доступ к PostgreSQL.",
    "Главная ошибка большинства проектов — отсутствие автоматического тестирования на ранних этапах.",
    "В коде `tools/mdlabel/serve.py` используется модель классификации строк без GPU.",
    "Мы сократили размер Docker-образа с 1.3 ГБ до 150 МБ за счёт отказа от PyTorch и перехода на ONNX Runtime.",
    "Необходимо обязательно сделать резервную копию базы данных перед применением миграции.",
]


def make_session(path: Path) -> ort.InferenceSession:
    opts = ort.SessionOptions()
    opts.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL
    opts.intra_op_num_threads = 4
    return ort.InferenceSession(str(path), sess_options=opts, providers=["CPUExecutionProvider"])


def run_ort(sess: ort.InferenceSession, enc: dict[str, np.ndarray]) -> np.ndarray:
    feeds = {i.name: enc[i.name] for i in sess.get_inputs() if i.name in enc}
    return sess.run(None, feeds)[0]


def softmax(x: np.ndarray) -> np.ndarray:
    e = np.exp(x - np.max(x, axis=-1, keepdims=True))
    return e / np.sum(e, axis=-1, keepdims=True)


def bench_mdlabel(src: Path, onnx_dir: Path) -> None:
    print("\n=== mdlabel ===")
    tok = AutoTokenizer.from_pretrained(str(src))
    pt = AutoModelForSequenceClassification.from_pretrained(str(src)).eval()
    sess_f32 = make_session(onnx_dir / "model.onnx")
    sess_i8 = make_session(onnx_dir / "model.int8.onnx")

    spec = importlib.util.spec_from_file_location("mdlabel_serve", ROOT / "tools" / "mdlabel" / "serve.py")
    assert spec and spec.loader
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    prepare = mod.prepare

    total = 0
    match_f32 = 0
    match_i8 = 0
    t_pt = t_f32 = t_i8 = 0.0
    max_diff_f32 = 0.0
    max_diff_i8 = 0.0

    for text in MDLABEL_SAMPLES:
        _, ask = prepare(text)
        texts = [t for _, t in ask]
        enc_pt = tok(texts, truncation=True, max_length=96, padding=True, return_tensors="pt")
        enc_np = {k: v.numpy() for k, v in enc_pt.items()}

        t0 = time.perf_counter()
        with torch.no_grad():
            logits_pt = pt(**enc_pt).logits.numpy()
        t_pt += time.perf_counter() - t0

        t0 = time.perf_counter()
        logits_f32 = run_ort(sess_f32, enc_np)
        t_f32 += time.perf_counter() - t0

        t0 = time.perf_counter()
        logits_i8 = run_ort(sess_i8, enc_np)
        t_i8 += time.perf_counter() - t0

        p_pt = logits_pt.argmax(-1)
        p_f32 = logits_f32.argmax(-1)
        p_i8 = logits_i8.argmax(-1)
        total += len(p_pt)
        match_f32 += int((p_pt == p_f32).sum())
        match_i8 += int((p_pt == p_i8).sum())
        max_diff_f32 = max(max_diff_f32, float(np.abs(logits_pt - logits_f32).max()))
        max_diff_i8 = max(max_diff_i8, float(np.abs(logits_pt - logits_i8).max()))

    print(f"  fp32 match: {match_f32}/{total} ({100*match_f32/total:.1f}%), max_logit_diff={max_diff_f32:.5f}")
    print(f"  int8 match: {match_i8}/{total} ({100*match_i8/total:.1f}%), max_logit_diff={max_diff_i8:.5f}")
    print(f"  time: pt={t_pt*1000:.1f}ms, fp32={t_f32*1000:.1f}ms, int8={t_i8*1000:.1f}ms")


def bench_rupunct(src: Path, onnx_dir: Path) -> None:
    print("\n=== rupunct ===")
    tok = AutoTokenizer.from_pretrained(str(src), strip_accents=False, add_prefix_space=True)
    pt = AutoModelForTokenClassification.from_pretrained(str(src)).eval()
    id2 = pt.config.id2label
    sess_f32 = make_session(onnx_dir / "model.onnx")
    sess_i8 = make_session(onnx_dir / "model.int8.onnx")

    total = 0
    match_f32 = 0
    match_i8 = 0
    comma_match_f32 = 0
    comma_match_i8 = 0
    t_pt = t_f32 = t_i8 = 0.0

    for sent in RUPUNCT_SAMPLES:
        words = sent.split()
        enc_pt = tok(words, is_split_into_words=True, return_tensors="pt")
        word_ids = enc_pt.word_ids(0)
        enc_np = {k: v.numpy() for k, v in enc_pt.items()}

        t0 = time.perf_counter()
        with torch.no_grad():
            pred_pt = pt(**enc_pt).logits.argmax(-1)[0].tolist()
        t_pt += time.perf_counter() - t0

        t0 = time.perf_counter()
        pred_f32 = run_ort(sess_f32, enc_np).argmax(-1)[0].tolist()
        t_f32 += time.perf_counter() - t0

        t0 = time.perf_counter()
        pred_i8 = run_ort(sess_i8, enc_np).argmax(-1)[0].tolist()
        t_i8 += time.perf_counter() - t0

        def extract(preds: list[int], wids: list[int | None] = word_ids, n_words: int = len(words)) -> list[str]:
            seen: dict[int, str] = {}
            for i, wid in enumerate(wids):
                if wid is None or wid in seen:
                    continue
                seen[wid] = id2[preds[i]]
            return [seen.get(i, "") for i in range(n_words)]

        lab_pt, lab_f32, lab_i8 = extract(pred_pt), extract(pred_f32), extract(pred_i8)
        for a, b, c in zip(lab_pt, lab_f32, lab_i8, strict=True):
            total += 1
            if a == b:
                match_f32 += 1
            if a == c:
                match_i8 += 1
            if a.endswith("_COMMA") == b.endswith("_COMMA"):
                comma_match_f32 += 1
            if a.endswith("_COMMA") == c.endswith("_COMMA"):
                comma_match_i8 += 1

    print(f"  fp32 label match: {match_f32}/{total} ({100*match_f32/total:.1f}%), comma match: {comma_match_f32}/{total} ({100*comma_match_f32/total:.1f}%)")
    print(f"  int8 label match: {match_i8}/{total} ({100*match_i8/total:.1f}%), comma match: {comma_match_i8}/{total} ({100*comma_match_i8/total:.1f}%)")
    print(f"  time: pt={t_pt*1000:.1f}ms, fp32={t_f32*1000:.1f}ms, int8={t_i8*1000:.1f}ms")


def bench_emphasis(src: Path, onnx_dir: Path) -> None:
    print("\n=== emphasis ===")
    tok = AutoTokenizer.from_pretrained(str(src))
    pt = AutoModelForTokenClassification.from_pretrained(str(src)).eval()
    sess_f32 = make_session(onnx_dir / "model.onnx")
    sess_i8 = make_session(onnx_dir / "model.int8.onnx")

    LABELS = ["O", "B-em", "I-em"]
    THR = 0.93

    total = 0
    match_f32 = 0
    match_i8 = 0
    t_pt = t_f32 = t_i8 = 0.0

    for text in EMPHASIS_SAMPLES:
        words = text.split()
        enc_pt = tok(words, is_split_into_words=True, truncation=True, max_length=160, return_tensors="pt")
        word_ids = enc_pt.word_ids(0)
        enc_np = {k: v.numpy() for k, v in enc_pt.items()}

        t0 = time.perf_counter()
        with torch.no_grad():
            prob_pt = torch.softmax(pt(**enc_pt).logits[0], dim=-1).numpy()
        t_pt += time.perf_counter() - t0

        t0 = time.perf_counter()
        prob_f32 = softmax(run_ort(sess_f32, enc_np)[0])
        t_f32 += time.perf_counter() - t0

        t0 = time.perf_counter()
        prob_i8 = softmax(run_ort(sess_i8, enc_np)[0])
        t_i8 += time.perf_counter() - t0

        def extract(probs: np.ndarray, wids: list[int | None] = word_ids, n_words: int = len(words)) -> list[str]:
            out = ["O"] * n_words
            seen: set[int] = set()
            for idx, wid in enumerate(wids):
                if wid is None or wid in seen:
                    continue
                seen.add(wid)
                lab = int(probs[idx].argmax())
                score = float(probs[idx][lab])
                name = LABELS[lab]
                if name != "O" and score < THR:
                    name = "O"
                out[wid] = name
            return out

        l_pt, l_f32, l_i8 = extract(prob_pt), extract(prob_f32), extract(prob_i8)
        for a, b, c in zip(l_pt, l_f32, l_i8, strict=True):
            total += 1
            if a == b:
                match_f32 += 1
            if a == c:
                match_i8 += 1

    print(f"  fp32 match: {match_f32}/{total} ({100*match_f32/total:.1f}%)")
    print(f"  int8 match: {match_i8}/{total} ({100*match_i8/total:.1f}%)")
    print(f"  time: pt={t_pt*1000:.1f}ms, fp32={t_f32*1000:.1f}ms, int8={t_i8*1000:.1f}ms")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--onnx-dir", type=Path, default=None)
    args = parser.parse_args()

    def odir(name: str, fallback: str) -> Path:
        return (args.onnx_dir / name) if args.onnx_dir else (ROOT / fallback)

    bench_mdlabel(ROOT / "models/lines/rubert-tiny2", odir("mdlabel", "models/lines/rubert-tiny2"))
    bench_rupunct(ROOT / "models/punct/rupunct-big", odir("rupunct", "models/punct/rupunct-big"))
    bench_emphasis(ROOT / "models/emphasis/rubert-base", odir("emphasis", "models/emphasis/rubert-base"))


if __name__ == "__main__":
    main()
