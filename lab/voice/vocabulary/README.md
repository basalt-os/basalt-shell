# Lab: the speech recognizer's vocabulary

Does the vocabulary the shell sends with each utterance (Basalt's names,
the person's words, the installed applications; `internal/shell/vocabulary.go`)
make names come out right? `basalt-voiced transcribe` runs the same
recognizer as push to talk on WAV files, so no microphone and no session
are needed.

| File | What |
|---|---|
| `sentences.tsv` | twelve sentences (six pt-BR, six English) and the words each must contain |
| `make-samples.sh` | speaks them with Piper at two speaking rates, 16 kHz mono WAV |
| `bench.py` | each sample at its level and 24 dB lower with a faint noise floor, transcribed in dictation mode with and without the vocabulary; prints the table |

```sh
python3 -m venv venv && venv/bin/pip install piper-tts      # Piper, lab only
lab/voice/vocabulary/make-samples.sh venv/bin/piper pt_BR-faber-medium.onnx en_US-lessac-medium.onnx samples
go build -o basalt-voiced ./cmd/basalt-voiced
mkdir -p run/basalt-voice
XDG_RUNTIME_DIR=$PWD/run BASALT_VOICE_STT_BIN=/usr/lib64/basalt-voice/whisper-cli \
  BASALT_VOICE_STT_MODEL=/var/lib/basalt-voice/models/ggml-base-q5_1.bin \
  BASALT_VOICE_VAD_MODEL=/var/lib/basalt-voice/models/ggml-silero-v5.1.2.bin \
  lab/voice/vocabulary/bench.py --voiced ./basalt-voiced --samples samples \
  --vocab "Basalt, Basalt OS, cotty, Slack, Element, Firefox."
```

The voices come from the Piper voices collection (lab only; they are not
shipped). The result of the 2026-12 run is in [docs/voice.md](../../../docs/voice.md).
