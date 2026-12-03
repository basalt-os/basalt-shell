import QtQuick
import Quickshell
import Quickshell.Wayland

// The network's password dialog: NetworkManager needs a secret it does
// not hold (a VPN password, a one time code, a Wi-Fi password that was
// refused), and the daemon, its secret agent for this session, asks here
// (Net.prompts, the "network-secrets" event). The values typed go to the
// daemon (network.secrets.answer, the shell UI only) and from there to
// NetworkManager; they are never logged, never shown again, and cleared
// from the fields as soon as they are sent. A password the VPN keeps in
// the keyring ("agent-owned") can be remembered there. While the dialog is
// up the shell is modal: the daemon refuses agent input.
// Keyboard: the first empty field has the focus; Return moves to the next
// field and sends from the last; Escape cancels.
Scope {
    id: root
    readonly property var prompt: Net.prompts.length > 0 ? Net.prompts[0] : null
    readonly property bool canRemember: prompt !== null && (prompt.fields || []).some(f => f.remember)
    property bool remember: true
    property bool sending: false

    Binding { target: Ui; property: "secretActive"; value: root.prompt !== null }

    function values() {
        const out = {};
        for (let i = 0; i < fields.count; i++) {
            const it = fields.itemAt(i);
            if (it) out[it.key] = it.field.text;
        }
        return out;
    }
    function clear() {
        for (let i = 0; i < fields.count; i++) {
            const it = fields.itemAt(i);
            if (it) it.field.text = "";
        }
    }
    function submit() {
        if (!root.prompt || root.sending) return;
        const id = root.prompt.id;
        const v = root.values();
        root.clear();
        root.sending = true;
        Bus.call("network.secrets.answer", { id: id, values: v, remember: root.canRemember && root.remember }, (ok, res) => {
            root.sending = false;
            if (!ok) errorText.text = String(res);
        });
    }
    function cancel() {
        if (!root.prompt) return;
        const id = root.prompt.id;
        root.clear();
        Bus.call("network.secrets.cancel", { id: id }, null);
    }
    function focusFirst() {
        for (let i = 0; i < fields.count; i++) {
            const it = fields.itemAt(i);
            if (it && it.field.text === "") { it.field.focusInput(); return; }
        }
        const last = fields.itemAt(fields.count - 1);
        if (last) last.field.focusInput();
    }
    // Where the dialog shows, chosen when a request arrives and kept while
    // it is up: asked while the network popover is open (a click on a
    // VPN's switch), on the popover's display; otherwise (a connection
    // NetworkManager brings up by itself), on the focused display.
    property string promptScreen: ""
    onPromptChanged: {
        if (root.prompt) root.promptScreen = Ui.network ? Ui.anchorScreen : Ui.focusedScreen;
        errorText.text = "";
        root.remember = true;
        if (root.prompt) Qt.callLater(root.focusFirst);
    }

    PanelWindow {
        visible: root.prompt !== null
        screen: Ui.screenNamed(root.promptScreen)
        anchors { top: true; bottom: true; left: true; right: true }
        color: Theme.scrim
        exclusionMode: ExclusionMode.Ignore
        WlrLayershell.layer: WlrLayer.Overlay
        WlrLayershell.namespace: "basalt-network-secret"
        WlrLayershell.keyboardFocus: visible ? WlrKeyboardFocus.Exclusive : WlrKeyboardFocus.None
        onVisibleChanged: if (visible) Qt.callLater(root.focusFirst)

        Surface {
            radius: Theme.radiusXl
            width: Math.min(520, parent.width - 48)
            height: col.implicitHeight + Theme.s6 * 2
            anchors.centerIn: parent
            Accessible.role: Accessible.Dialog
            Accessible.name: title.text
            Keys.onEscapePressed: root.cancel()
            Column {
                id: col
                anchors.fill: parent
                anchors.margins: Theme.s6
                spacing: Theme.s3
                Row {
                    spacing: Theme.s3
                    Icon { name: root.prompt && root.prompt.kind === "wifi" ? "wifi" : "vpn"; size: Theme.fontTitle * 1.8; color: Theme.accent }
                    Txt {
                        id: title
                        anchors.verticalCenter: parent.verticalCenter
                        role: "title"
                        text: !root.prompt ? "" : (root.prompt.kind === "wifi" ? Tr.t("Wi-Fi password")
                              : (root.prompt.kind === "vpn" || root.prompt.kind === "wireguard" ? Tr.t("Connect to VPN") : Tr.t("Network password")))
                    }
                }
                Txt {
                    width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone
                    text: !root.prompt ? "" : (root.prompt.kind === "wifi" ? Tr.t("The network %1 needs its password.").arg(root.prompt.connection)
                          : Tr.t("%1 needs a password or a code to connect.").arg(root.prompt.connection))
                }
                Txt {
                    visible: root.prompt !== null && root.prompt.retry === true
                    width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone
                    color: Theme.warning
                    text: Tr.t("The last attempt was refused. Check what you type and try again.")
                }
                Repeater {
                    id: fields
                    model: root.prompt ? root.prompt.fields : []
                    delegate: Column {
                        id: fd
                        required property var modelData
                        required property int index
                        readonly property string key: modelData.key
                        property alias field: input
                        width: col.width
                        spacing: Theme.s1
                        Txt { text: fd.modelData.label; role: "small"; color: Theme.textMuted; width: parent.width }
                        Field {
                            id: input
                            width: parent.width
                            e2e: "net-secret-" + fd.modelData.key
                            accessibleName: fd.modelData.label
                            icon: fd.modelData.secret ? "key" : ""
                            text: fd.modelData.secret ? "" : (fd.modelData.value || "")
                            input.echoMode: fd.modelData.secret ? TextInput.Password : TextInput.Normal
                            input.inputMethodHints: fd.modelData.secret ? (Qt.ImhSensitiveData | Qt.ImhNoPredictiveText | Qt.ImhHiddenText) : Qt.ImhNone
                            onAccepted: {
                                const next = fields.itemAt(fd.index + 1);
                                if (next) next.field.focusInput();
                                else if (input.text !== "") root.submit();
                            }
                        }
                    }
                }
                Row {
                    visible: root.canRemember
                    spacing: Theme.s2
                    Toggle {
                        id: rememberToggle
                        e2e: "net-secret-remember"
                        label: Tr.t("Remember the password in my keyring")
                        checked: root.remember
                        onToggled: root.remember = !root.remember
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Txt { text: rememberToggle.label; anchors.verticalCenter: parent.verticalCenter }
                }
                Txt {
                    id: errorText
                    visible: text !== ""
                    width: parent.width; wrapMode: Text.Wrap; elide: Text.ElideNone
                    color: Theme.danger
                }
                Row {
                    anchors.right: parent.right
                    spacing: Theme.s2
                    Btn { text: Tr.t("Cancel"); variant: "outline"; e2e: "net-secret-cancel"; onClicked: root.cancel() }
                    Btn { text: Tr.t("Connect"); variant: "primary"; e2e: "net-secret-connect"; enabled: !root.sending; onClicked: root.submit() }
                }
            }
        }
    }
}
