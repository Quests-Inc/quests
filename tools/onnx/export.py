"""Export mdlabel, rupunct, and emphasis transformers models to ONNX (fp32 + dynamic int8)."""

from __future__ import annotations

import argparse
import shutil
import time
from pathlib import Path

import torch
from onnxruntime.quantization import QuantType, quantize_dynamic
from transformers import (
    AutoModelForSequenceClassification,
    AutoModelForTokenClassification,
    AutoTokenizer,
)

ROOT = Path(__file__).resolve().parents[2]

SPECS: dict[str, tuple[str, str]] = {
    "mdlabel": ("seq", "models/lines/rubert-tiny2"),
    "rupunct": ("tok", "models/punct/rupunct-big"),
    "emphasis": ("tok", "models/emphasis/rubert-base"),
}


def export_one(name: str, src: Path, dst: Path) -> None:
    task, _ = SPECS[name]
    dst.mkdir(parents=True, exist_ok=True)
    print(f"\n=== Exporting {name} ({task}) from {src} -> {dst} ===")

    tok_kwargs = {"strip_accents": False, "add_prefix_space": True} if name == "rupunct" else {}
    tok = AutoTokenizer.from_pretrained(str(src), **tok_kwargs)
    cls = AutoModelForSequenceClassification if task == "seq" else AutoModelForTokenClassification
    model = cls.from_pretrained(str(src))
    model.eval()

    sample_text = "Это тестовый текст для экспорта модели в формат ONNX."
    enc = tok(sample_text, return_tensors="pt")
    input_names = [k for k in ("input_ids", "attention_mask", "token_type_ids") if k in enc]
    args = tuple(enc[k] for k in input_names)

    dynamic_axes = {k: {0: "batch", 1: "seq"} for k in input_names}
    dynamic_axes["logits"] = {0: "batch"} if task == "seq" else {0: "batch", 1: "seq"}

    fp32_path = dst / "model.onnx"
    int8_path = dst / "model.int8.onnx"

    t0 = time.perf_counter()
    with torch.no_grad():
        torch.onnx.export(
            model,
            args,
            str(fp32_path),
            input_names=input_names,
            output_names=["logits"],
            dynamic_axes=dynamic_axes,
            opset_version=17,
            do_constant_folding=True,
            dynamo=False,
        )
    t_exp = time.perf_counter() - t0
    fp32_mb = fp32_path.stat().st_size / (1024 * 1024)
    print(f"  fp32: {fp32_mb:.1f} MB ({t_exp:.1f}s)")

    t0 = time.perf_counter()
    quantize_dynamic(
        model_input=str(fp32_path),
        model_output=str(int8_path),
        weight_type=QuantType.QInt8,
    )
    t_q = time.perf_counter() - t0
    int8_mb = int8_path.stat().st_size / (1024 * 1024)
    print(f"  int8: {int8_mb:.1f} MB ({t_q:.1f}s)")

    # Keep config.json and tokenizer files next to the exported model so modelbox works unchanged.
    for fname in ("config.json", "tokenizer.json", "tokenizer_config.json", "special_tokens_map.json"):
        src_file = src / fname
        if src_file.is_file():
            shutil.copy2(src_file, dst / fname)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("models", nargs="*", choices=[*SPECS.keys()])
    parser.add_argument("--out-dir", type=Path, default=None, help="Output root (defaults to overwriting in-place)")
    args = parser.parse_args()

    for name in args.models or list(SPECS.keys()):
        _, rel = SPECS[name]
        src = ROOT / rel
        if not (src / "config.json").is_file():
            raise FileNotFoundError(f"Missing model directory: {src}")
        dst = (args.out_dir / name) if args.out_dir else src
        export_one(name, src, dst)


if __name__ == "__main__":
    main()
