import QtQuick
import Quickshell

// Settings, Voice, the Voices section (VoiceSettings.qml), offscreen, with
// the daemon's answers set by hand: every installed voice with its source
// and license, Remove only on a voice the person added, what the catalog
// has for a language without a voice, and the sheet that shows a catalog
// voice's license before Download for me. Run by scripts/qml-test.sh.
ShellRoot {
    id: root
    property int fails: 0

    function check(ok, what) {
        console.warn((ok ? "PASS " : "FAIL ") + what);
        if (!ok) fails++;
    }
    // every item under it, depth first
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
    function button(e2e) { return all(page).find(x => x.e2e === e2e && x.clicked !== undefined) || null; }
    function texts() { return all(page).filter(x => x.text !== undefined && typeof x.text === "string" && shown(x)).map(x => x.text); }
    function hasText(part) { return texts().some(t => t.indexOf(part) >= 0); }

    Item {
        width: 900; height: 4000
        VoiceSettings { id: page; width: 900; visible: true }
    }

    readonly property var restricted: ({ key: "en_GB-alan-medium", name: "en_GB-alan-medium", speaker: "alan", lang: "en-GB", quality: "medium",
        size: 63000000, installed: false, host: "huggingface.co",
        license: { terms: "All rights reserved. Not licensed for commercial use.", dataset: "https://example.org/apope",
                   training: "Finetuned from the rdh base model.", restrictions: ["all-rights-reserved", "non-commercial"], restricted: true,
                   notes: ["The publisher says: all rights reserved. The model card grants no license to use this voice.", "The publisher says: not for commercial use."] } })

    readonly property var script: [
        [0, () => {
            page.vlist = { tts: true, personal_voices: true, can_download: true, dir: "/home/p/.local/share/basalt/voices",
                answer_language: "pt-BR", answer_language_name: "Português (Brasil)", jobs: [],
                installed: [
                    { name: "en_US-ljspeech-medium", lang: "en-US", lang_name: "English (US)", quality: "medium", size_mb: 64, source: "system",
                      allowed: true, removable: false, in_use: true, license: { terms: "Trained on public-domain data", notes: [], restricted: false } },
                    { name: "pt_BR-faber-medium", lang: "pt-BR", lang_name: "Português (Brasil)", quality: "medium", size_mb: 64, source: "catalog",
                      allowed: true, removable: true, in_use: false,
                      license: { terms: "CC0", published: true, restricted: false, notes: ["It was fine-tuned from the hifi_tts_92 voice, whose data (Hi-Fi TTS) is CC BY 4.0: attribution required."] } }
                ] };
        }],
        [300, () => {
            check(hasText("en_US-ljspeech-medium") && hasText("installed for everyone"), "a voice for everyone is listed with its source");
            check(hasText("added by you from the catalog") && hasText("License, as its publisher wrote it: CC0"), "a voice the person added: source and the license as its publisher wrote it");
            check(hasText("License: Trained on public-domain data"), "a voice for everyone: Basalt's own words for its license");
            const rmSys = button("voice-remove-en_US-ljspeech-medium"), rmMine = button("voice-remove-pt_BR-faber-medium");
            check(rmSys !== null && !rmSys.visible, "no Remove on a voice for everyone");
            check(rmMine !== null && rmMine.visible && rmMine.focusable, "Remove on the person's voice, reachable with Tab");
            check(button("voice-test-pt_BR-faber-medium") && button("voice-test-pt_BR-faber-medium").visible, "Test on each voice");
            check(button("voice-add") && button("voice-add").visible, "Add a voice");
        }],
        [0, () => {
            page.adding = true;
            page.vcat = { lang: "en-GB", revision: "0e65c26a78e9a841beb05f417d0240aca74d38cb", repo: "rhasspy/piper-voices", can_download: true,
                          languages: [{ tag: "en-GB", name: "English (Great Britain)", voices: 1 }], voices: [root.restricted] };
        }],
        [300, () => {
            check(hasText("revision 0e65c26"), "the catalog's revision is said");
            check(button("voice-choose-en_GB-alan-medium") && button("voice-choose-en_GB-alan-medium").visible, "Choose a catalog voice");
            check(!button("voice-confirm").visible || !shown(button("voice-confirm")), "no Download before a voice is chosen");
            button("voice-choose-en_GB-alan-medium").clicked();
        }],
        [300, () => {
            check(hasText("Download the voice en_GB-alan-medium for you?"), "the sheet names the voice");
            check(hasText("License as published: All rights reserved. Not licensed for commercial use."), "the license as published");
            check(hasText("The publisher says: not for commercial use."), "the restriction in plain words");
            check(hasText("/home/p/.local/share/basalt/voices"), "where it is saved");
            const ok = button("voice-confirm");
            check(ok && shown(ok) && ok.focusable, "Download for me, reachable with Tab");
            button("voice-confirm-cancel").clicked();
        }],
        [300, () => {
            check(page.pick === null, "Cancel closes the sheet");
            // A language without a voice: what the catalog has for it.
            page.vlist = Object.assign({}, page.vlist, { installed: [], coverage: { lang: "pt-BR", count: 2, voices: ["cadu (pt-BR, medium)", "jeff (pt-BR, medium)"] } });
        }],
        [300, () => {
            check(hasText("No voice is installed yet."), "no voice installed");
        }],
    ]
    property int step: 0
    Timer {
        id: t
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
