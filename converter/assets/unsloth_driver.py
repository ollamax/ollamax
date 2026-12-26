#!/usr/bin/env python3
"""Ollamax Unsloth GGUF conversion driver.

Invoked as a subprocess by the Ollamax converter service when the user picks
the Unsloth engine. It reuses Unsloth's own llama.cpp conversion pipeline
(``unsloth_zoo.llama_cpp.convert_to_gguf`` + ``quantize_gguf``) with a locally
provided converter checkout so no GitHub download is required at runtime.

Works both with a full ``pip install unsloth`` environment and with Ollamax's
bundled minimal runtime (unsloth_zoo + torch, without training extras): in the
latter the heavy ``unsloth`` package import is skipped by setting
UNSLOTH_IS_PRESENT=1 and importing ``unsloth_zoo.llama_cpp`` directly.

Stable stdout markers consumed by the Go side:
  OLLAMAX_STAGE:<stage>       phase transitions
  OLLAMAX_CONVERTER:<path>    patched converter script in use
  OLLAMAX_OUTPUT:<path>       final .gguf output(s)
"""

import argparse
import json
import os
import sys
import time
import traceback


def emit(line):
    sys.stdout.write(str(line) + "\n")
    sys.stdout.flush()


def stage(name):
    emit("OLLAMAX_STAGE:" + name)


def unsloth_version():
    try:
        import importlib.metadata as m
        for pkg in ("unsloth", "unsloth_zoo"):
            try:
                return "%s %s" % (pkg, m.version(pkg))
            except Exception:
                continue
    except Exception:
        pass
    return "unknown"


def load_pipeline():
    # Importing the full `unsloth` package pulls the training stack (datasets,
    # peft, trl ...). The conversion pipeline only lives in unsloth_zoo, whose
    # __init__ accepts this flag to skip the "unsloth is installed" check.
    os.environ.setdefault("UNSLOTH_IS_PRESENT", "1")
    try:
        import unsloth_zoo.llama_cpp as mod
        return mod
    except Exception:
        # Fallback: full unsloth environment path.
        import unsloth  # noqa: F401
        import unsloth_zoo.llama_cpp as mod
        return mod


def make_launcher(converter_path):
    """Return a launcher script that runs the patched converter with its own
    directory (conversion/ package) and gguf-py on sys.path.

    Ollamax's bundled Python runs in ._pth isolated mode where the script
    directory is not added to sys.path automatically, so `from conversion import
    ...` inside the converter would fail without this wrapper.
    """
    script_dir = os.path.dirname(os.path.abspath(converter_path))
    basename = os.path.basename(converter_path)
    wrapper = os.path.join(script_dir, "ollamax_run_converter.py")
    content = (
        "import os, runpy, sys\n"
        "here = os.path.dirname(os.path.abspath(__file__))\n"
        "for p in (os.path.join(here, 'gguf-py'), here):\n"
        "    if os.path.isdir(p) and p not in sys.path:\n"
        "        sys.path.insert(0, p)\n"
        "runpy.run_path(os.path.join(here, %r), run_name='__main__')\n" % basename
    )
    try:
        if not os.path.exists(wrapper) or open(wrapper, encoding="utf-8").read() != content:
            with open(wrapper, "w", encoding="utf-8") as fh:
                fh.write(content)
        return wrapper
    except OSError:
        return converter_path


def main():
    parser = argparse.ArgumentParser(description="Ollamax Unsloth GGUF conversion driver")
    parser.add_argument("--converter-dir", required=True)
    parser.add_argument("--input", required=True)
    parser.add_argument("--output-dir", required=True)
    parser.add_argument("--model-name", required=True)
    parser.add_argument("--quant", required=True)
    parser.add_argument("--quantizer", required=True)
    parser.add_argument("--keep-base", action="store_true")
    parser.add_argument("--threads", type=int, default=0)
    args = parser.parse_args()

    converter_dir = os.path.abspath(args.converter_dir)
    input_dir = os.path.abspath(args.input)
    output_dir = os.path.abspath(args.output_dir)
    quant = args.quant.strip().lower()
    model_name = args.model_name.strip()

    os.environ["UNSLOTH_LLAMA_CPP_SCRIPTS_DIR"] = converter_dir
    os.environ.setdefault("HF_ENDPOINT", "https://hf-mirror.com")
    os.environ.setdefault("TOKENIZERS_PARALLELISM", "false")
    os.environ.setdefault("HF_HUB_DISABLE_TELEMETRY", "1")

    os.makedirs(output_dir, exist_ok=True)
    os.chdir(output_dir)

    stage("loading_unsloth")
    t0 = time.time()
    emit("OLLAMAX_UNSLOTH_VERSION:%s" % unsloth_version())
    mod = load_pipeline()
    convert_to_gguf = mod.convert_to_gguf
    quantize_gguf = mod.quantize_gguf
    download_converter = mod._download_convert_hf_to_gguf
    emit("OLLAMAX_INFO:unsloth_import_seconds=%.1f" % (time.time() - t0))

    stage("preparing_converter")
    converter_path, text_archs, vision_archs = download_converter()
    emit("OLLAMAX_CONVERTER:%s" % converter_path)
    converter_path = make_launcher(converter_path)

    direct = quant in ("f16", "bf16", "q8_0", "f32")
    if direct:
        stage("converting")
        files, _is_vlm = convert_to_gguf(
            model_name=model_name,
            input_folder=input_dir,
            model_dtype=quant,
            quantization_type=quant,
            converter_location=converter_path,
            supported_text_archs=text_archs,
            supported_vision_archs=vision_archs,
            print_output=True,
        )
        outputs = list(files)
    else:
        stage("converting")
        files, _is_vlm = convert_to_gguf(
            model_name=model_name,
            input_folder=input_dir,
            model_dtype="bf16",
            quantization_type="None",
            converter_location=converter_path,
            supported_text_archs=text_archs,
            supported_vision_archs=vision_archs,
            print_output=True,
        )
        base_files = list(files)
        base_file = base_files[0]
        out_file = os.path.join(output_dir, "%s.%s.gguf" % (model_name, quant.upper()))
        stage("quantizing")
        quantize_gguf(
            input_gguf=base_file,
            output_gguf=out_file,
            quant_type=quant,
            quantizer_location=args.quantizer,
            n_threads=args.threads if args.threads and args.threads > 0 else None,
            print_output=True,
        )
        outputs = [out_file]
        if not args.keep_base:
            for bf in base_files:
                try:
                    if os.path.abspath(bf) != os.path.abspath(out_file) and os.path.exists(bf):
                        os.remove(bf)
                except OSError as exc:
                    emit("OLLAMAX_WARN:could not remove base file %s: %s" % (bf, exc))

    final = [p for p in outputs if os.path.exists(p)]
    if not final:
        emit("OLLAMAX_ERROR:no output file produced")
        return 1
    stage("done")
    emit("OLLAMAX_OUTPUTS:" + json.dumps(final))
    for path in final:
        emit("OLLAMAX_OUTPUT:%s" % path)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except SystemExit:
        raise
    except Exception:
        traceback.print_exc()
        sys.exit(1)
