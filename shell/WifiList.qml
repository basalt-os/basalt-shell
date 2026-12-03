import QtQuick

// Quick settings, network: the network tile opens the same view as the
// panel's network popover (NetworkPanel.qml), without its title. load()
// and reset() are what quick settings calls when the tile opens it.
NetworkPanel {
    id: wl
    compact: true
    function load(rescan) {
        Net.refresh();
        if (rescan) Net.act("network.wifi.scan", {}, null);
    }
}
