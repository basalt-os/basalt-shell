import QtQuick

// The screenshot tool's icons: line drawings in the same style as
// Icon.qml (SVG with the theme color baked in, no shader effects), kept
// apart so the tool's set does not grow the shell's shared one.
Item {
    id: root
    property string name: "select"
    property color color: Theme.text
    property real size: 18
    property real stroke: 1.8
    implicitWidth: size
    implicitHeight: size

    readonly property var paths: ({
        "select": '<path d="M5 3l13 7-6 1.5L9.5 18z"/><path d="M12 11.5l5 6"/>',
        "arrow": '<path d="M5 19L18 6"/><path d="M10 6h8v8"/>',
        "line": '<path d="M5 19L19 5"/>',
        "rect": '<rect x="4" y="6" width="16" height="12" rx="1.5"/>',
        "ellipse": '<ellipse cx="12" cy="12" rx="8.5" ry="6.5"/>',
        "pen": '<path d="M4 20c3-1 4-4 7-4s3 3 6 2 3-5 3-5"/><path d="M4 20l1-4 10-10 3 3L8 19z" stroke-width="1.4"/>',
        "highlight": '<path d="M9 15l-3 5h6l1-2"/><path d="M9 15l7-11 4 3-7 11z"/>',
        "text": '<path d="M5 6V4h14v2M12 4v16M9 20h6"/>',
        "marker": '<circle cx="12" cy="12" r="8.5"/><path d="M10.5 9.5l2-1.5v8.5"/>',
        "blur": '<path d="M12 3s6 6.5 6 11a6 6 0 0 1-12 0c0-4.5 6-11 6-11z"/><path d="M9.5 14.5a2.5 2.5 0 0 0 2.5 2.5"/>',
        "pixelate": '<rect x="4" y="4" width="16" height="16" rx="1.5"/><path d="M4 9.3h16M4 14.6h16M9.3 4v16M14.6 4v16"/>',
        "undo": '<path d="M9 14L4 9l5-5"/><path d="M4 9h10a6 6 0 0 1 0 12h-3"/>',
        "redo": '<path d="M15 14l5-5-5-5"/><path d="M20 9H10a6 6 0 0 0 0 12h3"/>',
        "copy": '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>',
        "save": '<path d="M5 4h11l3 3v13H5z"/><path d="M8 4v5h7V4M8 20v-6h8v6"/>',
        "both": '<rect x="9" y="9" width="11" height="11" rx="2"/><path d="M15 9V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h3"/><path d="M12 15.5l2 2 3.5-4"/>',
        "help": '<circle cx="12" cy="12" r="9"/><path d="M9.5 9.5a2.5 2.5 0 1 1 3.5 2.3c-.7.3-1 1-1 1.7v.5"/><circle cx="12" cy="17" r="0.8"/>',
        "minus": '<path d="M6 12h12"/>',
        "plus": '<path d="M12 6v12M6 12h12"/>',
        "close": '<path d="M6 6l12 12M18 6L6 18"/>'
    })

    readonly property string svg: {
        const c = "" + root.color;
        const body = paths[name] || paths["select"];
        return '<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="' + c +
               '" stroke-width="' + root.stroke + '" stroke-linecap="round" stroke-linejoin="round">' + body + '</svg>';
    }

    Image {
        anchors.fill: parent
        sourceSize.width: Math.ceil(root.size * 2)
        sourceSize.height: Math.ceil(root.size * 2)
        // Percent-encoded, not base64: Qt.btoa(string) is deprecated and
        // logs a warning on every call (each icon, each theme change).
        source: "data:image/svg+xml;charset=utf-8," + encodeURIComponent(root.svg)
        smooth: true
        mipmap: true
    }
}
