import QtQuick
import QtQuick.Layouts

// Settings, Voice and assistant: the person's own speech language and
// model, answer language, spoken answers and voice, and language model,
// within what the administrator allows. These settings are the person's
// only and independent of the desktop's language. Every change is sent
// to the daemon (voice.settings.set, shell UI only), which checks it
// against the policy and writes ~/.config/basalt/voice-and-assistant.conf;
// a refused change keeps the old value and says why. Everything here is
// plain buttons in wrapping rows: usable with the keyboard (Tab between
// the rows, Left and Right among the choices of a row, Return or Space to
// choose) and at narrow widths.
//
// Models are downloaded and removed here with one click (models.list,
// models.download, models.remove; the download is the system's, after
// polkit, from pinned URLs checked by SHA-256), and the downloads in
// progress show at the top.
//
// Voices (voices.list): the installed voices per language with where they
// came from and their license, which one each answer language uses, Test
// and Remove (a voice the person added). "Add a voice" offers the voices
// of basalt-voice's manifest for everyone (models.download), a voice of
// the public Piper catalog for the person only (voices.catalog, then a
// sheet with its license as its model card states it before voices.add),
// or a voice file they have (voices.import).
ColumnLayout {
    id: vs
    spacing: Theme.s4

    property var info: null
    readonly property var prefs: info ? info.prefs : null
    readonly property var eff: info ? info.effective : null
    readonly property var models: info ? info.models : null
    property string status: ""
    property bool statusError: false
    // The models of the manifests and what is downloaded (models.list).
    property var mlist: null
    readonly property var catalog: mlist && mlist.catalog ? mlist.catalog : ({ voice: [], llm: [] })
    readonly property string ask: Bus.models ? (Bus.models.ask || "") : "person"
    readonly property bool canDownload: mlist !== null && mlist.available && ask !== ""
    readonly property var speechCatalog: (catalog.voice || []).filter(f => f.name.indexOf("ggml-") === 0 && f.name.indexOf("silero") < 0)
    readonly property var llmInstalled: (catalog.llm || []).filter(f => f.present)
    // Downloads in progress, waiting for the network, or failed.
    readonly property var activeJobs: ((Bus.models && Bus.models.jobs) || []).filter(j => j.state !== "done" && j.state !== "cancelled")
    // Reload the list when a download ends (not at every progress step).
    readonly property string jobsKey: ((Bus.models && Bus.models.jobs) || []).map(j => j.id + ":" + j.state).join(",")
    onJobsKeyChanged: if (visible) reloadModels.restart()
    Timer { id: reloadModels; interval: 300; onTriggered: vs.loadModels() }

    function loadModels() {
        Bus.call("models.list", {}, (ok, res) => { if (ok) vs.mlist = res; });
    }
    function jobOf(kind, name) {
        return ((Bus.models && Bus.models.jobs) || []).find(j => j.kind === kind && j.target === name && j.state !== "done" && j.state !== "cancelled") || null;
    }
    function download(kind, name) {
        Bus.modelsStart(kind, name, (ok, res) => {
            if (ok) { vs.status = Tr.t("The download started. It goes on in the background."); vs.statusError = false; }
            else { vs.status = res; vs.statusError = true; }
        });
    }
    function remove(kind, name) {
        Bus.modelsRemove(kind, name, (ok, res) => {
            if (ok) { vs.mlist = res; vs.status = Tr.t("Removed %1.").arg(name); vs.statusError = false; vs.load(); }
            else { vs.status = res; vs.statusError = true; }
        });
    }
    function sizeText(bytes) {
        return bytes >= 1000000000 ? Tr.t("%1 GB").arg((Math.round(bytes / 100000000) / 10).toFixed(1)) : Tr.t("%1 MB").arg(Math.max(1, Math.round(bytes / 1000000)));
    }

    function load() {
        Bus.call("voice.settings", {}, (ok, res) => {
            if (ok) vs.info = res;
            else { vs.status = res; vs.statusError = true; }
        });
    }
    // save sends the whole settings with one change.
    function save(change, note) {
        if (!vs.prefs) return;
        Bus.saveVoiceSettings(vs.prefs, change, (ok, res) => {
            if (ok) { vs.info = res; vs.status = note || Tr.t("Saved. It applies to your next request."); vs.statusError = false; }
            else { vs.status = res; vs.statusError = true; }
        });
    }
    // A language other than English needs a multilingual model: when the
    // model in use understands English only, the same save switches to an
    // installed multilingual model the administrator allows: the base
    // quantized one first (fast, and it heard short requests best in the
    // lab), then the small quantized one (better for long dictation).
    function chooseLanguage(tag) {
        const change = { speech_language: tag };
        const english = tag === "" || tag.split("-")[0] === "en";
        if (!english && vs.speechModelInfo && !vs.speechModelInfo.multilingual) {
            // The daemon picks it (multilingualPick in internal/shell).
            const pick = (vs.models.stt || []).find(m => m.name === vs.info.multilingual_pick && m.multilingual && m.allowed);
            if (pick) {
                change.speech_model = pick.name;
                save(change, Tr.t("Saved. The multilingual speech model %1 is used for %2.").arg(pick.name).arg(tag === "auto" ? Tr.t("Automatic") : vs.langName(tag)));
                return;
            }
        }
        save(change);
    }
    function langName(tag) {
        const l = (vs.info ? vs.info.languages : []).find(x => x.tag === tag);
        return l ? l.native : tag;
    }
    function base(tag) { return (tag || "").split("-")[0]; }
    readonly property string speechModel: prefs && prefs.speech_model ? prefs.speech_model : (models ? models.default_stt : "")
    readonly property var speechModelInfo: models ? (models.stt || []).find(m => m.name === vs.speechModel) : null
    readonly property var answerVoices: models && eff ? (models.voices || []).filter(v => vs.base(v.lang) === vs.base(eff.answer_language)) : []

    onVisibleChanged: if (visible) { load(); loadModels(); loadVoices(); }
    Connections {
        target: Bus
        function onVoiceSettings(data) { vs.info = data; vs.loadVoices(); }
    }

    // ---- Voices
    property var vlist: null      // voices.list
    property var vcat: null       // voices.catalog for vs.catLang
    property bool adding: false   // the "Add a voice" panel is open
    property string catLang: ""
    property var pick: null       // the catalog voice on the confirmation sheet
    readonly property var voiceJobs: ((Bus.voices && Bus.voices.jobs) || []).filter(j => j.state !== "done" && j.state !== "cancelled")
    readonly property string voiceJobsKey: ((Bus.voices && Bus.voices.jobs) || []).map(j => j.key + ":" + j.state).join(",")
    onVoiceJobsKeyChanged: if (visible) reloadVoices.restart()
    Timer { id: reloadVoices; interval: 300; onTriggered: vs.loadVoices() }
    // The voices of basalt-voice's manifest (for everyone) not yet here.
    readonly property var manifestVoices: (catalog.voice || []).filter(f => f.name.indexOf("ggml-") !== 0 && !f.name.endsWith(".json") && !f.present)

    function loadVoices() {
        Bus.call("voices.list", {}, (ok, res) => { if (ok) vs.vlist = res; });
    }
    function loadCatalog(tag) {
        vs.catLang = tag;
        vs.pick = null;
        Bus.call("voices.catalog", { lang: tag }, (ok, res) => {
            if (ok) vs.vcat = res;
            else { vs.status = res; vs.statusError = true; }
        });
    }
    function openAdd() {
        vs.adding = true;
        vs.loadCatalog(vs.vlist ? vs.vlist.answer_language : "");
    }
    function addVoice(key) {
        Bus.voicesAdd(key, (ok, res) => {
            if (ok) { vs.status = Tr.t("The download started. It goes on in the background."); vs.statusError = false; vs.pick = null; vs.adding = false; }
            else { vs.status = res; vs.statusError = true; }
            vs.loadVoices();
        });
    }
    function importVoice(path) {
        Bus.voicesImport(path, (ok, res) => {
            if (ok) { vs.vlist = res; vs.status = Tr.t("The voice was added for you."); vs.statusError = false; }
            else { vs.status = res; vs.statusError = true; }
        });
    }
    function removeVoice(name) {
        Bus.voicesRemove(name, (ok, res) => {
            if (ok) { vs.vlist = res; vs.status = Tr.t("Removed %1.").arg(name); vs.statusError = false; }
            else { vs.status = res; vs.statusError = true; }
        });
    }
    function testVoice(name) {
        vs.status = Tr.t("Speaking with %1.").arg(name); vs.statusError = false;
        Bus.voicesTest(name, (ok, res) => { if (!ok) { vs.status = res; vs.statusError = true; } });
    }
    function useVoice(v) {
        const c = {}; c[vs.base(v.lang)] = v.name;
        vs.save({ voices: Object.assign({}, vs.prefs ? vs.prefs.voices : {}, c) });
    }
    function sourceText(src) {
        return src === "catalog" ? Tr.t("added by you from the catalog")
            : src === "file" ? Tr.t("added by you from a file")
            : Tr.t("installed for everyone");
    }
    function qualityText(q) {
        return q === "high" ? Tr.t("high quality") : q === "medium" ? Tr.t("medium quality")
            : q === "low" ? Tr.t("low quality") : q === "x_low" ? Tr.t("very low quality") : "";
    }

    Txt { text: Tr.t("Voice and assistant"); role: "display" }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("These settings are yours only. They do not change the language of the desktop: you can speak to the assistant and get answers in another language.")
    }
    Repeater {
        model: vs.info ? (vs.info.problems || []) : []
        delegate: Txt { required property var modelData; text: modelData; color: Theme.warning; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
    }
    Txt {
        visible: vs.status !== ""
        text: vs.status
        color: vs.statusError ? Theme.danger : Theme.success
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
    }
    // Downloads in progress (from here, the voice card or a skill).
    Repeater {
        model: vs.activeJobs
        delegate: DownloadView {
            required property var modelData
            Layout.fillWidth: true
            job: modelData
        }
    }
    Txt {
        visible: vs.mlist !== null && vs.mlist.available && vs.ask === ""
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("Model downloads are turned off on this computer. Your administrator decides which models are installed.")
    }
    Txt {
        visible: vs.mlist !== null && vs.mlist.available && vs.ask === "admin"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("An administrator's password is needed for downloads on this computer.")
    }

    // Speech language.
    Section { title: Tr.t("Speech language") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("The language you speak to the assistant. Automatic detection needs a multilingual model and is slower and less reliable on short requests.")
    }
    NavFlow {
        Layout.fillWidth: true
        spacing: Theme.s2
        Btn {
            text: Tr.t("System default"); variant: "outline"; focusable: true; e2e: "voice-lang-default"
            checkable: true; active: vs.prefs !== null && !vs.prefs.speech_language
            onClicked: vs.save({ speech_language: "" })
        }
        Btn {
            text: Tr.t("Automatic"); variant: "outline"; focusable: true; e2e: "voice-lang-auto"
            checkable: true; active: vs.prefs !== null && vs.prefs.speech_language === "auto"
            onClicked: vs.chooseLanguage("auto")
        }
        Repeater {
            model: vs.info ? vs.info.languages : []
            delegate: Btn {
                required property var modelData
                text: modelData.native; variant: "outline"; focusable: true; e2e: "voice-lang-" + modelData.tag
                checkable: true; active: vs.prefs !== null && vs.prefs.speech_language === modelData.tag
                onClicked: vs.chooseLanguage(modelData.tag)
            }
        }
    }

    // Push to talk: hold Super+V, or press it to start and again to stop
    // (push_to_talk), and the silence that ends the second way.
    Section { title: Tr.t("Push to talk") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("How Super+V and the panel's microphone button open the microphone. Escape cancels without sending.")
    }
    NavFlow {
        Layout.fillWidth: true
        spacing: Theme.s2
        Btn {
            text: Tr.t("Hold to talk"); variant: "outline"; focusable: true; e2e: "voice-ptt-hold"
            checkable: true; active: vs.eff !== null && vs.eff.push_to_talk !== "toggle"
            onClicked: vs.save({ push_to_talk: "hold" })
        }
        Btn {
            text: Tr.t("Press to start and stop"); variant: "outline"; focusable: true; e2e: "voice-ptt-toggle"
            checkable: true; active: vs.eff !== null && vs.eff.push_to_talk === "toggle"
            onClicked: vs.save({ push_to_talk: "toggle" })
        }
    }
    Txt {
        visible: vs.info !== null && vs.info.key_release === false
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("On niri, Super+V always works as press to start and stop: niri has no key-release bindings. The panel's microphone button follows this setting.")
    }
    Txt {
        visible: vs.eff !== null && vs.eff.push_to_talk === "toggle"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("Stop by itself after a silence, once you have spoken:")
    }
    NavFlow {
        visible: vs.eff !== null && vs.eff.push_to_talk === "toggle"
        Layout.fillWidth: true
        spacing: Theme.s2
        Repeater {
            model: [{ v: "0", ms: 0 }, { v: "1s", ms: 1000 }, { v: "2s", ms: 2000 }, { v: "3s", ms: 3000 }, { v: "5s", ms: 5000 }]
            delegate: Btn {
                required property var modelData
                text: modelData.ms === 0 ? Tr.t("Never") : Tr.t("%1 s").arg(modelData.ms / 1000); variant: "outline"; focusable: true
                e2e: "voice-autostop-" + modelData.v
                checkable: true; active: vs.eff !== null && vs.eff.auto_stop_ms === modelData.ms
                onClicked: vs.save({ auto_stop_silence: modelData.v })
            }
        }
    }

    // Where the words go while a text field has focus (focused_field):
    // dictation into it (the default) or a request to the assistant.
    Section { title: Tr.t("When a text field is focused") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("Super+V can type what you say into the focused field, after you choose Insert, or send it to the assistant. With dictation, the card also offers Ask the assistant instead (Super+Shift+A), and starting with \"assistant\" always asks the assistant.")
    }
    NavFlow {
        Layout.fillWidth: true
        spacing: Theme.s2
        Btn {
            text: Tr.t("Dictate into it"); variant: "outline"; focusable: true; e2e: "voice-field-dictate"
            checkable: true; active: vs.eff !== null && vs.eff.focused_field !== "assistant"
            onClicked: vs.save({ focused_field: "dictate" })
        }
        Btn {
            text: Tr.t("Ask the assistant"); variant: "outline"; focusable: true; e2e: "voice-field-assistant"
            checkable: true; active: vs.eff !== null && vs.eff.focused_field === "assistant"
            onClicked: vs.save({ focused_field: "assistant" })
        }
    }

    // Speech model.
    Section { title: Tr.t("Speech model") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("Turns your speech into text, on this computer. Larger models understand better and take longer. English-only models do not understand other languages.")
    }
    Txt {
        visible: !!vs.speechModelInfo && !vs.speechModelInfo.multilingual && vs.eff !== null && vs.eff.speech_language !== "auto" && vs.base(vs.eff.speech_language) !== "en"
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning
        text: Tr.t("The model in use understands English only. Choose a multilingual model for %1.").arg(vs.eff ? vs.langName(vs.eff.speech_language) : "")
    }
    Btn {
        text: Tr.t("Automatic for my language (%1)").arg(vs.info && vs.info.speech_model_in_use && !(vs.prefs && vs.prefs.speech_model) ? vs.info.speech_model_in_use : (vs.models ? vs.models.default_stt : "")); variant: "outline"; focusable: true; e2e: "voice-model-default"
        checkable: true; active: vs.prefs !== null && !vs.prefs.speech_model
        onClicked: vs.save({ speech_model: "" })
    }
    Repeater {
        model: vs.models ? (vs.models.stt || []) : []
        delegate: RowLayout {
            required property var modelData
            Layout.fillWidth: true
            spacing: Theme.s3
            Btn {
                text: modelData.name; variant: "outline"; focusable: modelData.allowed; e2e: "voice-model-" + modelData.name
                opacity: modelData.allowed ? 1 : 0.5
                checkable: true; active: vs.prefs !== null && vs.prefs.speech_model === modelData.name
                onClicked: if (modelData.allowed) vs.save({ speech_model: modelData.name })
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
                text: (modelData.multilingual ? Tr.t("%1 MB, multilingual").arg(modelData.size_mb) : Tr.t("%1 MB, English only").arg(modelData.size_mb)) +
                      (modelData.allowed ? "" : " " + Tr.t("(not allowed by your administrator)"))
            }
        }
    }
    Txt {
        visible: vs.models !== null && (vs.models.stt || []).length === 0
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("No speech model is on this computer yet. Download one below, or hold Super+V: the voice card offers the one for your language.")
    }
    Txt {
        visible: vs.info !== null && vs.info.speech_model_in_use !== undefined && !vs.info.speech_model_ready
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning
        text: vs.info ? Tr.t("Voice needs %1, which is not downloaded yet.").arg(vs.info.speech_model_in_use) : ""
    }
    // Every speech model of the manifest: download or remove with one click.
    Txt {
        visible: vs.speechCatalog.length > 0
        text: Tr.t("Speech models you can download")
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
    Repeater {
        model: vs.speechCatalog
        delegate: RowLayout {
            required property var modelData
            readonly property var job: vs.jobOf("voice", modelData.name)
            Layout.fillWidth: true
            spacing: Theme.s3
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"
                text: modelData.name + "  " + vs.sizeText(modelData.size) + ", " +
                      (modelData.name.indexOf(".en") >= 0 ? Tr.t("English only") : Tr.t("multilingual")) + ", " +
                      (parent.job ? Tr.t("downloading") : (modelData.present ? Tr.t("on this computer") : Tr.t("not downloaded")))
            }
            Btn {
                visible: vs.canDownload && !modelData.present && !parent.job
                text: Tr.t("Download"); icon: "download"; variant: "outline"; focusable: true; e2e: "voice-download-" + modelData.name
                onClicked: vs.download("voice", modelData.name)
            }
            Btn {
                visible: vs.canDownload && modelData.present && !parent.job
                text: Tr.t("Remove"); variant: "outline"; focusable: true; e2e: "voice-remove-" + modelData.name
                onClicked: vs.remove("voice", modelData.name)
            }
        }
    }

    // Words to expect: the person's own names and products, added to the
    // speech recognizer's short vocabulary (with Basalt's names and the
    // installed apps'), so a name it does not know is not replaced by a
    // common one ("Basalt" heard as "Amazon").
    Section { title: Tr.t("Words to expect") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("Names and words the speech recognizer should know, separated by commas: people, products, places. Basalt's own names and your apps' names are already in. Keep the list short: a long one makes recognition worse.")
    }
    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.s2
        Field {
            id: wordsField
            Layout.fillWidth: true
            e2e: "voice-words"
            accessibleName: Tr.t("Words to expect")
            placeholder: Tr.t("For example: Ana Lima, Criciúma")
            text: vs.prefs && vs.prefs.words ? vs.prefs.words.join(", ") : ""
            onAccepted: vs.saveWords()
        }
        Btn {
            text: Tr.t("Save words"); variant: "outline"; focusable: true; e2e: "voice-words-save"
            onClicked: vs.saveWords()
        }
    }
    function saveWords() {
        const seen = {};
        const words = wordsField.text.split(",").map(w => w.trim().replace(/\s+/g, " "))
            .filter(w => w !== "" && !seen[w.toLowerCase()] && (seen[w.toLowerCase()] = true));
        save({ words: words }, Tr.t("Saved. The speech recognizer expects these words from your next request."));
    }

    // Answer language.
    Section { title: Tr.t("Answer language") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: vs.eff ? Tr.t("The assistant answers in %1.").arg(vs.langName(vs.eff.answer_language)) : ""
    }
    NavFlow {
        Layout.fillWidth: true
        spacing: Theme.s2
        Btn {
            text: Tr.t("Same as speech"); variant: "outline"; focusable: true; e2e: "answer-lang-same"
            checkable: true; active: vs.prefs !== null && !vs.prefs.answer_language
            onClicked: vs.save({ answer_language: "" })
        }
        Repeater {
            model: vs.info ? vs.info.languages : []
            delegate: Btn {
                required property var modelData
                text: modelData.native; variant: "outline"; focusable: true; e2e: "answer-lang-" + modelData.tag
                checkable: true; active: vs.prefs !== null && vs.prefs.answer_language === modelData.tag
                onClicked: vs.save({ answer_language: modelData.tag })
            }
        }
    }

    // Spoken answers and the voice.
    Section { title: Tr.t("Spoken answers") }
    NavRow {
        spacing: Theme.s2
        Btn { text: Tr.t("On"); variant: "outline"; focusable: true; e2e: "spoken-on"; checkable: true; active: vs.prefs !== null && vs.prefs.spoken !== "no"; onClicked: vs.save({ spoken: "yes" }) }
        Btn { text: Tr.t("Off"); variant: "outline"; focusable: true; e2e: "spoken-off"; checkable: true; active: vs.prefs !== null && vs.prefs.spoken === "no"; onClicked: vs.save({ spoken: "no" }) }
    }
    Txt {
        visible: vs.eff !== null && vs.answerVoices.length === 0
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        // The one place that says answers are not spoken (the voice card
        // stays quiet on a desktop without any voice).
        text: !vs.eff ? ""
            : (vs.models && !vs.models.tts) ? Tr.t("No speech synthesizer is installed on this computer yet, so answers are shown, not spoken.")
            : Tr.t("No voice for %1 is installed: answers in it are shown, not spoken.").arg(vs.langName(vs.eff.answer_language))
    }
    // What the catalog has for the answer language when no voice speaks it.
    Txt {
        visible: vs.eff !== null && vs.answerVoices.length === 0 && !!vs.vlist && !!vs.vlist.coverage
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: !vs.vlist || !vs.vlist.coverage ? ""
            : vs.vlist.coverage.count === 0 ? Tr.t("The public voice catalog has no voice for %1 yet.").arg(vs.vlist.answer_language_name)
            : Tr.n("The public voice catalog has %1 voice for %2: %3.", "The public voice catalog has %1 voices for %2: %3.", vs.vlist.coverage.count)
                .arg(vs.vlist.coverage.count).arg(vs.vlist.answer_language_name).arg(vs.vlist.coverage.voices.join(", "))
    }
    NavFlow {
        visible: vs.answerVoices.length > 0
        Layout.fillWidth: true
        spacing: Theme.s2
        Repeater {
            model: vs.answerVoices
            delegate: Btn {
                required property var modelData
                text: modelData.name; variant: "outline"; focusable: modelData.allowed; e2e: "voice-" + modelData.name
                opacity: modelData.allowed ? 1 : 0.5
                checkable: true; active: vs.info !== null && vs.info.voice === modelData.name
                onClicked: {
                    if (!modelData.allowed) return;
                    const v = {}; v[vs.base(vs.eff.answer_language)] = modelData.name;
                    vs.save({ voices: Object.assign({}, vs.prefs ? vs.prefs.voices : {}, v) });
                }
            }
        }
    }

    // Voices: every installed voice, its language, quality, size, source
    // and license; Use (for its language), Test and, for a voice the person
    // added, Remove.
    Section { title: Tr.t("Voices") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("A voice speaks the answers in its own language, on this computer. Voices installed for everyone come with a license that lets Basalt offer them; a voice you add is yours only, in your own folder.")
    }
    Repeater {
        model: vs.vlist ? (vs.vlist.installed || []) : []
        delegate: ColumnLayout {
            required property var modelData
            Layout.fillWidth: true
            spacing: Theme.s1
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.s3
                Txt {
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: Tr.t("%1: %2, %3, %4 MB, %5").arg(modelData.name).arg(modelData.lang_name).arg(vs.qualityText(modelData.quality) || "-")
                        .arg(modelData.size_mb).arg(vs.sourceText(modelData.source)) + (modelData.in_use ? " " + Tr.t("(in use)") : "") +
                        (modelData.allowed ? "" : " " + Tr.t("(not allowed by your administrator)"))
                }
                Btn {
                    text: Tr.t("Use"); variant: "outline"; focusable: modelData.allowed && !modelData.in_use; e2e: "voice-use-" + modelData.name
                    visible: modelData.allowed; checkable: true; active: modelData.in_use
                    accessibleName: Tr.t("Use %1 for %2").arg(modelData.name).arg(modelData.lang_name)
                    onClicked: if (!modelData.in_use) vs.useVoice(modelData)
                }
                Btn {
                    text: Tr.t("Test"); icon: "speaker"; variant: "outline"; focusable: true; e2e: "voice-test-" + modelData.name
                    visible: modelData.allowed && !!vs.vlist && vs.vlist.tts
                    accessibleName: Tr.t("Test %1").arg(modelData.name)
                    onClicked: vs.testVoice(modelData.name)
                }
                Btn {
                    text: Tr.t("Remove"); variant: "outline"; focusable: true; e2e: "voice-remove-" + modelData.name
                    visible: modelData.removable
                    accessibleName: Tr.t("Remove %1").arg(modelData.name)
                    onClicked: vs.removeVoice(modelData.name)
                }
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"
                color: modelData.license.restricted ? Theme.warning : Theme.textMuted
                // A publisher's own words are shown as written and said to
                // be theirs (they exist in one language only).
                text: (modelData.license.terms ? (modelData.license.published ? Tr.t("License, as its publisher wrote it: %1") : Tr.t("License: %1")).arg(modelData.license.terms)
                          + (/[.!?)]$/.test(modelData.license.terms) ? "" : ".") : "") +
                      ((modelData.license.notes || []).length ? " " + modelData.license.notes.join(" ") : "")
                visible: text !== ""
            }
        }
    }
    Txt {
        visible: !!vs.vlist && (vs.vlist.installed || []).length === 0
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted
        text: Tr.t("No voice is installed yet.")
    }
    // The person's catalog downloads: progress, Cancel, and why one failed.
    Repeater {
        model: vs.voiceJobs
        delegate: RowLayout {
            required property var modelData
            Layout.fillWidth: true
            spacing: Theme.s3
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"
                color: modelData.state === "failed" ? Theme.danger : Theme.textMuted
                text: modelData.state === "waiting" ? Tr.t("%1: waiting for the network; it goes on by itself when the computer is back online.").arg(modelData.name)
                    : modelData.state === "failed" ? Tr.t("%1 was not installed (%2).").arg(modelData.name).arg(modelData.message || modelData.error)
                    : modelData.state === "verifying" ? Tr.t("%1: checking the files.").arg(modelData.name)
                    : Tr.t("%1: %2 of %3 downloaded.").arg(modelData.name).arg(vs.sizeText(modelData.bytes)).arg(vs.sizeText(modelData.total))
            }
            Btn {
                visible: modelData.state !== "failed"
                text: Tr.t("Cancel"); variant: "outline"; focusable: true; e2e: "voice-cancel-" + modelData.key
                onClicked: Bus.voicesCancel(modelData.key)
            }
            Btn {
                visible: modelData.state === "failed"
                text: Tr.t("Try again"); variant: "outline"; focusable: true; e2e: "voice-retry-" + modelData.key
                onClicked: vs.addVoice(modelData.key)
            }
        }
    }
    Btn {
        visible: !vs.adding
        text: Tr.t("Add a voice"); icon: "download"; variant: "outline"; focusable: true; e2e: "voice-add"
        onClicked: vs.openAdd()
    }

    // ---- Add a voice
    ColumnLayout {
        visible: vs.adding
        Layout.fillWidth: true
        spacing: Theme.s3
        RowLayout {
            Layout.fillWidth: true
            Txt { text: Tr.t("Add a voice"); role: "large"; font.weight: Font.DemiBold; Layout.fillWidth: true }
            Btn { text: Tr.t("Close"); variant: "outline"; focusable: true; e2e: "voice-add-close"; onClicked: { vs.adding = false; vs.pick = null; } }
        }
        // Voices for everyone: basalt-voice's manifest, with one click.
        Txt {
            visible: vs.manifestVoices.length > 0
            text: Tr.t("For everyone on this computer"); font.weight: Font.DemiBold
        }
        Repeater {
            model: vs.manifestVoices
            delegate: RowLayout {
                required property var modelData
                readonly property var job: vs.jobOf("voice", modelData.name.toLowerCase())
                Layout.fillWidth: true
                spacing: Theme.s3
                Txt {
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"
                    text: Tr.t("%1, %2, %3").arg(modelData.name).arg(vs.sizeText(modelData.size))
                        .arg(modelData.license === "cc0-data" ? Tr.t("trained on CC0 data") : Tr.t("trained on public-domain data")) +
                        (parent.job ? ", " + Tr.t("downloading") : "")
                }
                Btn {
                    visible: vs.canDownload && !parent.job
                    text: Tr.t("Download"); icon: "download"; variant: "outline"; focusable: true; e2e: "voice-system-" + modelData.name
                    onClicked: vs.download("voice", modelData.name.toLowerCase())
                }
            }
        }
        // A voice of your choice: the public Piper catalog, by language.
        Txt { text: Tr.t("A voice of your choice, for you only"); font.weight: Font.DemiBold }
        Txt {
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
            text: Tr.t("From the public Piper voice catalog (revision %1). Before the download you see the voice's license as its publisher wrote it. The voice is saved in your own folder, only you use it, and Basalt does not share it.")
                .arg(vs.vcat ? vs.vcat.revision.substring(0, 7) : "")
        }
        Txt {
            visible: !!vs.vcat && !vs.vcat.can_download
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.warning; role: "small"
            text: vs.vcat ? (vs.vcat.download_note || "") : ""
        }
        NavFlow {
            Layout.fillWidth: true
            spacing: Theme.s2
            Repeater {
                model: vs.vcat ? (vs.vcat.languages || []) : []
                delegate: Btn {
                    required property var modelData
                    text: Tr.t("%1 (%2)").arg(modelData.name).arg(modelData.voices); variant: "outline"; focusable: true
                    e2e: "voice-catalog-lang-" + modelData.tag
                    checkable: true; active: !!vs.vcat && vs.vcat.lang === modelData.tag
                    onClicked: vs.loadCatalog(modelData.tag)
                }
            }
        }
        Repeater {
            model: vs.vcat && !vs.pick ? (vs.vcat.voices || []) : []
            delegate: RowLayout {
                required property var modelData
                Layout.fillWidth: true
                spacing: Theme.s3
                Txt {
                    Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"
                    color: modelData.license.restricted ? Theme.warning : Theme.text
                    text: Tr.t("%1 (%2), %3, %4. License as published: %5").arg(modelData.speaker).arg(modelData.lang).arg(vs.qualityText(modelData.quality))
                        .arg(vs.sizeText(modelData.size)).arg(modelData.license.terms || Tr.t("not stated"))
                }
                Txt { visible: modelData.installed; text: Tr.t("installed"); role: "small"; color: Theme.textMuted }
                Btn {
                    visible: !modelData.installed && !!vs.vcat && vs.vcat.can_download
                    text: Tr.t("Choose"); variant: "outline"; focusable: true; e2e: "voice-choose-" + modelData.name
                    accessibleName: Tr.t("Choose %1").arg(modelData.key)
                    onClicked: vs.pick = modelData
                }
            }
        }
        // The confirmation sheet: the license as published, in plain words
        // when it restricts use, the size and host; the person confirms.
        ColumnLayout {
            visible: vs.pick !== null
            Layout.fillWidth: true
            spacing: Theme.s2
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; font.weight: Font.DemiBold
                text: vs.pick ? Tr.t("Download the voice %1 for you?").arg(vs.pick.key) : ""
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone
                text: vs.pick ? Tr.t("License as published: %1").arg(vs.pick.license.terms || Tr.t("not stated")) : ""
            }
            Repeater {
                model: vs.pick ? (vs.pick.license.notes || []) : []
                delegate: Txt { required property var modelData; text: modelData; color: Theme.warning; Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone }
            }
            Txt {
                visible: !!vs.pick && !!vs.pick.license.dataset
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
                text: vs.pick ? Tr.t("Dataset: %1").arg(vs.pick.license.dataset) : ""
            }
            Txt {
                visible: !!vs.pick && !!vs.pick.license.training
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
                text: vs.pick ? Tr.t("Training: %1").arg(vs.pick.license.training) : ""
            }
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"; color: Theme.textMuted
                text: vs.pick ? Tr.t("%1 from %2, checked against the catalog's size and checksum, saved in %3. Only you can use it; Basalt does not share it. A voice file is read by the speech synthesizer, which runs without network and without access to your other files.")
                    .arg(vs.sizeText(vs.pick.size)).arg(vs.pick.host).arg(vs.vlist ? vs.vlist.dir : "") : ""
            }
            NavRow {
                spacing: Theme.s2
                Btn { text: Tr.t("Download for me"); icon: "download"; variant: "primary"; focusable: true; e2e: "voice-confirm"; onClicked: vs.addVoice(vs.pick.key) }
                Btn { text: Tr.t("Cancel"); variant: "outline"; focusable: true; e2e: "voice-confirm-cancel"; onClicked: vs.pick = null }
            }
        }
        // A voice file the person already has.
        Txt { text: Tr.t("A voice file you have"); font.weight: Font.DemiBold }
        Txt {
            Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
            text: Tr.t("The path of a Piper voice (.onnx), with its settings file (.onnx.json) next to it. It is copied into your voices folder. Basalt does not know the license of a file you bring: use a voice you may use.")
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.s2
            Field {
                id: voiceFile
                Layout.fillWidth: true
                e2e: "voice-file"
                accessibleName: Tr.t("Voice file")
                placeholder: Tr.t("For example: ~/Downloads/pt_BR-voice-medium.onnx")
                onAccepted: vs.importVoice(voiceFile.text.trim())
            }
            Btn {
                text: Tr.t("Add this file"); variant: "outline"; focusable: true; e2e: "voice-file-add"
                onClicked: vs.importVoice(voiceFile.text.trim())
            }
        }
    }

    // Language model.
    Section { title: Tr.t("Language model") }
    Txt {
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("The model that understands your requests and writes the summaries. Your administrator decides which ones you may choose.")
    }
    Btn {
        text: vs.info && vs.info.local ? Tr.t("Local model on this computer") : Tr.t("Local model (none configured: fixed phrases only)")
        variant: "outline"; focusable: true; e2e: "model-local"
        checkable: true; active: vs.eff !== null && vs.eff.model === "local"
        onClicked: vs.save({ model: "local" })
    }
    Repeater {
        model: vs.info && vs.info.policy ? (vs.info.policy.remotes || []) : []
        delegate: Btn {
            required property var modelData
            readonly property bool usable: vs.info.policy.allow_remote && vs.prefs && vs.prefs.allow_remote
            text: Tr.t("Remote: %1").arg(modelData.label); variant: "outline"; focusable: usable; e2e: "model-" + modelData.name
            opacity: usable ? 1 : 0.5
            checkable: true; active: vs.eff !== null && vs.eff.model === modelData.name
            onClicked: if (usable) vs.save({ model: modelData.name })
        }
    }
    // The assistant's local model: one click to download the one that
    // fits this computer, or to remove a downloaded one.
    Txt {
        visible: vs.mlist !== null && vs.mlist.llm && !!vs.catalog.recommended && !vs.catalog.recommended.present && vs.llmInstalled.length === 0
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: vs.catalog.recommended ? Tr.t("The local model that fits this computer is %1 (%2). It runs on this computer: what you ask stays here.").arg(vs.catalog.recommended.name).arg(vs.sizeText(vs.catalog.recommended.size)) : ""
    }
    Btn {
        visible: vs.canDownload && vs.mlist.llm && !!vs.catalog.recommended && !vs.catalog.recommended.present && vs.llmInstalled.length === 0 && !vs.jobOf("llm", "recommended")
        text: Tr.t("Download the local model"); icon: "download"; variant: "outline"; focusable: true; e2e: "llm-download"
        onClicked: vs.download("llm", "recommended")
    }
    Repeater {
        model: vs.llmInstalled
        delegate: RowLayout {
            required property var modelData
            Layout.fillWidth: true
            spacing: Theme.s3
            Txt {
                Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; role: "small"
                text: Tr.t("%1 (%2), on this computer").arg(modelData.name).arg(vs.sizeText(modelData.size))
            }
            Btn {
                visible: vs.canDownload
                text: Tr.t("Remove"); variant: "outline"; focusable: true; e2e: "llm-remove-" + modelData.name
                onClicked: vs.remove("llm", modelData.name)
            }
        }
    }
    Txt {
        visible: vs.info !== null && vs.info.policy && !vs.info.policy.allow_remote
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("Your administrator does not allow remote models on this computer.")
    }
    Row {
        visible: vs.info !== null && vs.info.policy && vs.info.policy.allow_remote && (vs.info.policy.remotes || []).length > 0
        spacing: Theme.s2
        Btn {
            text: vs.prefs && vs.prefs.allow_remote ? Tr.t("Allow a remote model: on") : Tr.t("Allow a remote model: off")
            variant: "outline"; focusable: true; e2e: "model-allow-remote"
            checkable: true; active: vs.prefs !== null && vs.prefs.allow_remote
            onClicked: vs.save(vs.prefs.allow_remote ? { allow_remote: false, model: "local" } : { allow_remote: true })
        }
    }
    Txt {
        visible: vs.info !== null && vs.info.policy && vs.info.policy.allow_remote
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: Tr.t("A remote model receives your requests and the text the assistant reads for you (files, messages, pages). Each answer says which model wrote it.")
    }
    Txt {
        visible: vs.info !== null
        Layout.fillWidth: true; wrapMode: Text.Wrap; elide: Text.ElideNone; color: Theme.textMuted; role: "small"
        text: vs.info ? Tr.t("Saved in %1.").arg(vs.info.path) : ""
    }

    component Section: Txt {
        property string title
        text: title
        role: "large"
        font.weight: Font.DemiBold
        topPadding: Theme.s2
    }
}
