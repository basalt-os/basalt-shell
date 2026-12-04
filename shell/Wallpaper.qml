import QtQuick
import Quickshell
import Quickshell.Wayland

// Wallpaper on the background layer: follows light and dark mode, with a
// short cross-fade when motion is on.
PanelWindow {
    id: wp
    required property var modelData
    screen: modelData
    anchors { top: true; bottom: true; left: true; right: true }
    exclusionMode: ExclusionMode.Ignore
    WlrLayershell.layer: WlrLayer.Background
    WlrLayershell.namespace: "basalt-wallpaper"
    color: Theme.bg

    readonly property string size: wp.width > 2000 ? "3840x2160" : "1920x1080"
    function src(m) { return Qt.resolvedUrl("wallpapers/basalt-" + m + "-" + wp.size + ".png"); }
    // Decoded at most at the display's own pixel size (never larger than
    // the file): a 3840x2160 picture on a 2560x1440 display takes 14 MB of
    // memory instead of 32 (docs/performance.md).
    readonly property real dpr: wp.screen && wp.screen.devicePixelRatio > 0 ? wp.screen.devicePixelRatio : 1
    readonly property size decodeSize: wp.width > 0 && wp.height > 0
        ? Qt.size(Math.min(wp.size === "3840x2160" ? 3840 : 1920, Math.ceil(wp.width * wp.dpr)),
                  Math.min(wp.size === "3840x2160" ? 2160 : 1080, Math.ceil(wp.height * wp.dpr)))
        : Qt.size(0, 0)

    // Only the picture of the current mode is held in memory; the other
    // one is loaded when the mode changes and dropped once the cross-fade
    // has hidden it.
    Image {
        id: darkImg
        anchors.fill: parent
        fillMode: Image.PreserveAspectCrop
        sourceSize: wp.decodeSize
        source: Theme.dark || darkImg.opacity > 0 ? wp.src("dark") : ""
        opacity: Theme.dark ? 1 : 0
        asynchronous: true
        Behavior on opacity { NumberAnimation { duration: Theme.slow; easing.type: Theme.easing } }
    }
    Image {
        id: lightImg
        anchors.fill: parent
        fillMode: Image.PreserveAspectCrop
        sourceSize: wp.decodeSize
        source: !Theme.dark || lightImg.opacity > 0 ? wp.src("light") : ""
        opacity: Theme.dark ? 0 : 1
        asynchronous: true
        Behavior on opacity { NumberAnimation { duration: Theme.slow; easing.type: Theme.easing } }
    }
}
