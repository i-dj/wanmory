"""语义搜索的 ONNX 版：和 clip.py（PyTorch）算出一样的向量，但不用装 PyTorch、transformers
（Docker 镜像从几 GB 降到几百 MB，树莓派、N100 上也跑得动）。
模型是用 scripts/export_clip_onnx.py 从 Chinese-CLIP 导出的，放在 <模型目录>/<模型>-onnx/。

预处理和 Chinese-CLIP 的一样：图片直接缩放到 224×224（双三次插值，不裁剪），按 meta.json 里的均值、方差归一化；
文字用 BERT 的切词（中文一个字一个词、转小写），前后加 [CLS] [SEP]，补齐到 52。
"""

from __future__ import annotations

import json
import logging
import threading
from pathlib import Path

import cv2
import numpy as np
from PIL import Image
from tokenizers import BertWordPieceTokenizer, Tokenizer

from .models import onnx_dir
from .runtime import cpu_count, onnx_session, providers, threads

log = logging.getLogger(__name__)


class ClipOnnx:
    def __init__(self, name: str):
        directory = onnx_dir(name)
        meta = json.loads((directory / "meta.json").read_text())
        self.name = name
        self.dim = meta["dim"]
        self.size = tuple(meta["image_size"])  # 高、宽
        self.mean = np.array(meta["mean"], np.float32).reshape(3, 1, 1)
        self.std = np.array(meta["std"], np.float32).reshape(3, 1, 1)
        self.text_len = meta["text_len"]
        # CoreML 跑不了这么大的模型（加载能过，算的时候出错）；Mac 上要用显卡时走 PyTorch 的 MPS（见 app.load_clip）
        self.visual = onnx_session(directory / "visual.onnx", skip=("CoreMLExecutionProvider",))
        self.device = "cpu" if self.visual.get_providers()[0] == "CPUExecutionProvider" else "gpu"
        self.lock = threading.Lock()
        self.load_text(directory, meta)
        log.info("CLIP model %s loaded (ONNX, %s, %d dims)", name, self.visual.get_providers()[0], self.dim)

    def load_text(self, directory: Path, meta: dict) -> None:
        self.text = onnx_session(directory / "text.onnx", skip=("CoreMLExecutionProvider",))
        self.tokenizer = BertWordPieceTokenizer(
            str(directory / "vocab.txt"), clean_text=True, handle_chinese_chars=True, strip_accents=None, lowercase=True
        )
        self.tokenizer.enable_truncation(self.text_len)
        self.tokenizer.enable_padding(length=self.text_len, pad_id=0, pad_token="[PAD]")

    def pixels(self, bgr: np.ndarray) -> np.ndarray:
        """OpenCV 的 BGR 图片 → [1, 3, 224, 224]，和 ChineseCLIPProcessor 一样（PIL 双三次缩放）"""
        pil = Image.fromarray(cv2.cvtColor(bgr, cv2.COLOR_BGR2RGB))
        h, w = self.size
        arr = np.asarray(pil.resize((w, h), Image.BICUBIC), np.float32) / 255.0
        return ((arr.transpose(2, 0, 1) - self.mean) / self.std)[None].astype(np.float32)

    def image(self, bgr: np.ndarray) -> list[float]:
        with self.lock:
            out = self.visual.run(None, {"pixel_values": self.pixels(bgr)})[0]
        return _normalize(out)[0]

    def tokens(self, texts: list[str]) -> dict[str, np.ndarray]:
        enc = self.tokenizer.encode_batch(texts)
        ids = np.array([e.ids for e in enc], np.int64)
        mask = np.array([e.attention_mask for e in enc], np.int64)
        return {"input_ids": ids, "attention_mask": mask, "token_type_ids": np.zeros_like(ids)}

    def texts(self, texts: list[str]) -> list[list[float]]:
        with self.lock:
            out = self.text.run(None, self.tokens(texts))[0]
        return _normalize(out)


class ClipstralOnnx(ClipOnnx):
    """Clipstral：一个模型认各种语言的文字。图片直接缩成 224×224（按面积平均）；
    文字一次算一句，用句末符号结束，不补齐，短的就快。文字那一半压缩成了 8 位，只有 CPU 跑得好"""

    def load_text(self, directory: Path, meta: dict) -> None:
        # 搜索的人在等结果：至少用一半的核，不跟着后台识别只用一个
        cores = max(threads(), cpu_count() // 2)
        self.text = onnx_session(directory / "text.onnx", skip=tuple(p for p in providers() if p != "CPUExecutionProvider"), cores=cores)
        self.tokenizer = Tokenizer.from_file(str(directory / meta["tokenizer"]))
        self.end = meta["end_id"]

    def pixels(self, bgr: np.ndarray) -> np.ndarray:
        h, w = self.size
        rgb = cv2.resize(cv2.cvtColor(bgr, cv2.COLOR_BGR2RGB), (w, h), interpolation=cv2.INTER_AREA)
        arr = rgb.astype(np.float32).transpose(2, 0, 1) / 255.0
        return ((arr - self.mean) / self.std)[None].astype(np.float32)

    def tokens(self, text: str) -> np.ndarray:
        ids = [i for i in self.tokenizer.encode(text).ids if i != self.end][: self.text_len - 1]
        return np.array([[*ids, self.end]], np.int64)

    def texts(self, texts: list[str]) -> list[list[float]]:
        out = []
        for text in texts:
            with self.lock:  # 每句各锁一次，中间轮得到图片
                out.append(self.text.run(None, {"input_ids": self.tokens(text)})[0])
        return _normalize(np.concatenate(out))


def _normalize(v: np.ndarray) -> list[list[float]]:
    v = v.astype(np.float32)
    return (v / np.linalg.norm(v, axis=-1, keepdims=True)).tolist()
