# `pkg/beats` — Offline Paragraph Beat Summarizer

`pkg/beats` condenses a single prose paragraph into concise narrative **beats** (`Beats []string`) and a **one-sentence summary** (`OneLiner string`) completely offline with `CGO_ENABLED=0`.

It reuses precomputed `pkg/nlp` POS tags, `pkg/lint/forensic` dialogue spans, and `pkg/linker` Story Bible mentions via `BuildParagraphInput(...)` rather than re-running NLP tagging, and supports two interchangeable backends behind `beats.Summarizer`:

1. **`HeuristicSummarizer` (`source: "heuristic"`, default):** Zero external model files. Performs shallow dependency analysis (`root`, `nsubj`, `obj`, `pred`, `aux`, `neg`, `prt`, `prep`, `pobj`, `amod`, `advmod`, `discourse`, `parataxis`), scores candidate clauses by proper-noun/Bible-entity density, finite root verbs, SVO completeness, and paragraph position, strips decorative modifiers, epistemic hedging wrappers, and redundant generic dialogue tags, and selects the top-scoring clause for `OneLiner`.
2. **`ONNXSummarizer` (`source: "onnx-encoder"`, optional drop-in):** Loads a small quantized INT8 encoder-only token/span classifier (MiniLM, DistilBERT, or DeBERTa-small) through `github.com/ebitengine/purego` dynamic loading of `libonnxruntime` (`libonnxruntime.so` / `libonnxruntime.dylib` / `onnxruntime.dll`) with zero CGO. Runs a **single non-autoregressive forward pass** and routes the model's selected high-salience clauses through the exact same deterministic Go beat cleaner to guarantee zero hallucinated names or broken syntax.

When `ModelPath` is unset, missing, or `libonnxruntime` is not installed on the host, `beats.NewSummarizer(cfg)` falls back cleanly to `HeuristicSummarizer`.

---

## ONNX Model Input / Output Schema

`ONNXSummarizer` inspects the graph's declared input names at session load via `SessionGetInputCount` / `SessionGetInputName` and supplies only the inputs the graph declares:

| Tensor Name | Required | Shape | Dtype | Description |
| :--- | :--- | :--- | :--- | :--- |
| `input_ids` | Yes | `[1, seq_len]` | `int64` | Subword IDs from `tokenizer.json` or `vocab.txt` (WordPiece / Unigram / BPE) |
| `attention_mask` | Recommended | `[1, seq_len]` | `int64` | `1` for every active subword token |
| `token_type_ids` | Optional | `[1, seq_len]` | `int64` | All zeros (`0`) for single-paragraph BERT / MiniLM graphs; omitted for DistilBERT / RoBERTa |
| `pos_ids` | Optional | `[1, seq_len]` | `int64` | Subword-aligned Penn Treebank POS IDs (table below) |
| `entity_ids` | Optional | `[1, seq_len]` | `int64` | Subword-aligned Story Bible / NER / proper-noun / dialogue IDs (table below) |
| `dep_ids` | Optional | `[1, seq_len]` | `int64` | Subword-aligned shallow dependency role IDs (table below) |

### Expected Output Tensor (Single Output)

- **`[1, seq_len]` (`float32`):** Single salience logit per token (converted via `sigmoid`).
- **`[1, seq_len, 2]` (`float32`):** Binary token-classification logits (`[not_salient, salient]`, converted via `softmax` class `1`), matching HuggingFace `AutoModelForTokenClassification(num_labels=2)` directly.

### Inline Annotation Mode (Off-the-Shelf Models)

If your `.onnx` graph only accepts standard `(input_ids, attention_mask[, token_type_ids])` inputs and you trained with inline markers, set `Config.InlineAnnotations = true`. `ONNXSummarizer` prefixes Story Bible spans with `[ENT:CHARACTER]`, `[ENT:LOCATION]`, `[ENT:FACTION]`, `[ENT:OBJECT]`, `[ENT:EVENT]`, or `[ENT:PROPN]` while mapping real word subword offsets back to original byte spans.

### Fixed Feature Vocabulary Tables

#### `pos_ids` (0..28)

| ID | Tag | ID | Tag | ID | Tag |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `0` | `PAD/SPECIAL` | `10` | `VB` | `20` | `IN` |
| `1` | `NN` | `11` | `VBG` | `21` | `TO` |
| `2` | `NNS` | `12` | `VBN` | `22` | `RP` |
| `3` | `NNP` | `13` | `MD` | `23` | `DT` |
| `4` | `NNPS` | `14` | `JJ` | `24` | `CC` |
| `5` | `PRP` | `15` | `JJR` | `25` | `CD` |
| `6` | `PRP$` | `16` | `JJS` | `26` | `EX` |
| `7` | `VBD` | `17` | `RB` | `27` | `PUNCT` |
| `8` | `VBP` | `18` | `RBR` | `28` | `OTHER` |
| `9` | `VBZ` | `19` | `RBS` | | |

#### `entity_ids` (0..7)

| ID | Meaning |
| :--- | :--- |
| `0` | None |
| `1` | `character` / `PERSON` |
| `2` | `location` / `LOC` / `GPE` |
| `3` | `faction` / `ORG` |
| `4` | `object` |
| `5` | `event` |
| `6` | Other proper noun (`PROPN` / `NNP` / `NNPS`) |
| `7` | Quoted dialogue span |

#### `dep_ids` (0..14)

`0=none`, `1=root`, `2=nsubj`, `3=obj`, `4=pred`, `5=aux`, `6=neg`, `7=prt`, `8=prep`, `9=pobj`, `10=amod`, `11=advmod`, `12=discourse`, `13=parataxis`, `14=punct`.

---

## Exporting & Quantizing a Small Encoder to INT8 ONNX

Install the export tooling in a Python virtual environment:

```bash
pip install "optimum[onnxruntime]" transformers onnxruntime
```

Export a fine-tuned binary token-salience encoder (e.g., MiniLM, DistilBERT, or DeBERTa-small) to ONNX and dynamically quantize linear weights to INT8 (`~20–35 MB` on disk, single-digit millisecond CPU latency per paragraph):

```bash
# 1. Export encoder-only token classifier + tokenizer.json
optimum-cli export onnx \
  --model ./my-finetuned-minilm-beats \
  --task token-classification \
  --opset 14 \
  ./beats-onnx-fp32/

# 2. Quantize MatMul/Gemm weights to INT8 (dynamic quantization)
python3 - <<'PY'
from onnxruntime.quantization import QuantType, quantize_dynamic

quantize_dynamic(
    model_input="./beats-onnx-fp32/model.onnx",
    model_output="./beats-onnx-fp32/model_int8.onnx",
    weight_type=QuantType.QInt8,
)
PY
```

Keep `tokenizer.json` (or `vocab.txt`) in the same directory as `model_int8.onnx`.

---

## Configuring & Running in `novel`

```bash
# Persist per-project (.novel.json) or global (~/.config/novel/config.json with --global)
novel config set --beats-model /path/to/beats-onnx-fp32/model_int8.onnx

# Or pass per invocation / via environment variable NOVEL_BEATS_MODEL
novel scene beats 1 --one-liner --beats-model /path/to/model_int8.onnx
novel scene beats 1 --para 0 --json
novel studio reference --filter beats --beats-model /path/to/model_int8.onnx
```

If `libonnxruntime` is installed in a non-standard location, set `NOVEL_BEATS_ORT_LIB=/path/to/libonnxruntime.so` (or `--ort-lib` / `novel config set --beats-ort-lib`).
