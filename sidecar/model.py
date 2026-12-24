"""The model that judges whether a text tries to give an AI instructions."""

import json
from dataclasses import dataclass
from pathlib import Path

import numpy as np
import onnxruntime
from tokenizers import Tokenizer

NAME = "Horizon-Labs/prompt-injection-guard-small"
REVISION = "e06f9626dc214338093993e1ac7a6bc687b1a555"
FOLDER = Path(__file__).parent / "models" / REVISION
SHA256 = {
    "config.json": "d6264037c9aa4b3d821c1c9a0329572033adbdb622788ecca91c3636066d9622",
    "tokenizer.json": "d7b0f29200689f4cfd05500ca27aefde6b640efed487b8d9f8f7005beeac61b1",
    "onnx/model_quantized.onnx": "5e4511b71f5010358ea714c3dd829187f3c11f3dbbf7f59bf5746b74ed804ef7",
}

WINDOW_TOKENS = 512
OVERLAP_TOKENS = 128
# About 100 KB of English, read in some 10 seconds on a laptop.
MAX_WINDOWS = 64


class TextTooLong(Exception):
    pass


@dataclass(frozen=True)
class Opinion:
    """The most suspicious window: its score from 0 to 1 and its place in bytes."""

    score: float
    start: int
    end: int


class Model:
    def __init__(self, folder: Path = FOLDER):
        config = json.loads((folder / "config.json").read_text(encoding="utf-8"))
        self._injection = config["label2id"]["INJECTION"]
        self._tokenizer = Tokenizer.from_file(str(folder / "tokenizer.json"))
        self._tokenizer.no_truncation()
        self._tokenizer.no_padding()
        self._first, self._last = self._tokenizer.encode("").ids
        self._session = onnxruntime.InferenceSession(
            str(folder / "onnx/model_quantized.onnx"), providers=["CPUExecutionProvider"]
        )

    def judge(self, text: str) -> Opinion:
        tokens = self._tokenizer.encode(text, add_special_tokens=False)
        if not tokens.ids:
            return Opinion(0.0, 0, 0)
        windows = split(len(tokens.ids), WINDOW_TOKENS - 2, OVERLAP_TOKENS)
        if len(windows) > MAX_WINDOWS:
            raise TextTooLong(f"{len(windows)} windows, at most {MAX_WINDOWS} are read")

        # One window at a time: the numbers of a quantized model depend on what
        # else is in the batch, and the same text must always score the same.
        scores = [self._score(tokens.ids[start:end]) for start, end in windows]
        best = int(np.argmax(scores))
        start, end = windows[best]
        return Opinion(
            score=scores[best],
            start=byte_length(text[: tokens.offsets[start][0]]),
            end=byte_length(text[: tokens.offsets[end - 1][1]]),
        )

    def _score(self, ids: list[int]) -> float:
        window = np.array([[self._first, *ids, self._last]], dtype=np.int64)
        logits = self._session.run(
            ["logits"], {"input_ids": window, "attention_mask": np.ones_like(window)}
        )[0][0].astype(np.float64)
        return float(1 / (1 + np.exp(logits[1 - self._injection] - logits[self._injection])))


def split(length: int, size: int, overlap: int) -> list[tuple[int, int]]:
    """Overlapping windows; the last one ends exactly at the end of the text."""
    if length <= size:
        return [(0, length)]
    last = length - size
    return [(start, start + size) for start in [*range(0, last, size - overlap), last]]


def byte_length(text: str) -> int:
    return len(text.encode("utf-8"))
