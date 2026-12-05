import QtQuick
import Quickshell
import Quickshell.Io

// Settings, Voice in one language (VoiceSettings.qml), offscreen: the page
// with its Voices list, the Add a voice panel and the catalog voice's
// sheet, drawn with the desktop in English and then in Brazilian
// Portuguese (the real catalog, locale/pt_BR.json), and the daemon's data
// as it sends it for that desktop. Fails on any shown text of the other
// language where the catalog has a translation (the owner's report: an
// English page with "Licença: Treinada com dados CC0"). A publisher's own
// words (a catalog voice's license) are shown as published and said to be
// theirs. Run by scripts/qml-test.sh.
ShellRoot {
    id: root
    property int fails: 0

    function check(ok, what) {
        console.warn((ok ? "PASS " : "FAIL ") + what);
        if (!ok) fails++;
    }
    function all(item, out) {
        out = out || [];
        for (let i = 0; i < item.children.length; i++) {
            out.push(item.children[i]);
            all(item.children[i], out);
        }
        return out;
    }
    function shown(item) {
        for (let p = item; p; p = p.parent) if (!p.visible) return false;
        return true;
    }
    function texts() { return all(page).filter(x => x.text !== undefined && typeof x.text === "string" && x.text !== "" && shown(x)).map(x => x.text); }

    FileView { id: ptFile; path: (Quickshell.env("BASALT_TEST_LOCALE_DIR") || "/nonexistent") + "/pt_BR.json"; blockLoading: true; printErrors: false }
    readonly property var pt: { try { return JSON.parse(ptFile.text() || "{}"); } catch (e) { return {}; } }

    // A message of the catalog as a pattern: placeholders match anything.
    function pattern(msg) {
        const parts = msg.split(/%(?:\d+|[sdvqf])/);
        const fixed = parts.join("").replace(/[^A-Za-zÀ-ÿ]/g, "").length;
        if (parts.length === 1) return msg.split(/\s+/).length >= 3 ? { contains: msg } : (msg.split(/\s+/).length >= 2 ? { equals: msg } : null);
        if (fixed < 12) return null;
        const esc = s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        return { re: new RegExp("^" + parts.map(esc).join("[\\s\\S]*") + "$") };
    }
    // The shown texts of the other language: for an English desktop the
    // Portuguese translations, for a Portuguese one the English messages
    // that have a different translation.
    function wrongLanguage(ptDesktop) {
        const bad = [];
        const shownTexts = texts();
        for (const id in root.pt) {
            const tr = root.pt[id];
            if (!tr || !tr[0] || tr[0] === id) continue;
            const p = pattern(ptDesktop ? id : tr[0]);
            if (!p) continue;
            for (const s of shownTexts) {
                if ((p.contains && s.indexOf(p.contains) >= 0) || (p.equals && s === p.equals) || (p.re && p.re.test(s))) bad.push(s + "  <-  " + id);
            }
        }
        return bad;
    }

    Item {
        width: 900; height: 6000
        VoiceSettings { id: page; width: 900; visible: true }
    }

    // What the daemon sends: Basalt's own sentences in the desktop's
    // language, the publisher's words as published.
    function data(ptDesktop) {
        const t = s => ptDesktop && root.pt[s] ? root.pt[s][0] : s;
        page.info = { prefs: { speech_language: "pt-BR", answer_language: "", spoken: "yes", voices: {}, words: [] },
            effective: { speech_language: "pt-BR", answer_language: "pt-BR", spoken: true, model: "local", push_to_talk: "hold", auto_stop_ms: 2000, focused_field: "dictate" },
            models: { stt: [{ name: "ggml-small-q5_1", size_mb: 190, multilingual: true, allowed: true }], voices: [{ name: "en_US-ljspeech-medium", lang: "en-US", allowed: true }], tts: true, default_stt: "ggml-small-q5_1" },
            languages: [{ tag: "en-US", native: "English (United States)" }, { tag: "pt-BR", native: "Português (Brasil)" }],
            problems: [t("Your administrator does not allow remote models on this computer.")],
            policy: { allow_remote: false, remotes: [] }, local: true, voice: "", key_release: true, path: "/home/p/.config/basalt/voice-and-assistant.conf",
            speech_model_in_use: "ggml-small-q5_1", speech_model_ready: true };
        page.vlist = { tts: true, personal_voices: true, can_download: false, download_note: t("Voice downloads are not available."),
            dir: "/home/p/.local/share/basalt/voices", answer_language: "pt-BR", answer_language_name: "Português (Brasil)", jobs: [],
            installed: [
                { name: "en_US-ljspeech-medium", lang: "en-US", lang_name: "English (United States)", quality: "medium", size_mb: 64, source: "system",
                  allowed: true, removable: false, in_use: true, license: { terms: t("Trained on CC0 data (public domain dedication)"), published: false, notes: [], restricted: false } },
                { name: "pt_BR-faber-medium", lang: "pt-BR", lang_name: "Português (Brasil)", quality: "medium", size_mb: 64, source: "catalog",
                  allowed: true, removable: true, in_use: false,
                  license: { terms: "CC0", published: true, restricted: false, notes: [t("The data's license asks for attribution: name its source if you share what this voice says.")] } }
            ] };
        page.adding = true;
        page.vcat = { lang: "en-GB", revision: "0e65c26a78e9a841beb05f417d0240aca74d38cb", repo: "rhasspy/piper-voices", can_download: true, download_note: "",
            languages: [{ tag: "en-GB", name: "English (Great Britain)", voices: 1 }, { tag: "pt-BR", name: "Português (Brasil)", voices: 2 }],
            voices: [{ key: "en_GB-alan-medium", name: "en_GB-alan-medium", speaker: "alan", lang: "en-GB", quality: "medium", size: 63000000, installed: false, host: "huggingface.co",
                license: { terms: "All rights reserved. Not licensed for commercial use.", published: true, dataset: "https://example.org/apope", training: "Finetuned from the rdh base model.",
                           restrictions: ["non-commercial"], restricted: true, notes: [t("The publisher says: not for commercial use.")] } }] };
        page.pick = null;
    }
    // The publisher's text is the one English text allowed on a
    // Portuguese page; it is never in the catalog, so it never matches.
    readonly property var script: [
        [0, () => { check(Object.keys(root.pt).length > 1000, "the pt_BR catalog is loaded (" + Object.keys(root.pt).length + " messages)"); Bus.uiCatalog = ({}); data(false); }],
        [300, () => {
            const bad = wrongLanguage(false);
            check(bad.length === 0, "English desktop: no Portuguese on the page" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            check(texts().some(s => s.indexOf("License: Trained on CC0 data") === 0), "a system voice's license in Basalt's words");
            check(texts().some(s => s.indexOf("License, as its publisher wrote it: CC0") === 0), "a catalog voice's license marked as the publisher's");
            check(texts().some(s => s === "Dictate into it") && texts().some(s => s === "Ask the assistant"), "the focused field setting");
            page.pick = page.vcat.voices[0];
        }],
        [300, () => {
            const bad = wrongLanguage(false);
            check(bad.length === 0, "English desktop, the voice's sheet: no Portuguese" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            Bus.uiCatalog = root.pt; data(true);
        }],
        [300, () => {
            const bad = wrongLanguage(true);
            check(bad.length === 0, "Portuguese desktop: no English with a translation on the page" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            check(texts().some(s => s.indexOf("Licença: Treinada com dados CC0") === 0), "a system voice's license in Portuguese");
            check(texts().some(s => s.indexOf("All rights reserved. Not licensed for commercial use.") >= 0 && s.indexOf("idioma original") >= 0),
                  "the publisher's license as published, said to be in its own language");
            page.pick = page.vcat.voices[0];
        }],
        [300, () => {
            const bad = wrongLanguage(true);
            check(bad.length === 0, "Portuguese desktop, the voice's sheet: no English with a translation" + (bad.length ? ": " + bad.slice(0, 5).join(" | ") : ""));
            Bus.uiCatalog = ({});
        }],
    ]
    property int step: 0
    Timer {
        interval: 50
        running: true
        onTriggered: {
            if (root.step >= root.script.length) {
                console.warn(root.fails === 0 ? "DONE ok" : "DONE failed");
                Qt.quit();
                return;
            }
            const s = root.script[root.step];
            root.step++;
            interval = Math.max(1, s[0]);
            s[1]();
            start();
        }
    }
}
