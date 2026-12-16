// TOH LoRa app: shows what the LoRa cover hears, sends pings on request. Talks to toh-lorad (session D-Bus, started on
// demand), which polls the cover and records every packet. Pure QML (ES5 JavaScript: Qt 5.6), run by sailfish-qml.
import QtQuick 2.0
import Sailfish.Silica 1.0
import Nemo.DBus 2.0

ApplicationWindow {
    id: app
    property var st: ({ cover: "connecting…", nodes: [], packets: [] })
    property double now: Date.now()

    DBusInterface {
        id: lora
        bus: DBus.SessionBus
        service: "io.github.lorenz_graf.TohLora"
        path: "/io/github/lorenz_graf/TohLora"
        iface: "io.github.lorenz_graf.TohLora"
    }
    function refresh() {
        lora.typedCall("State", [], function(r) { app.st = JSON.parse(r); app.now = Date.now() },
                       function(e) { app.st = { cover: "service not reachable: " + e, nodes: [], packets: [] } })
    }
    property bool pinging: false
    function ping() {
        if (pinging) return
        pinging = true
        lora.typedCall("Ping", [], function() { app.pinging = false; app.refresh() },
                       function(e) { app.pinging = false; app.refresh() })
    }
    // echoes / answers since the last ping
    function since(kind) {
        var n = 0
        if (!st.lastPing) return 0
        for (var i = 0; i < st.packets.length; i++) {
            var p = st.packets[i]
            if (p.t < st.lastPing) break
            if ((kind === "echo" && p.echo) || (kind === "reply" && p.reply)) n++
        }
        return n
    }
    function setMode(m) {
        lora.typedCall("SetMode", [{ type: "s", value: m }], refresh, function(e) { refresh() })
    }
    Timer {
        interval: 2000; repeat: true; triggeredOnStart: true
        running: Qt.application.state === Qt.ApplicationActive || coverPageActive
        onTriggered: app.refresh()
    }
    property bool coverPageActive: false

    function ago(t) {
        var s = Math.max(0, Math.round((app.now - t) / 1000))
        if (s < 60) return s + " s ago"
        if (s < 3600) return Math.round(s / 60) + " min ago"
        if (s < 86400) return Math.round(s / 3600) + " h ago"
        return Math.round(s / 86400) + " d ago"
    }
    function clock(t) { return Qt.formatTime(new Date(t), "hh:mm:ss") }
    function netLabel(n) { return n === "meshtastic" ? "Meshtastic" : "MeshCore" }
    function listening() {
        if (st.cover !== "") return ""
        var s = st.setting === "meshtastic" ? "Meshtastic LongFast" : "MeshCore EU Narrow"
        return st.mode === "alternate" ? s + " (switching every 5 min)" : s
    }
    function radioText() {
        if (st.radio === 1 || st.radio === 2) return "radio OK, firmware " + st.version + ", up " + Math.round(st.uptime / 60000) + " min"
        if (st.radio === 128) return "radio failed to start: check the module's wiring"
        return "radio starting"
    }

    cover: CoverBackground {
        onStatusChanged: app.coverPageActive = status === Cover.Active
        Column {
            anchors.centerIn: parent
            width: parent.width - 2 * Theme.paddingLarge
            spacing: Theme.paddingSmall
            Label { text: "LoRa"; color: Theme.highlightColor; anchors.horizontalCenter: parent.horizontalCenter }
            Label {
                text: app.st.cover !== "" ? "no cover" : (app.st.nodes.length + " nodes")
                font.pixelSize: Theme.fontSizeLarge; anchors.horizontalCenter: parent.horizontalCenter
            }
            Label {
                visible: app.st.packets.length > 0
                text: app.st.packets.length > 0 ? "last " + app.ago(app.st.packets[0].t) : ""
                font.pixelSize: Theme.fontSizeExtraSmall; color: Theme.secondaryColor
                anchors.horizontalCenter: parent.horizontalCenter
            }
        }
    }

    // ---------------- field guide: everything needed for the test, offline ----------------
    // Entries: ["h", title] section, ["p", text] paragraph, ["k", key, text] key/value row, ["n", "1", text] step.
    readonly property var guide: [
        ["h", "Before you go"],
        ["n", "1", "Cover on the phone, LoRa app open: top line says <b>Listening: Meshtastic LongFast</b> and <b>radio OK</b>."],
        ["n", "2", "<b>Listen to: Meshtastic only</b> (default). \"both\" listens to each network only half the time and misses rare packets."],
        ["n", "3", "<b>Ping power: low</b> to start. The antenna is soldered to the ANT leg; that repair is not proven yet."],
        ["n", "4", "Recording runs in the background, even with the app closed, as long as the cover is on the phone."],

        ["h", "LED on the cover"],
        ["k", "dim green, steady", "listening for Meshtastic"],
        ["k", "dim blue, steady", "listening for MeshCore"],
        ["k", "bright flash", "packet received (green Meshtastic, blue MeshCore)"],
        ["k", "yellow flash", "damaged packet: something is there, but too weak or garbled. Get closer or higher"],
        ["k", "magenta", "sending a ping"],
        ["k", "double blink every 1.5 s", "at least one good packet since power-on (green Meshtastic, blue MeshCore, cyan both). Stays until the cover loses power"],
        ["k", "red blinking", "radio did not start: wiring problem, fix at home"],
        ["k", "off", "no power: cover not attached properly, or phone off"],

        ["h", "Test 1: listen"],
        ["n", "1", "Get within about 1 km of the node (street level in town; further with a clear view)."],
        ["n", "2", "Wait. Nodes only send now and then; being in range shows nothing by itself."],
        ["k", "busy area", "something every few seconds to minutes"],
        ["k", "one quiet node", "position ~15 min, device status ~30 min, name every 3 h (owners often set longer)"],
        ["k", "plan", "30–60 min near the node"],
        ["p", "<b>Pass:</b> the node appears under <b>Nodes heard</b>, LED double-blinks."],

        ["h", "Test 2: ping"],
        ["n", "1", "Press <b>Ping</b> (or switch on <b>Ping every minute</b>)."],
        ["n", "2", "Within a few seconds: packet list shows <b>our ping, passed on by …</b> = an <b>echo</b>. Proof the ping left the antenna and a node heard it."],
        ["n", "3", "A node answers with its <b>name</b> only the first time; after that it stays silent towards you for 12 h. Echoes come every time."],
        ["n", "4", "No echo: ping 2–3 more times, then <b>high</b> power, then move closer or higher."],
        ["p", "Only nodes that hear you directly echo (hop limit 1), each at most once. Nearby nodes that hear each other may send only one echo between them. Nodes set to not relay never echo."],
        ["p", "<b>Pass:</b> \"Last ping …: 1 echoes\" or more."],

        ["h", "Signal values"],
        ["k", "RSSI", "received strength. −60 dBm very strong, −100 fine, −120 weak"],
        ["k", "SNR", "signal over noise. Above 0 dB good; Meshtastic LongFast still decodes down to about −17 dB, so −10…−17 = edge of range"],
        ["k", "hops", "0 = heard directly from the sender; more = passed on by other nodes"],
        ["k", "passed on by", "the node that relayed it to you. Meshtastic only sends the last 2 hex digits of its ID (…c8)"],

        ["h", "Troubleshooting"],
        ["k", "\"cover not found\"", "cover not detected. Take it off and put it back on; check the LED is on"],
        ["k", "\"doesn't run the LoRa firmware\"", "the board answers, but with other firmware: re-flash at home"],
        ["k", "\"radio failed to start\"", "red LED. Wiring between board and radio module: fix at home"],
        ["k", "\"Ping failed\"", "radio refused to send. Listening still works; check at home"],
        ["k", "\"up 0 min\" after a ping", "the board restarted: power dip when sending. Use low power"],
        ["k", "nothing at all near an active node", "first suspect: the antenna connection. Second: you're on the wrong network (Listen to)"],
        ["k", "LED flashes, app shows nothing new", "close the app completely and open it again (starts the recording service again if it stopped)"],

        ["h", "Your data"],
        ["k", "log", "every packet and ping: ~/.local/share/toh-lora/packets.jsonl (times, signal, decoded text, raw bytes)"],
        ["k", "screen", "newest 50 packets; the log keeps all until <b>Clear list</b>"],
        ["k", "if the phone is off", "the cover has no power; nothing is heard or kept"],

        ["h", "Privacy"],
        ["k", "listening", "sends nothing"],
        ["k", "pinging", "nearby Meshtastic users see a node named \"TOH LoRa test\" with your random ID, nothing else"],
        ["k", "internet", "pings are marked \"don't upload\": standard nodes with an internet link drop them"],

        ["h", "Rules (EU 869.4–869.65 MHz)"],
        ["p", "Licence-free: up to 500 mW, sending at most 10 % of the time. One ping is under 1 s; every minute ≈ 1 %. Low = 10 mW, high = 100 mW."]
    ]

    Component {
        id: guidePage
        Page {
            SilicaFlickable {
                anchors.fill: parent
                contentHeight: gcol.height + Theme.paddingLarge
                Column {
                    id: gcol
                    width: parent.width
                    PageHeader { title: "Field guide" }
                    Repeater {
                        model: app.guide
                        delegate: Item {
                            width: gcol.width
                            height: modelData[0] === "h" ? hdr.height : body.height + Theme.paddingSmall
                            SectionHeader { id: hdr; visible: modelData[0] === "h"; text: modelData[0] === "h" ? modelData[1] : "" }
                            Row {
                                id: body
                                visible: modelData[0] !== "h"
                                x: Theme.horizontalPageMargin
                                width: parent.width - 2 * x
                                spacing: Theme.paddingMedium
                                Label {
                                    id: key
                                    visible: modelData[0] === "k" || modelData[0] === "n"
                                    width: modelData[0] === "k" ? parent.width * 0.36 : Theme.itemSizeExtraSmall / 2
                                    wrapMode: Text.Wrap
                                    font.pixelSize: Theme.fontSizeSmall
                                    font.bold: true
                                    color: Theme.highlightColor
                                    horizontalAlignment: modelData[0] === "n" ? Text.AlignRight : Text.AlignLeft
                                    text: modelData[0] === "k" ? modelData[1] : modelData[0] === "n" ? modelData[1] + "." : ""
                                }
                                Label {
                                    width: parent.width - (key.visible ? key.width + parent.spacing : 0)
                                    wrapMode: Text.Wrap
                                    textFormat: Text.StyledText
                                    font.pixelSize: Theme.fontSizeSmall
                                    text: modelData[0] === "p" ? modelData[1] : modelData[0] !== "h" ? modelData[2] : ""
                                }
                            }
                        }
                    }
                }
                VerticalScrollDecorator {}
            }
        }
    }

    initialPage: Component {
        Page {
            SilicaFlickable {
                anchors.fill: parent
                contentHeight: col.height + Theme.paddingLarge

                PullDownMenu {
                    MenuItem {
                        text: "Field guide"
                        onClicked: pageStack.push(guidePage)
                    }
                    MenuItem {
                        text: "Clear list"
                        onClicked: Remorse.popupAction(app, "Clearing", function() {
                            lora.typedCall("Clear", [], app.refresh, app.refresh)
                        })
                    }
                }

                Column {
                    id: col
                    width: parent.width
                    spacing: Theme.paddingSmall

                    PageHeader { title: "LoRa" }

                    Label {
                        x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                        wrapMode: Text.Wrap
                        color: app.st.cover === "" ? Theme.highlightColor : Theme.errorColor
                        text: app.st.cover === "" ? "Listening: " + app.listening() : app.st.cover
                    }
                    Label {
                        visible: app.st.cover === ""
                        x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                        wrapMode: Text.Wrap
                        font.pixelSize: Theme.fontSizeSmall; color: Theme.secondaryColor
                        text: app.radioText() + ". The cover only transmits when you ping."
                    }

                    ComboBox {
                        label: "Listen to"
                        enabled: app.st.cover === ""
                        currentIndex: app.st.mode === "alternate" ? 0 : app.st.mode === "meshcore" ? 2 : 1
                        menu: ContextMenu {
                            MenuItem { text: "both, switching"; onClicked: app.setMode("alternate") }
                            MenuItem { text: "Meshtastic only"; onClicked: app.setMode("meshtastic") }
                            MenuItem { text: "MeshCore only"; onClicked: app.setMode("meshcore") }
                        }
                    }

                    SectionHeader { text: "Ping (Meshtastic)" }
                    Label {
                        x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                        wrapMode: Text.Wrap
                        font.pixelSize: Theme.fontSizeExtraSmall; color: Theme.secondaryColor
                        text: "Sends \"who's there?\" as " + (app.st.selfName || "") + " " + (app.st.self || "")
                              + ". Nodes that hear it directly pass it on once (an echo); nodes answer with their name"
                              + " at most once every 12 hours."
                    }
                    Button {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: app.pinging ? "Sending…" : "Ping"
                        enabled: app.st.cover === "" && !app.pinging
                        onClicked: app.ping()
                    }
                    Label {
                        visible: app.st.lastPing > 0 || app.st.pingError !== ""
                        x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                        wrapMode: Text.Wrap
                        color: app.st.pingError ? Theme.errorColor : Theme.highlightColor
                        text: app.st.pingError ? "Ping failed: " + app.st.pingError
                              : "Last ping " + app.ago(app.st.lastPing) + ": " + app.since("echo") + " echoes, "
                                + app.since("reply") + " answers"
                    }
                    TextSwitch {
                        text: "Ping every minute"
                        description: app.st.mode === "meshcore" ? "Paused while listening to MeshCore only" : "While the cover is on the phone, even with the app closed"
                        checked: app.st.auto === true
                        automaticCheck: false
                        enabled: app.st.cover === ""
                        onClicked: lora.typedCall("SetAutoPing", [{ type: "b", value: !checked }], app.refresh, app.refresh)
                    }
                    ComboBox {
                        label: "Ping power"
                        currentIndex: app.st.power === "high" ? 1 : 0
                        menu: ContextMenu {
                            MenuItem { text: "low (10 mW)"; onClicked: lora.typedCall("SetPower", [{ type: "s", value: "low" }], app.refresh, app.refresh) }
                            MenuItem { text: "high (100 mW)"; onClicked: lora.typedCall("SetPower", [{ type: "s", value: "high" }], app.refresh, app.refresh) }
                        }
                    }

                    SectionHeader { text: "Nodes heard (" + app.st.nodes.length + ")" }
                    Label {
                        visible: app.st.nodes.length === 0
                        x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                        wrapMode: Text.Wrap; color: Theme.secondaryColor
                        text: "None yet. A node only shows up when it sends while the cover listens on its setting."
                    }
                    Repeater {
                        model: app.st.nodes
                        delegate: Item {
                            width: col.width
                            height: nodeCol.height + Theme.paddingSmall
                            Column {
                                id: nodeCol
                                x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                                Label {
                                    width: parent.width; truncationMode: TruncationMode.Fade
                                    text: (modelData.name !== "" ? modelData.name + "  " : "") + modelData.id
                                }
                                Label {
                                    width: parent.width; wrapMode: Text.Wrap
                                    font.pixelSize: Theme.fontSizeExtraSmall; color: Theme.secondaryColor
                                    text: app.netLabel(modelData.net) + (modelData.kind !== "" ? " " + modelData.kind : "")
                                          + " · " + modelData.count + (modelData.count === 1 ? " packet" : " packets")
                                          + " · " + modelData.lastRssi + " dBm, SNR " + modelData.lastSnr
                                          + " · " + app.ago(modelData.last)
                                }
                            }
                        }
                    }

                    SectionHeader { text: "Packets (newest first)" }
                    Label {
                        visible: app.st.packets.length === 0
                        x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                        color: Theme.secondaryColor; text: "None yet."
                    }
                    Repeater {
                        model: app.st.packets.length > 50 ? app.st.packets.slice(0, 50) : app.st.packets
                        delegate: Label {
                            x: Theme.horizontalPageMargin; width: col.width - 2 * x
                            wrapMode: Text.Wrap
                            font.pixelSize: Theme.fontSizeExtraSmall
                            color: modelData.crc ? Theme.secondaryColor
                                   : (modelData.echo || modelData.reply) ? Theme.highlightColor
                                   : modelData.sent ? Theme.secondaryHighlightColor : Theme.primaryColor
                            text: app.clock(modelData.t) + "  " + app.netLabel(modelData.net) + "  " + modelData.rssi
                                  + " dBm  " + modelData.summary
                        }
                    }
                    Label {
                        visible: app.st.file !== undefined
                        x: Theme.horizontalPageMargin; width: parent.width - 2 * x
                        wrapMode: Text.Wrap
                        font.pixelSize: Theme.fontSizeExtraSmall; color: Theme.secondaryColor
                        text: "Every packet is saved to " + app.st.file
                    }
                }
                VerticalScrollDecorator {}
            }
        }
    }
}
