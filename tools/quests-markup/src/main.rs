//! Lightweight ONNX Runtime worker for mdlabel, rupunct, and emphasis.
//! Contract: prints {"ready":true}\n on startup, then one JSON object per line in/out.

use std::collections::{HashMap, HashSet};
use std::env;
use std::io::{self, BufRead, Write};
use std::path::{Path, PathBuf};
use std::sync::LazyLock;

use ort::session::builder::GraphOptimizationLevel;
use ort::session::Session;
use ort::value::Tensor;
use regex::Regex;
use serde::{Deserialize, Serialize};
use tokenizers::{PaddingParams, PaddingStrategy, Tokenizer, TruncationParams};

const MDLABEL_LABELS: &[&str] = &["plain", "h1", "h2", "h3", "ul", "ol"];
const EMPHASIS_LABELS: &[&str] = &["O", "B-em", "I-em"];
const EMPHASIS_THR: f32 = 0.93;
const EMPHASIS_MAX_LEN: usize = 160;
const EMPHASIS_WINDOW: usize = 80;
const MDLABEL_MAX_LEN: usize = 96;

#[derive(Deserialize)]
struct ModelConfig {
    #[serde(default)]
    id2label: HashMap<String, String>,
}

fn load_model_path(dir: &Path) -> Result<PathBuf, String> {
    let int8 = dir.join("model.int8.onnx");
    if int8.is_file() {
        return Ok(int8);
    }
    let fp32 = dir.join("model.onnx");
    if fp32.is_file() {
        return Ok(fp32);
    }
    Err(format!("no model.int8.onnx or model.onnx in {}", dir.display()))
}

fn load_config(dir: &Path) -> Result<ModelConfig, String> {
    let raw = std::fs::read_to_string(dir.join("config.json"))
        .map_err(|e| format!("read config.json: {e}"))?;
    serde_json::from_str(&raw).map_err(|e| format!("parse config.json: {e}"))
}

fn load_session(model_path: &Path) -> Result<Session, String> {
    let env = ort::init()
        .with_name("quests-markup")
        .build()
        .map_err(|e| format!("ort env: {e}"))?;
    Session::builder(&env)
        .map_err(|e| format!("session builder: {e}"))?
        .with_optimization_level(GraphOptimizationLevel::Level3)
        .map_err(|e| format!("opt level: {e}"))?
        .with_intra_threads(4)
        .map_err(|e| format!("intra threads: {e}"))?
        .commit_from_file(model_path)
        .map_err(|e| format!("load model {}: {e}", model_path.display()))
}

fn load_tokenizer(dir: &Path) -> Result<Tokenizer, String> {
    let path = dir.join("tokenizer.json");
    Tokenizer::from_file(&path).map_err(|e| format!("load tokenizer {}: {e}", path.display()))
}

fn has_input(session: &Session, name: &str) -> bool {
    session.inputs().iter().any(|i| i.name() == name)
}

fn argmax(slice: &[f32]) -> (usize, f32) {
    let mut best_i = 0usize;
    let mut best_v = f32::NEG_INFINITY;
    for (i, &v) in slice.iter().enumerate() {
        if v > best_v {
            best_v = v;
            best_i = i;
        }
    }
    (best_i, best_v)
}

fn softmax_argmax(slice: &[f32]) -> (usize, f32) {
    if slice.is_empty() {
        return (0, 0.0);
    }
    let max_v = slice.iter().copied().fold(f32::NEG_INFINITY, f32::max);
    let mut sum = 0.0f32;
    let mut best_i = 0usize;
    let mut best_e = 0.0f32;
    for (i, &v) in slice.iter().enumerate() {
        let e = (v - max_v).exp();
        sum += e;
        if e > best_e {
            best_e = e;
            best_i = i;
        }
    }
    (best_i, best_e / sum)
}

fn run_single(
    session: &mut Session,
    ids: Vec<i64>,
    mask: Vec<i64>,
    type_ids: Vec<i64>,
) -> Result<(Vec<usize>, Vec<f32>), String> {
    let seq = ids.len();
    let needs_type_ids = has_input(session, "token_type_ids");
    let t_ids = Tensor::from_array(([1, seq], ids)).map_err(|e| format!("input_ids: {e}"))?;
    let t_mask = Tensor::from_array(([1, seq], mask)).map_err(|e| format!("attention_mask: {e}"))?;
    let outputs = if needs_type_ids {
        let t_type =
            Tensor::from_array(([1, seq], type_ids)).map_err(|e| format!("token_type_ids: {e}"))?;
        session
            .run(ort::inputs![
                "input_ids" => t_ids,
                "attention_mask" => t_mask,
                "token_type_ids" => t_type,
            ])
            .map_err(|e| format!("run: {e}"))?
    } else {
        session
            .run(ort::inputs![
                "input_ids" => t_ids,
                "attention_mask" => t_mask,
            ])
            .map_err(|e| format!("run: {e}"))?
    };
    let (shape, data) = outputs["logits"]
        .try_extract_tensor::<f32>()
        .map_err(|e| format!("logits: {e}"))?;
    let dims: Vec<usize> = shape.iter().map(|&d| d as usize).collect();
    Ok((dims, data.to_vec()))
}

fn run_batch(
    session: &mut Session,
    batch: usize,
    seq: usize,
    ids: Vec<i64>,
    mask: Vec<i64>,
    type_ids: Vec<i64>,
) -> Result<(Vec<usize>, Vec<f32>), String> {
    let needs_type_ids = has_input(session, "token_type_ids");
    let t_ids = Tensor::from_array(([batch, seq], ids)).map_err(|e| format!("input_ids: {e}"))?;
    let t_mask =
        Tensor::from_array(([batch, seq], mask)).map_err(|e| format!("attention_mask: {e}"))?;
    let outputs = if needs_type_ids {
        let t_type = Tensor::from_array(([batch, seq], type_ids))
            .map_err(|e| format!("token_type_ids: {e}"))?;
        session
            .run(ort::inputs![
                "input_ids" => t_ids,
                "attention_mask" => t_mask,
                "token_type_ids" => t_type,
            ])
            .map_err(|e| format!("run: {e}"))?
    } else {
        session
            .run(ort::inputs![
                "input_ids" => t_ids,
                "attention_mask" => t_mask,
            ])
            .map_err(|e| format!("run: {e}"))?
    };
    let (shape, data) = outputs["logits"]
        .try_extract_tensor::<f32>()
        .map_err(|e| format!("logits: {e}"))?;
    let dims: Vec<usize> = shape.iter().map(|&d| d as usize).collect();
    Ok((dims, data.to_vec()))
}

// --- mdlabel ---

static RE_HEAD: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"^(#{1,6})[ \t]+(.*\S)\s*$").unwrap());
static RE_HEAD_TIGHT: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"^(#{1,6})(\S.*\S)\s*$").unwrap());
static RE_UL: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(r"^[ \t]{0,3}[-*+][ \t]+\[(?: |x|X)\][ \t]+(.*\S)\s*$|^[ \t]{0,3}[-*+][ \t]+(.*\S)\s*$")
        .unwrap()
});
static RE_OL: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"^[ \t]{0,3}\d{1,3}[.)][ \t]+(.*\S)\s*$").unwrap());
static RE_FENCE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^[ \t]{0,3}(`{3,}|~{3,})").unwrap());
static RE_TABLE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^[ \t]*\|").unwrap());
static RE_IMG: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"!\[[^\]]*\]\([^)\s]+\)").unwrap());
static RE_LINK: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"\[([^\]]*)\]\([^)\s]+\)").unwrap());
static RE_TICK: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"`([^`]*)`").unwrap());
static RE_EMPH: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(\*\*|__|~~)").unwrap());
static RE_WS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\s+").unwrap());

fn is_rule(line: &str) -> bool {
    let bytes = line.as_bytes();
    let mut i = 0;
    while i < bytes.len() && i < 3 && (bytes[i] == b' ' || bytes[i] == b'\t') {
        i += 1;
    }
    if i >= bytes.len() {
        return false;
    }
    let ch = bytes[i];
    if ch != b'-' && ch != b'*' && ch != b'_' {
        return false;
    }
    let mut count = 0;
    while i < bytes.len() && bytes[i] == ch {
        count += 1;
        i += 1;
    }
    if count < 3 {
        return false;
    }
    line[i..].chars().all(|c| c.is_whitespace())
}

fn strip_inline(text: &str) -> String {
    let t = RE_IMG.replace_all(text, " ");
    let t = RE_LINK.replace_all(&t, "$1");
    let t = RE_TICK.replace_all(&t, "$1");
    let t = RE_EMPH.replace_all(&t, "");
    let t = t.replace(['*', '_'], "");
    RE_WS.replace_all(&t, " ").trim().to_string()
}

fn body_of(line: &str) -> String {
    if let Some(c) = RE_HEAD.captures(line).or_else(|| RE_HEAD_TIGHT.captures(line)) {
        return strip_inline(&c[2]);
    }
    if let Some(c) = RE_OL.captures(line) {
        return strip_inline(&c[1]);
    }
    if let Some(c) = RE_UL.captures(line) {
        let body = c.get(1).or_else(|| c.get(2)).map(|m| m.as_str()).unwrap_or("");
        return strip_inline(body);
    }
    strip_inline(line)
}

#[derive(Serialize)]
struct MdLine {
    text: String,
    label: String,
}

#[derive(Deserialize)]
struct MdReq {
    #[serde(default)]
    text: String,
}

#[derive(Serialize)]
struct MdResp {
    lines: Vec<MdLine>,
}

fn prepare_mdlabel(src: &str) -> (Vec<MdLine>, Vec<(usize, String)>) {
    let mut rows = Vec::new();
    let mut ask = Vec::new();
    let mut fenced = false;
    for raw in src.split('\n') {
        let line = raw.trim_end_matches(|c: char| c.is_whitespace() || c == '\r');
        if RE_FENCE.is_match(line) {
            fenced = !fenced;
            rows.push(MdLine {
                text: line.to_string(),
                label: "keep".to_string(),
            });
            continue;
        }
        if fenced || RE_TABLE.is_match(line) || is_rule(line) {
            rows.push(MdLine {
                text: line.to_string(),
                label: "keep".to_string(),
            });
            continue;
        }
        let text = body_of(line);
        if text.chars().count() < 2 {
            rows.push(MdLine {
                text: line.to_string(),
                label: "keep".to_string(),
            });
            continue;
        }
        let idx = rows.len();
        ask.push((idx, text.clone()));
        rows.push(MdLine {
            text,
            label: String::new(),
        });
    }
    // Python str.splitlines() drops a single trailing empty line.
    if src.ends_with('\n') {
        if let Some(last) = rows.last() {
            if last.text.is_empty() && last.label == "keep" {
                rows.pop();
            }
        }
    }
    (rows, ask)
}

fn serve_mdlabel(dir: &Path) -> Result<(), String> {
    let cfg = load_config(dir)?;
    let names: Vec<String> = (0..MDLABEL_LABELS.len())
        .map(|i| {
            cfg.id2label
                .get(&i.to_string())
                .cloned()
                .unwrap_or_else(|| MDLABEL_LABELS[i].to_string())
        })
        .collect();
    let mut tok = load_tokenizer(dir)?;
    tok.with_truncation(Some(TruncationParams {
        max_length: MDLABEL_MAX_LEN,
        ..Default::default()
    }))
    .map_err(|e| format!("truncation: {e}"))?;
    tok.with_padding(Some(PaddingParams {
        strategy: PaddingStrategy::BatchLongest,
        ..Default::default()
    }));
    let mut session = load_session(&load_model_path(dir)?)?;

    emit_ready()?;
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut out = io::BufWriter::new(stdout.lock());
    for line in stdin.lock().lines() {
        let line = match line {
            Ok(l) => l,
            Err(_) => break,
        };
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let lines = (|| -> Result<Vec<MdLine>, String> {
            let req: MdReq = serde_json::from_str(trimmed).map_err(|e| e.to_string())?;
            let (mut rows, ask) = prepare_mdlabel(&req.text);
            if !ask.is_empty() {
                let texts: Vec<&str> = ask.iter().map(|(_, t)| t.as_str()).collect();
                let encs = tok
                    .encode_batch(texts, true)
                    .map_err(|e| format!("encode: {e}"))?;
                let batch = encs.len();
                let seq = encs[0].len();
                let mut ids = Vec::with_capacity(batch * seq);
                let mut mask = Vec::with_capacity(batch * seq);
                let mut type_ids = Vec::with_capacity(batch * seq);
                for enc in &encs {
                    ids.extend(enc.get_ids().iter().map(|&v| v as i64));
                    mask.extend(enc.get_attention_mask().iter().map(|&v| v as i64));
                    type_ids.extend(enc.get_type_ids().iter().map(|&v| v as i64));
                }
                let (dims, data) = run_batch(&mut session, batch, seq, ids, mask, type_ids)?;
                let num_labels = dims[dims.len() - 1];
                for (b, (idx, _)) in ask.iter().enumerate() {
                    let row_logits = &data[b * num_labels..(b + 1) * num_labels];
                    let (lab, _) = argmax(row_logits);
                    rows[*idx].label = names
                        .get(lab)
                        .cloned()
                        .unwrap_or_else(|| "plain".to_string());
                }
            }
            Ok(rows)
        })()
        .unwrap_or_default();

        let json = serde_json::to_string(&MdResp { lines }).unwrap_or_else(|_| "{\"lines\":[]}".into());
        writeln!(out, "{json}").map_err(|e| e.to_string())?;
        out.flush().map_err(|e| e.to_string())?;
    }
    Ok(())
}

// --- rupunct ---

#[derive(Deserialize)]
struct PunctReq {
    #[serde(default)]
    words: Vec<String>,
}

#[derive(Serialize)]
struct PunctResp {
    comma: Vec<bool>,
}

fn serve_rupunct(dir: &Path) -> Result<(), String> {
    let cfg = load_config(dir)?;
    let max_id = cfg
        .id2label
        .keys()
        .filter_map(|k| k.parse::<usize>().ok())
        .max()
        .unwrap_or(0);
    let mut id2 = vec![String::new(); max_id + 1];
    for (k, v) in cfg.id2label {
        if let Ok(i) = k.parse::<usize>() {
            id2[i] = v;
        }
    }
    let tok = load_tokenizer(dir)?;
    let mut session = load_session(&load_model_path(dir)?)?;

    emit_ready()?;
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut out = io::BufWriter::new(stdout.lock());
    for line in stdin.lock().lines() {
        let line = match line {
            Ok(l) => l,
            Err(_) => break,
        };
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let comma = (|| -> Result<Vec<bool>, String> {
            let req: PunctReq = serde_json::from_str(trimmed).map_err(|e| e.to_string())?;
            if req.words.is_empty() {
                return Ok(Vec::new());
            }
            let word_refs: Vec<&str> = req.words.iter().map(|s| s.as_str()).collect();
            let enc = tok
                .encode(word_refs.as_slice(), true)
                .map_err(|e| format!("encode: {e}"))?;
            let ids: Vec<i64> = enc.get_ids().iter().map(|&v| v as i64).collect();
            let mask: Vec<i64> = enc.get_attention_mask().iter().map(|&v| v as i64).collect();
            let type_ids: Vec<i64> = enc.get_type_ids().iter().map(|&v| v as i64).collect();
            let (dims, data) = run_single(&mut session, ids, mask, type_ids)?;
            let seq = dims[1];
            let num_labels = dims[2];
            let word_ids = enc.get_word_ids();
            let mut seen: HashMap<u32, &str> = HashMap::new();
            for (i, wid_opt) in word_ids.iter().enumerate().take(seq) {
                let Some(wid) = wid_opt else { continue };
                if seen.contains_key(wid) {
                    continue;
                }
                let row = &data[i * num_labels..(i + 1) * num_labels];
                let (lab, _) = argmax(row);
                let name = id2.get(lab).map(|s| s.as_str()).unwrap_or("");
                seen.insert(*wid, name);
            }
            Ok((0..req.words.len())
                .map(|i| seen.get(&(i as u32)).is_some_and(|s| s.ends_with("_COMMA")))
                .collect())
        })()
        .unwrap_or_default();

        let json = serde_json::to_string(&PunctResp { comma }).unwrap_or_else(|_| "{\"comma\":[]}".into());
        writeln!(out, "{json}").map_err(|e| e.to_string())?;
        out.flush().map_err(|e| e.to_string())?;
    }
    Ok(())
}

// --- emphasis ---

static RE_TICK_SPAN: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"`[^`]*`").unwrap());
static RE_WORD: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\S+").unwrap());

#[derive(Deserialize)]
struct EmReq {
    #[serde(default)]
    text: String,
}

#[derive(Serialize)]
struct EmResp {
    text: String,
    spans: usize,
}

fn word_spans(line: &str) -> Vec<(usize, usize)> {
    let held: Vec<(usize, usize)> = RE_TICK_SPAN.find_iter(line).map(|m| (m.start(), m.end())).collect();
    let mut found = Vec::new();
    for m in RE_WORD.find_iter(line) {
        if held.iter().any(|&(a, b)| m.start() < b && a < m.end()) {
            continue;
        }
        found.push((m.start(), m.end()));
    }
    found
}

fn prose_and_words(src: &str) -> (String, Vec<(usize, usize)>) {
    let mut out = String::with_capacity(src.len());
    let mut spans = Vec::new();
    let mut fenced = false;
    for raw in src.split_inclusive('\n') {
        let (body, nl) = if let Some(b) = raw.strip_suffix('\n') {
            (b, "\n")
        } else {
            (raw, "")
        };
        if RE_FENCE.is_match(body) {
            fenced = !fenced;
            out.push_str(body);
            out.push_str(nl);
            continue;
        }
        if fenced {
            out.push_str(body);
            out.push_str(nl);
            continue;
        }
        let mut stripped = String::with_capacity(body.len());
        let mut i = 0;
        while i < body.len() {
            let rest = &body[i..];
            if rest.starts_with("**") {
                if let Some(j) = rest[2..].find("**") {
                    stripped.push_str(&rest[2..2 + j]);
                    i += 2 + j + 2;
                    continue;
                }
            }
            if rest.starts_with('`') {
                if let Some(j) = rest[1..].find('`') {
                    stripped.push_str(&rest[..1 + j + 1]);
                    i += 1 + j + 1;
                    continue;
                }
            }
            let ch = rest.chars().next().unwrap();
            stripped.push(ch);
            i += ch.len_utf8();
        }
        let base = out.len();
        out.push_str(&stripped);
        out.push_str(nl);
        for (a, b) in word_spans(&stripped) {
            spans.push((base + a, base + b));
        }
    }
    (out, spans)
}

fn wrap_emphasis(plain: &str, spans: &[(usize, usize)], labels: &[&str]) -> (String, usize) {
    let mut groups: Vec<(usize, usize)> = Vec::new();
    for (&(a, b), &lab) in spans.iter().zip(labels.iter()) {
        if lab == "O" {
            continue;
        }
        if let Some(last) = groups.last_mut() {
            if plain[last.1..a].trim().is_empty() {
                last.1 = b;
                continue;
            }
        }
        groups.push((a, b));
    }
    let mut out = plain.to_string();
    for &(a, b) in groups.iter().rev() {
        out.insert_str(b, "**");
        out.insert_str(a, "**");
    }
    (out, groups.len())
}

fn serve_emphasis(dir: &Path) -> Result<(), String> {
    let mut tok = load_tokenizer(dir)?;
    tok.with_truncation(Some(TruncationParams {
        max_length: EMPHASIS_MAX_LEN,
        ..Default::default()
    }))
    .map_err(|e| format!("truncation: {e}"))?;
    let mut session = load_session(&load_model_path(dir)?)?;

    emit_ready()?;
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut out = io::BufWriter::new(stdout.lock());
    for line in stdin.lock().lines() {
        let line = match line {
            Ok(l) => l,
            Err(_) => break,
        };
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let resp = (|| -> Result<EmResp, String> {
            let req: EmReq = serde_json::from_str(trimmed).map_err(|e| e.to_string())?;
            let (plain, spans) = prose_and_words(&req.text);
            if spans.is_empty() {
                return Ok(EmResp { text: plain, spans: 0 });
            }
            let words: Vec<&str> = spans.iter().map(|&(a, b)| &plain[a..b]).collect();
            let mut labels = vec!["O"; words.len()];
            for start in (0..words.len()).step_by(EMPHASIS_WINDOW) {
                let end = (start + EMPHASIS_WINDOW).min(words.len());
                let chunk = &words[start..end];
                let enc = tok.encode(chunk, true).map_err(|e| format!("encode: {e}"))?;
                let ids: Vec<i64> = enc.get_ids().iter().map(|&v| v as i64).collect();
                let mask: Vec<i64> = enc.get_attention_mask().iter().map(|&v| v as i64).collect();
                let type_ids: Vec<i64> = enc.get_type_ids().iter().map(|&v| v as i64).collect();
                let (dims, data) = run_single(&mut session, ids, mask, type_ids)?;
                let seq = dims[1];
                let num_labels = dims[2];
                let word_ids = enc.get_word_ids();
                let mut seen = HashSet::new();
                for (i, wid_opt) in word_ids.iter().enumerate().take(seq) {
                    let Some(wid) = wid_opt else { continue };
                    if !seen.insert(*wid) {
                        continue;
                    }
                    let row = &data[i * num_labels..(i + 1) * num_labels];
                    let (lab, score) = softmax_argmax(row);
                    let mut name = EMPHASIS_LABELS.get(lab).copied().unwrap_or("O");
                    if name != "O" && score < EMPHASIS_THR {
                        name = "O";
                    }
                    if start + (*wid as usize) < labels.len() {
                        labels[start + (*wid as usize)] = name;
                    }
                }
            }
            let (text, n) = wrap_emphasis(&plain, &spans, &labels);
            Ok(EmResp { text, spans: n })
        })()
        .unwrap_or(EmResp {
            text: String::new(),
            spans: 0,
        });

        let json = serde_json::to_string(&resp).unwrap_or_else(|_| "{\"text\":\"\",\"spans\":0}".into());
        writeln!(out, "{json}").map_err(|e| e.to_string())?;
        out.flush().map_err(|e| e.to_string())?;
    }
    Ok(())
}

fn emit_ready() -> Result<(), String> {
    let mut stdout = io::stdout().lock();
    writeln!(stdout, "{{\"ready\":true}}").map_err(|e| e.to_string())?;
    stdout.flush().map_err(|e| e.to_string())
}

fn parse_args() -> Result<(String, PathBuf), String> {
    let mut args = env::args().skip(1);
    let kind = args
        .next()
        .ok_or_else(|| "usage: quests-markup <mdlabel|rupunct|emphasis> [--model-dir DIR]".to_string())?;
    let mut model_dir: Option<PathBuf> = None;
    while let Some(arg) = args.next() {
        if arg == "--model-dir" {
            let p = args.next().ok_or_else(|| "missing value for --model-dir".to_string())?;
            model_dir = Some(PathBuf::from(p));
        } else {
            return Err(format!("unknown argument: {arg}"));
        }
    }
    let dir = match model_dir {
        Some(d) => d,
        None => {
            let env_key = match kind.as_str() {
                "mdlabel" => "QUESTS_MDLABEL_DIR",
                "rupunct" => "QUESTS_RUPUNCT_DIR",
                "emphasis" => "QUESTS_EMPHASIS_DIR",
                other => return Err(format!("unknown worker kind: {other}")),
            };
            let v = env::var(env_key).unwrap_or_default();
            if v.trim().is_empty() {
                return Err(format!("set {env_key} or pass --model-dir"));
            }
            PathBuf::from(v)
        }
    };
    Ok((kind, dir))
}

fn main() {
    let res = (|| -> Result<(), String> {
        let (kind, dir) = parse_args()?;
        match kind.as_str() {
            "mdlabel" => serve_mdlabel(&dir),
            "rupunct" => serve_rupunct(&dir),
            "emphasis" => serve_emphasis(&dir),
            other => Err(format!("unknown worker kind: {other}")),
        }
    })();
    if let Err(err) = res {
        eprintln!("quests-markup: {err}");
        std::process::exit(1);
    }
}
