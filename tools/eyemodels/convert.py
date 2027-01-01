"""Makes the two ONNX files of the eye check from Google's own model file.

Google publishes MediaPipe's Face Mesh V2 and Blendshape V2 (Apache-2.0) as TFLite
files inside face_landmarker.task. CullSnap runs ONNX, so this converts them,
without changing a weight, and checks that both give the same results.

    python3.12 -m venv venv && venv/bin/pip install -r tools/eyemodels/requirements.txt
    venv/bin/python tools/eyemodels/convert.py

It writes the files into internal/scoring/eyemodels and prints their SHA-256, which
belong in internal/scoring/eyes_models.go.
"""

import hashlib
import io
import os
import pathlib
import sys
import tempfile
import urllib.request
import zipfile

# ONNX Runtime sends telemetry to Microsoft unless this is set before it loads.
os.environ["ORT_DISABLE_TELEMETRY"] = "1"

import numpy as np
import onnx
import onnxruntime
import tf2onnx
import tf2onnx.optimizer
from ai_edge_litert.interpreter import Interpreter

URL = "https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task"
SHA256 = "64184e229b263107bc2b804c6625db1341ff2bb731874b0bcc2fe6544e0bc9ff"
OUT = pathlib.Path(__file__).resolve().parents[2] / "internal" / "scoring" / "eyemodels"

# For each model: the file inside the task, the file to write, and the names that
# CullSnap gives its input and outputs, in the order the converter lists them.
MODELS = [
    ("face_landmarks_detector.tflite", "face_mesh_v2.onnx", "image",
     ["landmarks", "presence_logit", "tongue_out"]),
    ("face_blendshapes.tflite", "face_blendshapes_v2.onnx", "points", ["blendshapes"]),
]
TOLERANCE = 1e-3  # pixels for landmarks, probability or logit for the rest

# The converter's optimizer gives a different graph on every run, which would make
# the files impossible to check. ONNX Runtime optimizes the graph when it loads it.
tf2onnx.optimizer.optimize_graph = lambda graph, *args, **kwargs: graph


def rename(model, old, new):
    for node in model.graph.node:
        node.input[:] = [new if n == old else n for n in node.input]
        node.output[:] = [new if n == old else n for n in node.output]
    for value in list(model.graph.input) + list(model.graph.output) + list(model.graph.value_info):
        if value.name == old:
            value.name = new


def convert(tflite, target, input_name, output_names):
    model, _ = tf2onnx.convert.from_tflite(str(tflite), opset=17)
    if len(model.graph.input) != 1 or len(model.graph.output) != len(output_names):
        sys.exit(f"{tflite.name}: unexpected inputs or outputs")
    rename(model, model.graph.input[0].name, input_name)
    for value, name in zip([o.name for o in model.graph.output], output_names):
        rename(model, value, name)
    model.doc_string = (f"{tflite.name} of MediaPipe's face_landmarker.task (Google, Apache-2.0), "
                        "converted to ONNX with tf2onnx. No weight was changed.")
    # The converter notes the temporary folder it read from, which differs each run.
    model.graph.doc_string = ""
    model.graph.name = target.stem
    for node in model.graph.node:
        node.doc_string = ""
    onnx.checker.check_model(model)
    onnx.save(model, target)


def check(tflite, target):
    """Feeds both the same inputs and fails if any output differs."""
    original = Interpreter(model_path=str(tflite))
    original.allocate_tensors()
    shape = original.get_input_details()[0]["shape"]
    converted = onnxruntime.InferenceSession(str(target), providers=["CPUExecutionProvider"])
    rng = np.random.default_rng(1)
    scale = 1 if len(shape) == 4 else 256  # pictures are 0..1, points are pixels
    worst = 0.0
    for _ in range(50):
        x = (rng.random(shape) * scale).astype(np.float32)
        original.set_tensor(original.get_input_details()[0]["index"], x)
        original.invoke()
        want = [original.get_tensor(d["index"]).ravel() for d in original.get_output_details()]
        got = [v.ravel() for v in converted.run(None, {converted.get_inputs()[0].name: x})]
        # The two list their outputs in different orders, so match them by size.
        for size in {v.size for v in want}:
            a = sorted((v for v in want if v.size == size), key=lambda v: float(v[0]))
            b = sorted((v for v in got if v.size == size), key=lambda v: float(v[0]))
            if len(a) != len(b):
                sys.exit(f"{target.name}: outputs of another size")
            worst = max([worst] + [float(np.abs(p - q).max()) for p, q in zip(a, b)])
    if worst > TOLERANCE:
        sys.exit(f"{target.name}: differs from the original by {worst}")
    print(f"{target.name}: largest difference from the original {worst:.2e}")


def main():
    task = urllib.request.urlopen(URL, timeout=60).read()
    if hashlib.sha256(task).hexdigest() != SHA256:
        sys.exit("face_landmarker.task does not match its checksum")
    OUT.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as work:
        zipfile.ZipFile(io.BytesIO(task)).extractall(work)
        for source, name, input_name, output_names in MODELS:
            tflite, target = pathlib.Path(work) / source, OUT / name
            convert(tflite, target, input_name, output_names)
            check(tflite, target)
            data = target.read_bytes()
            print(f"{name}: {len(data)} bytes, sha256 {hashlib.sha256(data).hexdigest()}")


if __name__ == "__main__":
    main()
