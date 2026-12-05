# Lab: everyday answers and the voice card

Everyday questions answered by the system assistant (`basalt answer`),
typed and spoken; the note for a request the desktop does not do; the
dictation card's Ask the assistant instead; the setting for a focused
text field; Settings, Voice in the desktop's language; an older
assistant without the subcommand. In a container with systemd as init
(the panel lab's image with the English and Portuguese locales, `lab/answers/Containerfile`): no VM, no GPU, no
network.

The person is set up the way the report that started this was: the
desktop in English, speech and answers in Brazilian Portuguese, spoken
answers on with a Portuguese voice.

| File | What |
|---|---|
| `run.sh` | on the host: builds the shell (make, in the dev image), starts the container with it, the assistant and this checkout mounted, runs `answers.sh`, removes the container |
| `answers.sh` | in the container: installs, starts a sway session on the headless backend, and drives the shell through its IPC, `wtype` and the person's settings file |
| `fakevoice.py` | a stand-in for basalt-voiced on its socket: "stop" hears what the lab wrote, "speak" logs the sentence instead of playing it. Everything else is the real shell |

The assistant comes from basalt-os (`packages/basalt-assistant`): build
`cmd/basalt` and compile its Portuguese catalog, then point `run.sh` at
the directory:

```sh
go build -o ASSISTANT_DIR/basalt ./cmd/basalt        # in packages/basalt-assistant
msgfmt --check -o ASSISTANT_DIR/locale/pt_BR/LC_MESSAGES/basalt-assistant.mo po/pt_BR.po
lab/answers/run.sh ASSISTANT_DIR build/answers
```

What it checks (and shows in `build/answers/answers-*.png`):

1. "Que horas são?" typed in the command bar: the assistant's answer as
   a plain answer; the activity log has `commandbar.answer` with the
   kind of question (time), not the answer.
2. A request the desktop does not do: a note in the normal color.
3. "Que horas são?" said with Super+V: the assistant's spoken sentence
   is what the voice says.
4. Said, something the desktop does not do: only the first sentence is
   spoken, not the examples.
5. With GNOME Text Editor focused the words become a dictation; the card
   names the app and says it is dictation; Super+Shift+A sends the same
   words to the assistant, answered and spoken.
6. With `focused_field = assistant` the words go to the assistant with a
   text field focused.
7. Settings, Voice with the desktop in English and answers in
   Portuguese: the page and the voices' licenses in English.
8. A `basalt` without the subcommand (it exits with "unknown command"):
   the request takes today's path, no error, no answer recorded.

At the end it lists any binding loop, `activeFocusOnTab` or `Cannot open`
warning in the UI's log.
