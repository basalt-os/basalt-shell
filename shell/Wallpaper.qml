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

    // The display's own pixels pick the file: a 4K panel at scale 2 is
    // 1920 logical pixels wide but shows the 3840x2160 picture.
    readonly property real dpr: wp.screen && wp.screen.devicePixelRatio > 0 ? wp.screen.devicePixelRatio : 1
    readonly property string size: wp.width * wp.dpr > 2000 ? "3840x2160" : "1920x1080"
    function src(m) { return Qt.resolvedUrl("wallpapers/basalt-" + m + "-" + wp.size + ".png"); }
    // Decoded at most at the display's own pixel size (never larger than
    // the file): a 3840x2160 picture on a 2560x1440 display takes 14 MB of
    // memory instead of 32 (docs/performance.md).
    readonly property size decodeSize: wp.width > 0 && wp.height > 0
        ? Qt.size(Math.min(wp.size === "3840x2160" ? 3840 : 1920, Math.ceil(wp.width * wp.dpr)),
                  Math.min(wp.size === "3840x2160" ? 2160 : 1080, Math.ceil(wp.height * wp.dpr)))
        : Qt.size(0, 0)

    // Only the picture of the current mode is held in memory; the other
    // one is loaded when the mode changes. The new picture lies on top and
    // fades in once it has loaded (not while it loads, which faded to the
    // background color and then popped in); the old one stays fully under
    // it until then and is dropped when the new one covers it.
    Image {
        id: darkImg
        anchors.fill: parent
        fillMode: Image.PreserveAspectCrop
        sourceSize: wp.decodeSize
        source: Theme.dark || darkImg.opacity > 0 ? wp.src("dark") : ""
        z: Theme.dark ? 1 : 0
        opacity: Theme.dark ? (darkImg.status === Image.Ready ? 1 : 0)
                            : (darkImg.status === Image.Ready && lightImg.opacity < 1 ? 1 : 0)
        asynchronous: true
        Behavior on opacity { enabled: Theme.dark; NumberAnimation { duration: Theme.slow; easing.type: Theme.easing } }
    }
    Image {
        id: lightImg
        anchors.fill: parent
        fillMode: Image.PreserveAspectCrop
        sourceSize: wp.decodeSize
        source: !Theme.dark || lightImg.opacity > 0 ? wp.src("light") : ""
        z: Theme.dark ? 0 : 1
        opacity: !Theme.dark ? (lightImg.status === Image.Ready ? 1 : 0)
                             : (lightImg.status === Image.Ready && darkImg.opacity < 1 ? 1 : 0)
        asynchronous: true
        Behavior on opacity { enabled: !Theme.dark; NumberAnimation { duration: Theme.slow; easing.type: Theme.easing } }
    }
}
