import QtQuick
import Quickshell

// Screenshots of Settings, Voice, the Voices section, offscreen, with the
// daemon's answers as the lab VM gave them (lab/voice/tests/voices-test.sh):
// the installed voices, then the license sheet of a catalog voice.
//   cp -r shell /tmp/q/ && cp lab/voice/voices-shot/voices-shot.qml /tmp/q/shell/
//   QT_QPA_PLATFORM=offscreen quickshell -p /tmp/q/shell/voices-shot.qml   (writes /tmp/q/voices-*.png)
ShellRoot {
    id: root
    readonly property string out: Quickshell.env("SHOT_DIR") || "/tmp/q"
    readonly property var faber: ({ key: "pt_BR-faber-medium", name: "pt_BR-faber-medium", speaker: "faber", lang: "pt-BR", quality: "medium",
        size: 63228241, installed: false, host: "huggingface.co",
        license: { terms: "CC0", dataset: "https://github.com/OHF-Voice/voice-datasets", restricted: false, restrictions: ["base-hifi-tts"],
                   training: "Finetuned from the U.S. English hifi_tts_92 base model (medium quality; the voice of Cori Samuel, Hi-Fi TTS reader 92), with MRD and SDP.",
                   notes: ["It was fine-tuned from the hifi_tts_92 voice, whose data (Hi-Fi TTS) is CC BY 4.0: attribution required."] } })
    // grabToImage needs a window: a floating one, offscreen.
    FloatingWindow {
        implicitWidth: 980; implicitHeight: 1100
        color: Theme.surface
        Rectangle {
            id: frame
            anchors.fill: parent
            color: Theme.surface
            Flickable {
                id: fl
                anchors.fill: parent; anchors.margins: 24
                contentHeight: page.implicitHeight
                VoiceSettings { id: page; width: parent.width; visible: true }
            }
        }
    }
    function shot(name, y) {
        fl.contentY = y;
        frame.grabToImage(r => r.saveToFile(root.out + "/" + name));
    }
    readonly property var script: [
        [0, () => {
            page.vlist = { tts: true, personal_voices: true, can_download: true, dir: "/home/ana/.local/share/basalt/voices",
                answer_language: "pt-BR", answer_language_name: "Português (Brasil)", jobs: [],
                installed: [
                    { name: "en_US-ljspeech-medium", lang: "en-US", lang_name: "English (US)", quality: "medium", size_mb: 64, source: "system",
                      allowed: true, removable: false, in_use: true, license: { terms: "Trained on public-domain data", notes: [], restricted: false } },
                    { name: "pt_BR-cadu-medium", lang: "pt-BR", lang_name: "Português (Brasil)", quality: "medium", size_mb: 64, source: "system",
                      allowed: true, removable: false, in_use: false, license: { terms: "Trained on CC0 data (public domain dedication)", notes: [], restricted: false } },
                    { name: "pt_BR-faber-medium", lang: "pt-BR", lang_name: "Português (Brasil)", quality: "medium", size_mb: 64, source: "catalog",
                      allowed: true, removable: true, in_use: true, license: root.faber.license }
                ] };
        }],
        [600, () => {
            const sec = page.children.find(x => x.text === "Voices");
            root.shot("voices-list.png", sec ? Math.max(0, sec.y - 8) : 0);
        }],
        [600, () => {
            page.adding = true;
            page.vcat = { lang: "pt-BR", revision: "0e65c26a78e9a841beb05f417d0240aca74d38cb", repo: "rhasspy/piper-voices", can_download: true,
                          languages: [{ tag: "pt-BR", name: "Portuguese (Brazil)", voices: 4 }, { tag: "pt-PT", name: "Portuguese (Portugal)", voices: 1 }],
                          voices: [root.faber] };
            page.pick = root.faber;
        }],
        [800, () => {
            const add = page.children.filter(x => x.visible && x.implicitHeight > 200).pop();
            root.shot("voices-sheet.png", add ? Math.max(0, add.y - 8) : 0);
        }],
        [800, () => Qt.quit()],
    ]
    property int step: 0
    Timer {
        interval: 50; running: true
        onTriggered: {
            if (root.step >= root.script.length) return;
            const s = root.script[root.step]; root.step++;
            interval = Math.max(1, s[0]); s[1](); start();
        }
    }
}
