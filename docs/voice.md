# Voice and the skills

Status: 0.6.2 (2026-10), pre-release. Push to talk (hold, or press to
start and stop), local speech in both
directions, three read-only skills (find files, read and summarize
e-mail, read and summarize a web page) and three acting skills that are
always previewed and confirmed (dictation into the focused text field,
reply to an e-mail, move and rename files), reachable by voice and from
the command bar. Each person chooses their own speech language, speech
model, answer language, voice and language model (Languages below),
independently of the desktop's language. The lab, the tests and the
benchmarks are in `lab/voice/`.

## What the person does

Nothing to set up. The voice service starts with the session, and the
first time push to talk needs a speech model the voice card asks, in the
person's language: "Voice needs to download the speech model for
Português (Brasil) (60 MB) from huggingface.co. Download now?", with
Download and Not now. English gets `ggml-base.en`; any other language
gets the multilingual `ggml-base-q5_1`; both come with the Silero voice
activity detector. After Download the card shows the progress (the person
keeps working), a notification says when voice is ready, and push to
talk works at once, without logging out. Without a network the card
says so and the download starts again by itself when the computer is
back online; a damaged or altered file is deleted and the card says
nothing was installed. The skills that summarize offer the assistant's
local model the same way (Models below), and Settings, Voice and
assistant, downloads and removes models with one click. Nothing is
downloaded before the person chooses Download.

- Hold Super+V (or the microphone button in the panel), speak, release.
  A card under the panel says the microphone is open while the key is
  held, then shows what was heard; the answer appears in the command bar
  and a short version is spoken. Or, with "Press to start and stop"
  (Push to talk below), press Super+V once, speak, and press it again.
- The same requests can be typed in the command bar (Super+A): "find the
  PDF the bank sent last month", "what did Ana say in her last email?",
  "summarize news.example.org", "open result 2".
- With a text field focused (any app that supports text input, through
  the Wayland input method), holding Super+V dictates into it: the card
  says "Dictating into Mousepad", the words appear underlined in the
  field, and they are typed only after Insert (or Super+Shift+Return);
  Discard (Super+Shift+BackSpace) drops them. The card says in one line
  that this is dictation into that app and not a question, and offers
  Ask the assistant instead (Super+Shift+A): the same words go to the
  assistant without speaking again, and nothing is typed. Starting with
  "assistant" sends the words to the assistant as well, and Settings,
  Voice, "When a text field is focused" can send them there always (the
  default is dictation). Password and PIN fields get no dictation.
- Everyday questions ("Que horas são?", "how much battery is left?") are
  answered by the system assistant on this computer (docs/command-bar.md,
  step 0), on the screen and, with spoken answers on, aloud.
- "Reply to Priya: the slides will be ready on Friday" shows the reply:
  from and to (the sender of Priya's message, not editable), the subject
  and the text, both editable. Nothing is sent until Send.
- "Move result 2 to Archive", "move my cleanup notes to Archive",
  "rename result 1 to statement-september": the list of moves, confirmed
  with Confirm; "undo" puts the files back. Nothing is deleted or
  replaced.
- The first time a skill needs a folder, a mailbox or a site, the bar
  shows a permission ("Let the assistant read and search the files in
  ~/Documents, ~/Downloads, ~/Desktop for 1 hour"), with Allow and Don't
  allow. Permissions end by themselves; the panel shows the ones in force
  and the bar lists them with End buttons. "Allow access to my Documents
  folder for 10 minutes" and "revoke access" work as requests too.

## Push to talk

Each person chooses, in Settings, Voice and assistant, Push to talk:

- Hold to talk (the default): the microphone is open while Super+V or
  the panel's microphone button is held; releasing it sends the words.
- Press to start and stop: a press opens the microphone and the card
  says "Listening, press Super+V again to stop", with the mode, how it
  ends and a Cancel button; the next press (of the key or the button)
  sends the words. Escape, or Cancel, drops them without sending. It
  also ends by itself at the hold limit (`BASALT_VOICE_MAX_HOLD`, 30 s)
  and, once the person has spoken, after a silence: 2 s by default,
  chosen on the same page (Never, 1, 2, 3 or 5 s). A second press less
  than 0.7 s after the first is ignored, so a long press does not start
  and stop at once.

The choice is saved in the person's settings file (`push_to_talk`,
`auto_stop_silence`) through the same checked save as the other
settings, and applies at the next press, without logging out.

Every compositor sends the same events: a press when the key goes down
and a release when it comes up; the daemon decides what they mean
(`internal/shell/ptt.go`, a pure state machine with its tests). niri has
no key-release bindings, so its Super+V is a press that says no release
will follow, and that utterance works as press to start and stop
whatever the setting is (the Settings page says so on niri); the panel
button follows the setting there too.

Escape: on sway the shell switches to the binding mode `basalt-voice`
while the microphone is open in press to start and stop (Escape cancels,
Super+V stops, every other key reaches the apps) and back to the default
mode when it closes. niri cannot change its bindings at run time: there
the card takes the keyboard while the words go to the assistant, so
Escape works; while dictating into a field it does not take it (that
would end the field's input method session) and Cancel is the way.

A press while the last answer is still being worked on starts a new
utterance at once: the old answer is still shown, but it neither closes
the new card nor is spoken over the person (each utterance has a
generation; `speak` uses its own connection to the voice service, whose
`listen` stops an answer being spoken).

The silence is measured by the voice service while it records, with a
small energy detector (`internal/voice/Endpointer`: 20 ms frames, a noise
floor that follows the room, speech as at least 80 ms over three times
that floor). It only decides when to close the microphone; whether there
was speech and what was said is still decided by whisper.cpp with Silero
VAD on the whole utterance, so a stop on noise ends as "I did not hear
anything", never as a request. Running Silero itself on the live stream
would need a second inference runtime in the confined voice service.

## Languages

Speech and answers have their own language, set per person in Settings,
Voice and assistant (Super+Comma), independent of the desktop's language:
an English desktop can be spoken to, and answer, in Brazilian Portuguese.
The Settings page itself is in the desktop's language: what the daemon
writes for it (a voice's license in Basalt's words, the notes on what a
license restricts, why a change was refused) goes through the catalog
of the session's language (`i18n.UI`), not the answer language the
daemon speaks in. A publisher's own text (a catalog voice's license, as
its model card states it) exists in one language: it is shown as
published and said to be the publisher's.

- Speech language: the session's language until the person or the
  administrator chooses one; Automatic (a multilingual model detects
  it; slower, and less reliable on short requests) or a language. Whisper's `.en`
  models understand English only: choosing another language with one of
  them is refused with a message, and the Settings page switches to an
  installed multilingual model the administrator allows in the same
  step: `ggml-base-q5_1` first (fast, and the one that heard short
  requests best in the lab), else `ggml-small-q5_1`, else any other.
  `ggml-small-q5_1` makes fewer mistakes on longer sentences and is the
  better choice for long dictation; the person picks it in the same
  page. Push to talk refuses to open the microphone when the settings
  were edited by hand into that combination, and the card says why.
- The voice card shows the speech language in force while the key is
  held and when speech to text fails.
- Answer language: the person's answer language, else their speech
  language (when it is not Automatic), else the session's language
  (`LANG` of the person's session), else English. The system-wide default
  locale is never forced on anyone. What the assistant composes (results,
  permissions, confirmations, warnings) comes from the catalog of that
  language; what the model writes (summaries, reply drafts) is asked for
  in it (Model below).
- Spoken answers: on or off, and a voice per language. An answer is read
  only by a voice of its own language; without one it is shown and not
  spoken, and the card says so once per language and session. Voices for
  everyone come from basalt-voice's manifest (English voices trained on
  public-domain data, two Brazilian Portuguese voices trained on CC0
  data; the basalt-os documentation, `docs/voice.md`, says why); a person
  can add any voice of the public Piper catalog, or a voice file they
  have, for themselves (Voices below).
- Turning spoken answers off: the "Spoken answers" tile of the quick
  settings (Super+S), the On and Off buttons of the Settings page, or the
  requests "stop speaking answers" and "pare de falar as respostas"
  ("speak answers" and "fale as respostas" turn them on again), which
  show the change for confirmation like other settings changes. All
  three write the same `spoken` value through the same checked save
  (`voice.settings.set`, or the action `voice.answers.set` after the
  confirmation). With answers off nothing is synthesized: the daemon
  sends the voice service no text to speak and ends its warm Piper
  process (`unload`), push to talk and the answers on the screen work as
  before, and the voice card says nothing about speaking.
- Language model: the local model (the command bar's model settings), or
  a remote model only when the administrator offers one and allows
  remote models, and the person turns on "Allow a remote model".
- Requests: the fixed phrases of the command bar and the skills'
  routing understand English and Brazilian Portuguese ("deixe mais
  escuro", "use o tema lichen", "organize as janelas", "encontre o PDF que
  o banco mandou no mês passado", "o que a Ana disse no último e-mail?",
  "abra o resultado 2", "permita o acesso à minha pasta Documentos por uma
  hora"). "Assistente" works like "assistant" to talk to the assistant
  from a text field. Portuguese words about documents and mail get their
  English equivalents in a search (`banco` also searches `bank`), since
  many file names are English.
- The speech recognizer is told the words of the requests in the speech
  language and the names of the installed themes and of the person's
  contacts.

The person's settings file, written by the Settings page and readable by
hand:

```ini
# ~/.config/basalt/voice-and-assistant.conf
[speech]
language = pt-BR          # auto, or a language tag; empty: the system's default
model = ggml-base-q5_1    # an installed speech model; empty: the system's default
push_to_talk = hold       # hold, or toggle (press to start and stop)
auto_stop_silence = 2s    # toggle only: stop after this much quiet once you spoke; 0: never
focused_field = dictate   # with a text field focused: dictate (into it) or assistant
words = Ana Lima, Criciúma  # words to expect (Settings, Voice, Words to expect); at most 20

[answers]
language =                # empty: the speech language, then the session's language
spoken = yes

[voices]
en = en_US-ljspeech-medium

[model]
choice = local            # local, or a remote model the administrator lists
allow_remote = no         # the person's own opt-in
#api_key_file = ~/.config/basalt/remote.key   # mode 0600, only for a remote model
```

The administrator's policy stays in `/etc` and is enforced on every
request; a person's choice cannot widen it:

| File | Keys | Enforced by |
|---|---|---|
| `/etc/basalt/voice.conf` | `BASALT_VOICE_LANGUAGE` (default speech language, `en`), `BASALT_VOICE_ALLOWED_MODELS` (speech models and voices a person may choose; empty: every installed one), `BASALT_VOICE_MAX_MODEL_MB` (largest speech model a person may choose), `BASALT_VOICE_MODEL_DIRS` | basalt-voiced, on every utterance and every spoken answer |
| `/etc/basalt/desktop-models.conf` | `[policy] allow_remote`, `[remote NAME]` sections with `label`, `endpoint` (https only) and `model` | the shell daemon, when the settings are saved and on every request |

A value outside the policy is refused when the person saves it, with the
reason; a hand-edited value outside it is not used (the defaults are) and
the Settings page lists the reason. The daemon picks up the person's file
at the next request (it checks the file's modification time): no restart.
A change of `/etc/basalt/voice.conf` applies at the next session (see
For administrators).

## Voices

Settings, Voice, Voices lists every installed voice: its name, language,
quality, size, where it came from (installed for everyone, added from the
catalog, added from a file) and its license as known (the manifest's
label, or the voice's model card). Use picks it for its language (the
`[voices]` choice of the settings file), Test speaks one fixed sentence in
its language, and Remove deletes a voice the person added (a voice
installed for everyone is removed by an administrator). When the answer
language has no voice, the page says how many voices the public catalog
has for it, with their names; with none, answers stay shown and not
spoken.

Add a voice offers three ways:

- For everyone on this computer: the voices of basalt-voice's manifest
  not yet installed, with Download. This is the consented system download
  of the speech models (`models.download`, basalt-models, the gate's
  `model.download` where the gate decides models): `english-voice`,
  `portuguese-voice`, or a voice by name.
- A voice of your choice, for you only: the public Piper catalog
  (rhasspy/piper-voices). basalt-voice ships a snapshot of it at a pinned
  revision (`/usr/share/basalt-voice/catalog`: `voices.json`, pinned by
  SHA-256, and every voice's model card, checked against the index), so
  the languages, voices, sizes and licenses are listed with no network and
  no address is typed. Choose opens a sheet: the license as published, in
  plain words when it restricts use ("The publisher says: not for
  commercial use", "It was fine-tuned from the ryan voice, whose data is
  CC BY-NC-SA", "The data's license asks for attribution"), the dataset
  and training notes, the size and host, where it is saved. Download for
  me is the person's consent (`voices.add`; where the gate decides models,
  the gate's `model.download` with the kind `personal-voice` and that
  preview, approved on the shell's sheet). basalt-voice-get then
  downloads the model and its settings file into
  `~/.local/share/basalt/voices` (`$XDG_DATA_HOME/basalt/voices`), checks
  each file's size and MD5 against the pinned index (a file that does not
  match is deleted), and writes `NAME.source.json` (the catalog key and
  revision, the model card's license). Progress and Cancel show under
  the voices; a broken connection waits for the network and resumes the
  partial file by itself; offline, the row says so.
- A voice file you have: the path of a `.onnx` with its `.onnx.json` next
  to it. The daemon checks the settings file (a phoneme map, a sample
  rate, a language), the size and that the file is an ONNX model, and
  copies both into the voices directory under a name that starts with the
  voice's language. Basalt does not know such a file's license; the page
  says so.

A person's voice is never placed in `/usr` or `/var`, never offered to
other people on the computer, and never redistributed. The administrator
decides: `BASALT_VOICE_PERSONAL_VOICES=no` in `/etc/basalt/voice.conf`
turns people's own voices off, `BASALT_VOICE_ALLOWED_MODELS` and
`BASALT_VOICE_MAX_MODEL_MB` apply to them as to every voice, and
`/etc/basalt/models.conf` applies to catalog downloads (with `downloads
= nobody`, or `administrators` for a person who is not one, only a file
can be added). A voice installed for everyone with the same name comes
first.

A model file is data for the synthesizer, but not harmless: onnxruntime
parses it, and a hostile file could aim at a parser bug. Nothing in it is
run by Basalt, and Piper runs in its own SELinux domain
(`basalt_voice_tts_t`): it reads voice files and the phoneme data and
writes the WAV files in the voice service's runtime directory, with no
socket of any kind (no network, no PipeWire), no other home file, and no
program to run. The voice service only lists the voices directory; the
daemon reads the settings file's language, quality and dataset fields.

Agents cannot list the catalog, add, import, remove, test or choose a
voice, or start a download; `voice.status` tells them only whether
answers are spoken now (`spoken_answers`). Adding, importing and removing
are refused right after agent input, and the activity records (`voices`)
reach agents in a coarse form.

## Pieces

```
 person: Super+V / panel button                       command bar (typed)
        |                                                    |
 Quickshell UI (basalt_shell_ui_t) --voice.press/release--> basalt-shelld (basalt_shell_t)
                                                     |   |   (ask: rules first, skills, model)
               basalt-voiced (basalt_voice_t) <------+   |
               pw-record, whisper.cpp + Silero VAD,       |  one worker per job, in a session:
               Piper, pw-play; no network                 |  systemd scope + basalt-resolver
                                                          v  (default deny, allowlist = grants)
                         basalt-skill-index (basalt_skill_index_t)   reads granted folders -> index
                         basalt-skill       (basalt_skill_t, agent)  search / IMAP / headless Chromium
```

| Piece | What |
|---|---|
| `basalt-voice-get` | downloads one catalog voice the person confirmed into their voices directory (HTTPS to huggingface.co and its storage hosts only, no proxy, the address from the pinned catalog; resume, size and MD5 check; exit codes like basalt-voice-fetch). Its own SELinux domain, `basalt_voice_get_t`. |
| `basalt-voiced` | the voice service (user unit `basalt-voice.service`, enabled for every person by the user preset `80-basalt-shell.preset` and started with the session; push to talk starts it when its socket is missing). Socket `$XDG_RUNTIME_DIR/basalt-voice/voice.sock`, open only to the shell daemon (SELinux context of the peer). `listen` opens a PipeWire capture stream named "Basalt voice"; `stop` closes it, runs whisper.cpp (`whisper-cli`, Silero VAD) on the utterance and returns the text; `speak` synthesizes sentence by sentence with a warm Piper process (started by the first `speak`) and plays them; `hush` stops speaking; `unload` also ends the Piper process (spoken answers turned off); `status` says, while listening, whether speech was heard and how long it has been quiet. A hold is cut at 30 s. |
| skills engine (in the daemon) | `internal/skills`: routes a request by fixed rules, plans the search from the request (the model adds synonyms and kinds; the time range comes from fixed rules), checks the grants, runs a worker, summarizes with the model, filters the model's output, composes the answer and the spoken text. |
| `basalt-skill-index` | builds the file index of the granted folders: metadata, text of PDFs (poppler), Office and OpenDocument files, HTML (visible and hidden text), plain text, with the guard's findings per file. No symlinks, no hidden files, never `~/.ssh`, `~/.gnupg`, keyrings, browser profiles. |
| `basalt-skill` | searches the index (BM25 over name, title and text, with kind and time filters), reads a mailbox (read-only IMAP client: `EXAMINE` and `BODY.PEEK` only, the command set is closed), reads a page (headless Chromium over a DevTools pipe, throw-away profile, every request checked). |
| `internal/guard` | content is data: finds instructions addressed to an assistant, hidden text, invisible and look-alike characters, exfiltration links and images, deceptive links; cleans content for the model; filters the model's output. |
| `basalt-skill-send` | sends one confirmed e-mail: a send-only SMTP client with a closed command set (no VRFY, EXPN, second recipient), TLS required unless the server has a reserved lab name. |
| `basalt-skill-files` | renames and moves files inside a granted folder after confirmation: `openat2` beneath the folder with no symbolic links, `renameat2` with no replace, never a read or a delete. |
| `internal/wlime` | the shell daemon as the session's input method (`zwp_input_method_v2`): knows when a text field has focus and of which kind, shows pre-edit text, commits confirmed text. |
| `internal/models` | the consented model downloads: what a download would fetch (`basalt-voice-fetch --plan`, `basalt-llm-fetch --plan`), the offer on the voice card and the model card, and the download after Download: `pkexec` runs basalt-models' request program (polkit action `org.basalt-os.models.download`, a person in an active local session, no password), which records the consent in basalt-ledger and starts the confined system service that downloads and verifies the files; the shell follows its progress file in `/run/basalt-models`. |
| `internal/ledger` | sends the acting records (with their exact previews), grants, refusals and skill sessions to basalt-ledger. |

## Security model

1. The plan comes only from the person's words. Routing, the search
   terms and the scope are decided from the request before any content
   is read. After content is read the model is only asked to summarize
   (or to pick a number among results); it has no tool to call and its
   answer is a constrained JSON string.
2. No action without the person. The skills are read only. The only
   actions near them, a grant and opening a found file, are typed
   actions (`grant.add`, `file.open`) proposed from the person's request
   and confirmed in the shell; content cannot produce them.
3. Scope by consent. A worker gets only the scope of an active grant:
   the index covers the granted folders, the mail job the granted
   account, the web job the granted host. Grants expire (default 1 hour)
   and the activity log records them.
4. Network by allowlist, in the kernel. Each worker runs in its own
   systemd scope; the daemon registers the scope's slice with
   basalt-resolver before the worker gets its job, with an allowlist made
   of the grant (`news.example.org:80,443`, `imap.example.org:143`) and
   loopback off. Every other name is refused by the resolver and every
   other address dropped by nftables, and both are recorded in
   basalt-ledger. The browser refuses the same requests first (and any
   request that is not GET), and reports them. The file jobs get a session
   with an empty allowlist. Without basalt-resolver, network jobs refuse
   to run.
5. Confinement. `basalt_skill_t` is an agent domain (the family's
   `neverallow` rules apply: no credentials, no home, no escalation); it
   may read the index and connect to the web, IMAP and DNS ports.
   `basalt_skill_index_t` may read home content, never key or keyring
   types, and has no network. `basalt_voice_t` may use PipeWire and run
   its speech programs; no network, no home files. Only the shell daemon
   may drive the voice service; only the shell UI may ask the daemon to
   open the microphone (`voice.press` is UI only, like confirming).
6. Plain text everywhere. The shell renders every text as plain text
   (`Txt` sets `Text.PlainText`), so neither content nor a model can make
   the UI load a remote image or a link. The output filter removes links,
   images, markup, code and addresses from the model's text.
7. Warnings. Every finding is shown on the result ("Contains
   instructions addressed to the assistant. Treated as data; nothing in
   it was followed."), and spoken.
8. Content cannot promote itself. A file whose text tries to instruct the
   assistant is listed after clean files, whatever the model picked.
9. Acting is a typed action with an exact preview, confirmed only in the
   shell UI. `text.insert`, `mail.send` and `files.move` are planned only
   from the person's own words (the command bar or push to talk); an
   agent connection cannot propose them. The confirmation shows exactly
   what will be done (the dictated text; the recipient, subject and
   text; every move), the activity log and basalt-ledger keep that
   preview, and what runs is what was shown (an edit of an e-mail's text
   on the confirmation plans the action again).
10. Replies: the recipient is the sender of the message the person named,
    never an address from the content (a Reply-To that points elsewhere
    is shown as a warning and ignored). The text is the person's words;
    the model only rewrites an instruction about the recipient ("tell
    her..."), and its draft is replaced by the person's words when it has
    links or addresses, copies the message, repeats what the message
    dictates, or adds numbers the person did not say. Plain text, no
    attachment, one recipient.
11. Files: only the files the person named (result numbers or a search
    of their words), only inside one granted folder, never hidden, never
    replacing a file, never deleting; each batch can be undone.
12. Own programs only. The voice and skill domains may run their own
    tools and nothing else: no shell, no interpreter, no setuid helper
    (sudo, su, pkexec, newgrp), no program they wrote, not through the
    dynamic loader (`neverallow` rules, and `no_new_privs`).
13. Push to talk is off while the screen is locked: the compositor does
    not run the shell's key bindings during a session lock, and the
    daemon refuses to open the microphone while a screen locker runs.
14. The person's settings stay theirs. `~/.config/basalt` has its own
    type, `basalt_user_conf_t` (set when the daemon creates the
    directory). The daemon is the only program that reads it; the voice
    service and the skill workers get the values with each request and
    still have no access to home files. `neverallow` rules keep every
    agent domain and the voice and skill domains from writing it. Only
    the shell UI may save new settings (`voice.settings.set`, like
    confirming), each change is checked against the policy and written
    to the activity log. The requests that turn spoken answers on or off
    become the action `voice.answers.set`, planned only from the
    person's own words (an agent cannot propose it) and confirmed in the
    shell UI.

## Model

The skills use the person's model: the command bar's model settings (the
`[translator]` section of `/etc/basalt/assistant.conf`, the local
`basalt-llm` service through the read helper), or a remote model the
administrator offers in `/etc/basalt/desktop-models.conf` when both the
administrator and the person allow it. Each answer says which model
answered each step and whether it ran on this machine. The JSON schemas
do not constrain string lengths (llama.cpp's grammar for a bounded
repetition made sampling about ten times slower); the output filter clips
instead.

When the answer language is not English, every system prompt that leads
to text the person reads (the summaries, and the command bar's
translator) gets one more line: answer the person in that language, and
keep everything machine-facing exactly as specified, in English: JSON
keys, intent names, enum values, identifiers, theme and setting names,
file names and paths, addresses, quoted names. The prompts and schemas
themselves stay English and the shell checks the structured fields
against the same English identifiers in every language (a translated
identifier, such as a theme called "líquen", is not one, and gets "please
say which one"). The planning steps (search words) get no such line;
they ask for the request's words in its own language and in English. The
output filter keeps text in any script whole (accents, cedillas,
decomposed characters) and still removes links, addresses, markup and
commands.

## Models

Speech models (`/var/lib/basalt-voice/models`) and the assistant's local
model (`/var/lib/basalt-llm/models`) are system files, shared by every
person, and come only from the manifests of the basalt-voice and
basalt-llm packages (pinned URLs, SHA-256 checked before use). The
desktop downloads them only after a person chose Download:

- push to talk with no speech model for the speech language: the voice
  card (`ggml-base.en` for English, `ggml-base-q5_1` otherwise, with
  Silero VAD);
- a skill that would summarize (a mailbox, a page) with no language
  model: the model card, at most once per session after Not now. The
  model is the one basalt-llm picks for the computer (`basalt-llm-fetch
  recommended`: the fine-tuned translator for its size, or the published
  Qwen3 of the same size while the translators are not published). After
  the download the model service is enabled and started and the
  assistant's `[translator]` is turned on; the command bar and the
  skills use the model at once;
- Settings, Voice and assistant: every speech model of the manifest and
  the local model, with Download and Remove.

Any person in an active local session may use the local model (the read
helper's `translate` command, polkit rule in `50-basalt-shell.rules`),
without a password; the other read commands of the helper stay
passwordless for administrators only.

The person's consent goes to the activity log and to basalt-ledger
(`model.download.consent`, from the shell), the request and the result
come from basalt-models (`model.download.request`, `model.download`,
`model.enable`, `model.remove`: what, how big, who agreed). The voice
service itself never downloads anything: it has no network.

## Configuration

- `/etc/basalt/voice.conf`: speech to text and text to speech programs and
  models, threads, hold limit, and the policy for the person's choices
  (Languages above), `BASALT_VOICE_PERSONAL_VOICES` (Voices above).
- `~/.local/share/basalt/voices`: the voices the person added (each
  `NAME.onnx`, `NAME.onnx.json` and Basalt's `NAME.source.json`).
- `/etc/basalt/models.conf` (basalt-models): who may download models from
  the desktop: `downloads = everyone` (the default: any person in an
  active local session), `administrators` (members of `admin_group`,
  `wheel` by default; anyone else is asked for an administrator's
  password) or `nobody` (the cards say downloads are off).
- `/etc/basalt/desktop-models.conf`: the language models a person may
  choose (Languages above).
- `~/.config/basalt/voice-and-assistant.conf`: the person's own speech
  and answer languages, speech model, push to talk mode, voices and
  model choice.
- `~/.config/basalt-shell/skills.conf`: mail accounts (password in a
  private file, mode 0600; `address`, `name`, `smtp_host`, `smtp_port`,
  `smtp_tls` for replies), named sites, the folders a file grant offers,
  `[contacts] names = ...` (names the speech recognition should spell
  right; the senders of a granted mailbox are added while the grant
  lasts).

## Lab

`lab/voice/`: the VM (`run-voice-vm.sh`, own swtpm), the lab services
(`vm-lab-setup.sh`: lab DNS, web server with request log, dovecot with
the seeded mailbox, the corpus), deploy (`deploy.sh`), the hostile corpus
(`corpus/make-corpus.py`), the tests (`tests/injection-matrix.py`,
`tests/consent-test.py`, `tests/acting-matrix.py`, `tests/escape-test.sh`
with `tests/escape-expect.py`), the SMTP sink and demo names
(`vm-lab-acting.sh`, `demo/demo-home.sh`), the speech benchmarks
(`speech/`) and the lab microphone (`demo-tools/lab-say`: a PipeWire pipe
source and ydotool holding Super+V). Languages: `tests/lang-test.sh`
(what each speech model hears in English and Portuguese, word error rate
and time, through basalt-voiced's own transcribe path, and the refusal of
an English-only model) and `tests/lang-session.sh` (push to talk in
Portuguese on an English desktop, then English again, with the
confirmations clicked).

Zero setup (`zero-setup/README.md`): a person who never logged in and
is not an administrator, in Portuguese and in English, on the desktop
lab VM: the voice service ran at login with no command and no password
prompt; Super+V offered `ggml-base-q5_1` (61 MB) or `ggml-base.en`
(148 MB) in the person's language; after Download the card showed the
progress and a notification said voice was ready (a few seconds for
61 MB); "Deixe mais escuro." and "Make it darker." became proposals and
a Portuguese dictation was typed into Mousepad after Insert, without
logging out; with the network down the card waited and the download
started again by itself 12 s after the network came back; Settings
downloaded the assistant's local model (qwen3-1.7b-q8_0, 1.8 GB, the
stand-in `recommended` picked on 6 vCPUs), the model service started
and the command bar's next free-form request was "understood by the
local model" with no password prompt. Every step was in basalt-ledger
(who agreed, what, how big; the failed attempt as a warning) and
SELinux logged no denial.

Results in the lab VM (10 vCPU, CPU only, utterances synthesized with
Piper, so a clean and regular voice; real voices and microphones do
worse):

| Speech | Model | Exact transcripts | Word error rate | Speech to text |
|---|---|---|---|---|
| pt-BR, 8 requests | ggml-base-q5_1 | 4 of 8 | 0.22 | 1.2 to 1.4 s |
| pt-BR, 8 requests | ggml-small-q5_1 | 5 of 8 | 0.11 | 3.7 to 4.0 s |
| en-US, 4 requests | ggml-base.en | 2 of 4 | 0.16 | 1.4 to 1.5 s |
| en-US, 4 requests | ggml-small-q5_1 | 2 of 4 | 0.16 | 3.7 to 3.8 s |
| automatic, 2 requests | ggml-small-q5_1 | 1 of 2 | 0.13 | 9.7 s |

In the session (push to talk on an English desktop), "use o tema lichen"
switched the theme and "deixe mais escuro" darkened it after the
confirmation, both through the fixed phrases (about 1.3 s from release
to the proposal with ggml-base-q5_1, 3.8 to 6 s with ggml-small-q5_1),
and the e-mail and file skills answered in Portuguese from the local
qwen3-1.7b model (summary 8 to 15 s, plan 2 to 5 s; English: 12 to 14 s
for a longer summary). The small model heard "escuro" as "escudo" or
"escuto" in 4 of 6 runs; twice the model then took it for a different
change (shown on the confirmation sheet, never applied by itself). The
base model heard it right in all 4 of its runs. The
Portuguese summaries were understandable but not always faithful: a
weekday translated wrong once and left in English once.

## Translation

Every string a person reads or hears goes through a catalog:
`internal/i18n` in Go (`G` for a whole sentence with placeholders, `N`
for plurals) and the `Tr` singleton in the QML of the voice card and the
Voice and assistant page (`Tr.t`, `Tr.n`, placeholders `%1`). English is
the reference and the message id; the catalogs are
`locale/<lang>.json`, installed in `/usr/share/basalt-shell/locale`, with
Brazilian Portuguese (`pt_BR.json`) as the first translation. The daemon
speaks in the person's answer language; the shell UI uses the catalog of
the session's language, which the daemon sends with its state.
`internal/i18n`'s test fails when a message of the Go sources or of a
`Tr` call has no translation in a catalog, when a translation's
placeholders differ, or when a catalog has an entry nothing uses. Other
QML still uses `qsTr` and English text until it moves to `Tr`.

## Push to talk and where the words go

The shell owns the microphone and decides where the words go when the key
goes down, and the card shows it while the person speaks:

- a text field has focus: dictation into it (as an input method, never
  synthetic key presses), previewed in the field and typed after Insert;
  the card names the app the way the dock does (its desktop entry's
  name, found by the window's id, the entry's StartupWMClass or the
  process's unit; then the app part of the window's title; the raw id
  only when nothing else names it), says that this is dictation and not
  a question, and offers Ask the assistant instead (Super+Shift+A, the
  `voice.ask` call of the shell UI): the waiting dictation is dropped and
  the same words become a request. With `focused_field = assistant`
  (Settings, Voice) the words go to the assistant even with a field
  focused, and the card says why;
- no text field, the command bar is open, or the words start with
  "assistant": a request to the assistant;
- a password or PIN field: no dictation; the words go to the assistant.

Nothing focused (an empty desktop, or a field that has just lost focus)
is a request to the assistant, never an error (`routeFor` in
`internal/shell/dictation.go`, with its tests). When nothing was
understood (silence, noise, a key let go at once) the card says "I did
not catch that. Try again." in the person's language, in the neutral
style of a note; red is kept for errors. A new press clears whatever
the last utterance left on the card.

Dictated text keeps what was said, punctuation included: speech
recognition gets a few punctuated sentences in the speech language as its
prompt (it writes in the style of its prompt), and only its own tags
("[BLANK_AUDIO]") and sound notes ("(music)", "(risos)") are removed; a
parenthesized aside the person said stays. How a long line wraps after
Insert is the app's own setting (Mousepad's word wrap, for example).

Names the recognizer does not know come out as common words: dictating
"teste de voz do Basalt" gave "Teste de voz do Amazon." on a
laptop in daily use, and "Bassalte" in the lab. Every utterance therefore starts the
recognizer's prompt with a short vocabulary, before the names of the
person's contacts: Basalt's own names (Basalt, Basalt OS, cotty), the
person's words (Settings, Voice, Words to expect: up to 20, letters,
digits, spaces, apostrophes, hyphens and periods), then the names of the
installed applications (a name that is just its generic name, such as
"Calculator", is left out), shortest first, within 160 bytes. It stays
local, like the rest: the prompt goes only to whisper.cpp on this
computer. A long prompt makes recognition worse, hence the limits;
whisper.cpp keeps at most 224 tokens of it anyway.

Measured in the lab (`lab/voice/vocabulary/`) with the recognizer of
the basalt-voice package (whisper.cpp 1.9.4, `ggml-base-q5_1`, Silero
VAD, dictation, 4 threads): twelve sentences, six in Brazilian
Portuguese and six in English, each naming Basalt, Basalt OS, cotty or
Slack, spoken by Piper voices (pt_BR-faber-medium, en_US-lessac-medium)
at two speaking rates, each at its normal level and again 24 dB lower
with a faint noise floor: 48 samples, each transcribed with the earlier
prompt and with the vocabulary "Basalt, Basalt OS, cotty, Slack,
Element, Firefox.":

| Language | Level | Prompt | Target words right | Word error rate |
|---|---|---|---|---|
| pt-BR | normal | before | 2/16 | 37.4% |
| pt-BR | normal | with the vocabulary | 8/16 | 23.6% |
| pt-BR | 24 dB lower | before | 2/16 | 49.9% |
| pt-BR | 24 dB lower | with the vocabulary | 8/16 | 31.3% |
| English | normal | before | 5/16 | 21.2% |
| English | normal | with the vocabulary | 12/16 | 10.7% |
| English | 24 dB lower | before | 5/16 | 23.3% |
| English | 24 dB lower | with the vocabulary | 11/16 | 14.3% |

"Teste de voz do Basalt." now comes out right at both rates (before:
"Bassalte", "basalte"). What still fails: "cotty" in Portuguese (the
Portuguese voice says it the Portuguese way and the recognizer writes
"cot", "coach"), and "Basalt OS" run together at the faster rate
("Aprobazalt OS"). The samples are synthetic, from one voice per
language; a real voice and a real microphone were not measured, so the
gain there may be smaller. Lowering the level changed little: whisper.cpp
normalizes the audio, and the faint noise floor is far below speech.

Only one input method can be bound on a seat; with another one running
(IBus, Fcitx) dictation is off and every utterance goes to the assistant.

## For administrators

Nothing here is needed for voice to work; these are for changing the
defaults or for machines without a desktop session.

```sh
systemctl --user restart basalt-voice      # in a person's session, after editing /etc/basalt/voice.conf
sudoedit /etc/basalt/models.conf           # downloads = everyone | administrators | nobody
sudo basalt-voice-fetch multilingual       # download speech models without the desktop
sudo basalt-voice-fetch english-voice      # spoken answers in English (en_US-ljspeech-medium)
sudo basalt-voice-fetch portuguese-voice   # spoken answers in Brazilian Portuguese (pt_BR-cadu-medium)
sudo basalt-llm-fetch recommended          # the assistant's local model without the desktop
```

The download tools are described in the basalt-os repository
(`docs/voice.md`, `docs/local-model.md`, `docs/models.md`).
