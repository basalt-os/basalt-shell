#!/bin/bash
# Synthesize the vocabulary test samples (sentences.tsv) with Piper, at
# two speaking rates, as 16 kHz mono WAV at a normal level and 24 dB lower
# with a faint noise floor (bench.py --quiet makes those).
#   make-samples.sh PIPER PT_VOICE.onnx EN_VOICE.onnx OUTDIR
# PIPER is the piper program (the piper-tts Python package's works).
set -euo pipefail
piper=$1 pt=$2 en=$3 out=$4
here=$(dirname "$(readlink -f "$0")")
mkdir -p "$out"
n=0
grep -v '^#' "$here/sentences.tsv" | while IFS=$'\t' read -r lang targets text; do
  n=$((n + 1))
  voice=$pt; [ "$lang" = en ] && voice=$en
  for rate in 1.0 1.15; do
    base=$(printf '%s-%02d-r%s' "$lang" "$n" "$rate")
    printf '%s' "$text" | "$piper" -m "$voice" --length-scale "$rate" -f "$out/$base.22k.wav" >/dev/null 2>&1
    ffmpeg -loglevel error -y -i "$out/$base.22k.wav" -ar 16000 -ac 1 -sample_fmt s16 "$out/$base.wav"
    rm -f "$out/$base.22k.wav"
    printf '%s\t%s\t%s\t%s\n' "$base" "$lang" "$targets" "$text" >>"$out/manifest.tsv"
  done
done
echo "samples in $out"
