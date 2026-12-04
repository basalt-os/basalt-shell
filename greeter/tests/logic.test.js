// Unit tests of the greeter's logic (greeter/logic.js), run with Node's
// test runner: `make test-greeter` or `node --test greeter/tests/`.
// logic.js is a QML JavaScript resource (plain functions, no imports); it
// is loaded here into its own context, the way QML loads it.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const L = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "..", "logic.js"), "utf8"), L);
// Values from the context compare by structure across realms.
const same = (a, b) => assert.deepEqual(JSON.parse(JSON.stringify(a)), b);

const passwd = [
  "root:x:0:0:root:/root:/bin/bash",
  "greetd:x:995:995:greetd daemon:/var/lib/greetd:/usr/sbin/nologin",
  "basalt:x:1000:1000:Basalt desktop:/home/basalt:/bin/bash",
  "ana:x:1001:1001:Ana Souza,,,:/home/ana:/bin/bash",
  "svc:x:1002:1002::/home/svc:/sbin/nologin",
  "zed:x:1003:1003::/home/zed:/usr/bin/zsh",
  "nobody:x:65534:65534:Kernel Overflow User:/:/sbin/nologin",
  "",
  "# a comment"
].join("\n");

test("parsePasswd lists people who can log in, sorted by name", () => {
  const users = L.parsePasswd(passwd, L.parseLoginDefs("UID_MIN 1000\nUID_MAX 60000\n"), []);
  same(users.map(u => u.name), ["ana", "basalt", "zed"]);
  assert.equal(users[0].realName, "Ana Souza");
  assert.equal(L.displayName(users[2]), "zed");
});

test("parsePasswd hides configured users and honors login.defs", () => {
  same(L.parsePasswd(passwd, { uidMin: 1000, uidMax: 60000 }, ["zed"]).map(u => u.name), ["ana", "basalt"]);
  same(L.parsePasswd(passwd, L.parseLoginDefs("# none\nUID_MIN\t1001\n"), []).map(u => u.name), ["ana", "zed"]);
  same(L.parseLoginDefs(""), { uidMin: 1000, uidMax: 60000 });
});

test("initials by code point", () => {
  assert.equal(L.initials("Ana Souza"), "AS");
  assert.equal(L.initials("edimar"), "E");
  assert.equal(L.initials("  élise   du  pont "), "ÉP");
  assert.equal(L.initials(""), "?");
});

test("parseKeyValue reads os-release style files", () => {
  const kv = L.parseKeyValue('# c\nNAME="Basalt OS"\nLANG=pt_BR.UTF-8\nTHEME=\'tide\'\n bad line\nEMPTY=\n');
  assert.equal(kv.NAME, "Basalt OS");
  assert.equal(kv.LANG, "pt_BR.UTF-8");
  assert.equal(kv.THEME, "tide");
  assert.equal(kv.EMPTY, "");
});

const swayEntry = "[Desktop Entry]\nName=Basalt\nName[pt_BR]=Basalt (Sway)\nComment=Basalt shell on sway\nExec=basalt-session sway\nType=Application\nDesktopNames=sway;Basalt\n[Desktop Action x]\nName=Other\n";

test("parseDesktopEntry: group, localized name, DesktopNames", () => {
  const e = L.parseDesktopEntry(swayEntry, "pt_BR");
  assert.equal(e.name, "Basalt (Sway)");
  assert.equal(L.parseDesktopEntry(swayEntry, "en").name, "Basalt");
  assert.equal(L.parseDesktopEntry(swayEntry, "pt").name, "Basalt");
  same(e.desktopNames, ["sway", "Basalt"]);
  assert.equal(L.parseDesktopEntry("[Desktop Entry]\nName=X\nExec=x\nNoDisplay=true\n", "").hidden, true);
});

test("splitExec follows the Desktop Entry quoting rules", () => {
  same(L.splitExec("basalt-session sway"), ["basalt-session", "sway"]);
  same(L.splitExec('sh -c "exec \\"$0\\" --x" %U'), ["sh", "-c", 'exec "$0" --x']);
  same(L.splitExec('run ""  100%%'), ["run", "", "100%"]);
  same(L.splitExec(""), []);
});

test("makeSession: command, environment, known names", () => {
  const s = L.makeSession("basalt-sway.desktop", L.parseDesktopEntry(swayEntry, "en"));
  same(s.command, ["basalt-session", "sway"]);
  same(s.env, ["XDG_SESSION_TYPE=wayland", "XDG_SESSION_DESKTOP=sway", "XDG_CURRENT_DESKTOP=sway:Basalt"]);
  assert.equal(s.known, "Basalt on Sway");
  assert.equal(L.makeSession("x.desktop", L.parseDesktopEntry("[Desktop Entry]\nName=X\n", "")), null);
  assert.equal(L.makeSession("y.desktop", L.parseDesktopEntry("[Desktop Entry]\nName=Y\nExec=y\nHidden=true\n", "")), null);
});

test("sessions: Basalt first, the remembered one wins when installed", () => {
  const mk = (f, n) => L.makeSession(f, L.parseDesktopEntry("[Desktop Entry]\nName=" + n + "\nExec=" + n + "\n", ""));
  const list = L.sortSessions([mk("sway.desktop", "Sway"), mk("basalt-niri.desktop", "Basalt (niri)"), mk("basalt-sway.desktop", "Basalt"), mk("a.desktop", "Alpha")]);
  same(list.map(s => s.file), ["basalt-sway.desktop", "basalt-niri.desktop", "a.desktop", "sway.desktop"]);
  assert.equal(L.pickSession(list, "basalt-niri.desktop", "").file, "basalt-niri.desktop");
  assert.equal(L.pickSession(list, "gone.desktop", "").file, "basalt-sway.desktop");
  assert.equal(L.pickSession(list, "", "sway.desktop").file, "sway.desktop");
  assert.equal(L.pickSession([], "x", "y"), null);
});

test("pickUser: remembered, single, or nobody", () => {
  const users = [{ name: "ana" }, { name: "basalt" }];
  assert.equal(L.pickUser(users, "basalt").name, "basalt");
  assert.equal(L.pickUser(users, ""), null);
  assert.equal(L.pickUser(users, "gone"), null);
  assert.equal(L.pickUser([{ name: "solo" }], "").name, "solo");
  assert.equal(L.pickUser([], "x"), null);
});

test("uiLanguage picks a catalog or English", () => {
  const have = ["en", "pt_BR"];
  assert.equal(L.uiLanguage("pt_BR.UTF-8", have), "pt_BR");
  assert.equal(L.uiLanguage("pt_PT.UTF-8", have), "pt_BR");
  assert.equal(L.uiLanguage("de_DE.UTF-8", have), "en");
  assert.equal(L.uiLanguage("C.UTF-8", have), "en");
  assert.equal(L.uiLanguage("", have), "en");
});

test("promptKind and failureKind", () => {
  assert.equal(L.promptKind("Password: ", false), "password");
  assert.equal(L.promptKind("Senha:", false), "password");
  assert.equal(L.promptKind("Verification code: ", false), "secret");
  assert.equal(L.promptKind("login:", true), "visible");
  assert.equal(L.failureKind("pam_authenticate: AUTH_ERR"), "wrong");
  assert.equal(L.failureKind("The account is locked due to 3 failed logins."), "locked");
  assert.equal(L.failureKind("Your account has expired; please contact your system administrator."), "expired");
});

test("Caps Lock from letters and from the LEDs", () => {
  assert.equal(L.capsFromKey("A", false), true);
  assert.equal(L.capsFromKey("a", false), false);
  assert.equal(L.capsFromKey("a", true), true);
  assert.equal(L.capsFromKey("A", true), false);
  assert.equal(L.capsFromKey("1", false), null);
  assert.equal(L.capsFromKey("", false), null);
  assert.equal(L.capsFromLeds("0\n1\n"), true);
  assert.equal(L.capsFromLeds("0\n0\n"), false);
  assert.equal(L.capsFromLeds(""), null);
});

test("state: never more than the known fields, survives garbage", () => {
  same(L.parseState("not json"), { lastUser: "", sessions: {}, largeText: false, highContrast: false, language: "" });
  const s = L.remember(L.parseState('{"lastUser":"x","password":"leak","largeText":true}'), "ana", "basalt-niri.desktop");
  assert.equal(s.lastUser, "ana");
  assert.equal(s.sessions.ana, "basalt-niri.desktop");
  assert.equal(s.largeText, true);
  assert.equal("password" in JSON.parse(L.serializeState(s)), false);
});

test("network and keyboard status", () => {
  same(L.parseNmcli("ethernet:connected:Wired 1\nwifi:connected:Casa:5G\nloopback:connected (externally):lo\n"), { kind: "wifi", name: "Casa:5G" });
  same(L.parseNmcli("ethernet:unavailable:\n"), { kind: "none", name: "" });
  const inputs = L.parseInputs(JSON.stringify([{ type: "pointer" }, { type: "keyboard", xkb_layout_names: ["Portuguese (Brazil)", "English (US)"], xkb_active_layout_index: 1 }]), "br,us");
  assert.equal(L.layoutCode(inputs), "US");
  assert.equal(L.layoutCode(L.parseInputs("[]", "br")), "BR");
  assert.equal(L.layoutCode(L.parseInputs("garbage", "")), "");
  // The same labels as the shell's Keyboard page: a layout listed twice
  // gets its position; a virtual keyboard is not the system's.
  const twice = L.parseInputs(JSON.stringify([{ type: "keyboard", identifier: "0:0:wlr_virtual_keyboard_v1", xkb_layout_names: ["English (US)"] },
    { type: "keyboard", identifier: "1:1:AT_Translated_Set_2_keyboard", xkb_layout_names: ["English (US)", "English (US, intl., with dead keys)"], xkb_active_layout_index: 1 }]), "us,us");
  assert.equal(twice.names.length, 2);
  assert.equal(L.layoutCode(twice), "US2");
  same(L.layoutLabels(["br", "us", "us"]), ["BR", "US1", "US2"]);
});

test("mainScreen: the card follows the pointer, falls back to the first output", () => {
  assert.equal(L.mainScreen([], "DP-1"), "");
  assert.equal(L.mainScreen(["eDP-1", "DP-1"], ""), "eDP-1");
  assert.equal(L.mainScreen(["eDP-1", "DP-1"], "DP-1"), "DP-1");
  // The active output was unplugged.
  assert.equal(L.mainScreen(["eDP-1"], "DP-1"), "eDP-1");
});

test("sessionEnv passes the language picked on the login screen", () => {
  const env = ["XDG_SESSION_TYPE=wayland"];
  // Nothing picked: the system's locale decides.
  assert.deepEqual(L.sessionEnv(env, "", "en_US.UTF-8"), env);
  // Picked Portuguese on an English system.
  assert.deepEqual(L.sessionEnv(env, "pt_BR", "en_US.UTF-8"), ["XDG_SESSION_TYPE=wayland", "LANG=pt_BR.UTF-8"]);
  assert.deepEqual(L.sessionEnv(env, "pt_BR", ""), ["XDG_SESSION_TYPE=wayland", "LANG=pt_BR.UTF-8"]);
  // Picked English on a Portuguese system.
  assert.deepEqual(L.sessionEnv(env, "en", "pt_BR.UTF-8"), ["XDG_SESSION_TYPE=wayland", "LANG=en_US.UTF-8"]);
  // The system already speaks it: its own locale stays (en_GB).
  assert.deepEqual(L.sessionEnv(env, "en", "en_GB.UTF-8"), env);
  assert.deepEqual(L.sessionEnv(env, "pt_BR", "pt_BR.UTF-8"), env);
  // An unknown id changes nothing; the input is not modified.
  assert.deepEqual(L.sessionEnv(env, "xx", "en_US.UTF-8"), env);
  assert.deepEqual(env, ["XDG_SESSION_TYPE=wayland"]);
});

// ---- Displays: the same default scale as the shell (internal/display).
function edidBytes(w, h, cw, ch) {
  const b = new Array(128).fill(0);
  [0, 255, 255, 255, 255, 255, 255, 0].forEach((v, i) => { b[i] = v; });
  b[21] = cw; b[22] = ch;
  b[54] = 0x1a; b[55] = 0x36;
  b[66] = w & 255; b[67] = h & 255; b[68] = ((w >> 8) << 4) | (h >> 8);
  return b;
}

test("defaultScale matches the shell's rule", () => {
  const cases = [
    [2560, 1600, 345, 215, true, 1.5],   // the 16-inch laptop panel sway starts at 1
    [1920, 1080, 310, 174, true, 1.25],
    [1920, 1080, 344, 194, true, 1],
    [2560, 1600, 286, 179, true, 1.75],
    [3840, 2160, 344, 194, true, 2],
    [3840, 2160, 598, 336, false, 1.5],
    [1920, 1080, 531, 299, false, 1],
    [2560, 1600, 0, 0, true, 1],
    [3840, 2160, 160, 90, false, 1],
    [1280, 720, 110, 62, true, 1]
  ];
  for (const c of cases) assert.equal(L.defaultScale(c[0], c[1], c[2], c[3], c[4]), c[5], c.join(" "));
});

test("edidSize and parseEdids read the physical size", () => {
  same(L.edidSize(edidBytes(345, 215, 34, 22)), [345, 215]);
  same(L.edidSize(edidBytes(598, 336, 60, 34)), [598, 336]);
  same(L.edidSize(edidBytes(0, 0, 60, 34)), [600, 340]);
  same(L.edidSize([1, 2, 3]), [0, 0]);
  const text = "card1-eDP-1 " + edidBytes(345, 215, 34, 22).join(" ") + "\ncard1-DP-2 " + edidBytes(598, 336, 60, 34).join(" ") + "\ncard1-HDMI-A-1 1 2 3\n";
  same(L.parseEdids(text), { "eDP-1": [345, 215], "DP-2": [598, 336] });
});

test("scaleCommand scales the displays sway started at 1, and nothing else", () => {
  const outputs = JSON.stringify([
    { name: "eDP-1", active: true, scale: 1.0, current_mode: { width: 2560, height: 1600, refresh: 165000 } },
    { name: "DP-2", active: true, scale: 2.0, current_mode: { width: 3840, height: 2160, refresh: 60000 } },
    { name: "DP-3", active: false, scale: 1.0, current_mode: { width: 3840, height: 2160, refresh: 60000 } },
    { name: "HEADLESS-1", active: true, scale: 1.0, current_mode: { width: 1920, height: 1080, refresh: 0 } },
    { name: "bad;name", active: true, scale: 1.0, current_mode: { width: 2560, height: 1600, refresh: 0 } }
  ]);
  const edids = { "eDP-1": [345, 215], "DP-2": [598, 336], "DP-3": [598, 336], "bad;name": [345, 215] };
  assert.equal(L.scaleCommand(outputs, edids), "output eDP-1 scale 1.5");
  assert.equal(L.scaleCommand("garbage", edids), "");
  assert.equal(L.scaleCommand(outputs, {}), "");
});

// A desk like many: the laptop's panel on the left at 150%, an
// ultrawide monitor on its right, the login card on the monitor.
const deskOutputs = JSON.stringify([
  { name: "eDP-1", make: "BOE", model: "0x0A1B", serial: "", active: true, scale: 1, current_mode: { width: 2560, height: 1600 } },
  { name: "HDMI-A-1", make: "Example", model: "UW34", serial: "0x0001", active: true, scale: 1, current_mode: { width: 2560, height: 1080 } },
]);
const deskCopy = JSON.stringify({ version: 1, layouts: [
  { displays: [{ key: "Other Monitor 1", enabled: true, scale: 1, transform: "normal", x: 0, y: 0 }], main: "Other Monitor 1" },
  { displays: [
    { key: "BOE 0x0A1B Unknown", enabled: true, width: 2560, height: 1600, refresh: 165000, scale: 1.5, transform: "normal", x: 0, y: 0 },
    { key: "Example UW34 0x0001", enabled: true, width: 2560, height: 1080, refresh: 60000, scale: 1, transform: "normal", x: 1706, y: 0 },
  ], main: "Example UW34 0x0001" },
] });

test("monitorKeys names monitors as the shell keeps them", () => {
  same(L.monitorKeys(JSON.parse(deskOutputs)), ["BOE 0x0A1B Unknown", "Example UW34 0x0001"]);
  same(L.monitorKeys([{ name: "DP-1", make: "Dell", model: "U27", serial: "" }, { name: "DP-2", make: "Dell", model: "U27", serial: "" }, { name: "HEADLESS-1" }]),
       ["Dell U27 Unknown @DP-1", "Dell U27 Unknown @DP-2", "Unknown Unknown Unknown @HEADLESS-1"]);
});

test("layoutPlan applies the kept layout of exactly these monitors", () => {
  const p = L.layoutPlan(deskOutputs, deskCopy);
  assert.equal(p.command, "output eDP-1 enable mode 2560x1600@165.000Hz pos 0 0 scale 1.5 transform normal; " +
    "output HDMI-A-1 enable mode 2560x1080@60.000Hz pos 1706 0 scale 1 transform normal");
  assert.equal(p.main, "HDMI-A-1");
  // The monitor on another port: the same layout, by identity.
  const moved = deskOutputs.replace("HDMI-A-1", "DP-2");
  assert.equal(L.layoutPlan(moved, deskCopy).main, "DP-2");
  // The laptop alone: no layout for that set (the default rule applies).
  assert.equal(L.layoutPlan(JSON.stringify([JSON.parse(deskOutputs)[0]]), deskCopy), null);
  // No copy, or a broken one.
  assert.equal(L.layoutPlan(deskOutputs, ""), null);
  assert.equal(L.layoutPlan(deskOutputs, "{"), null);
});

test("layoutPlan turns displays off last and refuses values sway should not get", () => {
  const off = JSON.parse(deskCopy);
  off.layouts[1].displays[0] = { key: "BOE 0x0A1B Unknown", enabled: false };
  const p = L.layoutPlan(deskOutputs, JSON.stringify(off));
  assert.equal(p.command, "output HDMI-A-1 enable mode 2560x1080@60.000Hz pos 1706 0 scale 1 transform normal; output eDP-1 disable");
  for (const bad of [{ scale: 9 }, { transform: "x; exec foot" }, { x: "0; exec foot" }, { width: 1.5 }]) {
    const b = JSON.parse(deskCopy);
    Object.assign(b.layouts[1].displays[1], bad);
    assert.equal(L.layoutPlan(deskOutputs, JSON.stringify(b)), null, JSON.stringify(bad));
  }
  const allOff = JSON.parse(deskCopy);
  allOff.layouts[1].displays.forEach(d => { d.enabled = false; });
  assert.equal(L.layoutPlan(deskOutputs, JSON.stringify(allOff)), null);
  // A connector name sway could misread.
  assert.equal(L.layoutPlan(deskOutputs.replace("eDP-1", "eDP-1;exec"), deskCopy), null);
});

// The main display for the login card: the shell's rule, plus the lid.
// The owner's laptop: sway lists the ultrawide on HDMI first, the
// built-in panel second.
const deskOutputs = JSON.stringify([
  { name: "HDMI-A-1", active: true, rect: { x: 1707, y: 0, width: 2560, height: 1080 } },
  { name: "eDP-1", active: true, rect: { x: 0, y: 0, width: 1707, height: 1067 } },
]);
const deskEdids = { "HDMI-A-1": [800, 340], "eDP-1": [345, 215] };

test("the login card goes to the built-in panel unless chosen", () => {
  assert.equal(L.cardOutput("", deskOutputs, deskEdids, false, []), "eDP-1", "no kept layout: the panel");
  assert.equal(L.cardOutput("HDMI-A-1", deskOutputs, deskEdids, false, []), "HDMI-A-1", "the person's choice in the copy");
  assert.equal(L.cardOutput("DP-9", deskOutputs, deskEdids, false, []), "eDP-1", "a choice not connected");
});

test("a closed lid or a panel off never gets the card", () => {
  assert.equal(L.cardOutput("", deskOutputs, deskEdids, true, []), "HDMI-A-1", "lid closed: the monitor");
  assert.equal(L.cardOutput("eDP-1", deskOutputs, deskEdids, true, []), "HDMI-A-1", "chosen panel, lid closed");
  const panelOff = JSON.stringify([
    { name: "HDMI-A-1", active: true, rect: { width: 2560, height: 1080 } },
    { name: "eDP-1", active: false },
  ]);
  assert.equal(L.cardOutput("eDP-1", panelOff, deskEdids, false, []), "HDMI-A-1", "the panel turned off in the layout");
  // A laptop alone with its lid closed (an external keyboard): the panel
  // is all there is.
  const alone = JSON.stringify([{ name: "eDP-1", active: true, rect: { width: 1707, height: 1067 } }]);
  assert.equal(L.cardOutput("", alone, deskEdids, true, []), "eDP-1");
  assert.equal(L.parseLid("state:      closed\n"), true);
  assert.equal(L.parseLid("state:      open\n"), false);
  assert.equal(L.parseLid(""), false, "no lid (a desktop)");
});

test("without a built-in panel the largest display, as before", () => {
  const two = JSON.stringify([
    { name: "DP-1", active: true, rect: { width: 1920, height: 1080 } },
    { name: "DP-2", active: true, rect: { width: 2560, height: 1440 } },
  ]);
  assert.equal(L.cardOutput("", two, { "DP-1": [527, 296], "DP-2": [597, 336] }, false, []), "DP-2");
  assert.equal(L.cardOutput("", two, {}, false, []), "DP-2", "no EDID sizes: the logical area");
  // A lab's virtual output treated as built-in.
  const lab = JSON.stringify([
    { name: "HEADLESS-1", active: true, rect: { width: 2560, height: 1080 } },
    { name: "Virtual-1", active: true, rect: { width: 1280, height: 800 } },
  ]);
  assert.equal(L.cardOutput("", lab, {}, false, ["Virtual-1"]), "Virtual-1");
  assert.equal(L.isInternal("eDP-1", []), true);
  assert.equal(L.isInternal("DSI-1", []), true);
  assert.equal(L.isInternal("DP-1", []), false);
});
