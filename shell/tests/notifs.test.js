// Tests of shell/notifs.js: a notification's buttons, its default
// action, its name before the daemon answers, and whether a click does
// anything. Run with Node's test runner: `make test-js` or
// `node --test shell/tests/`.
"use strict";
const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const N = vm.createContext({});
vm.runInContext(fs.readFileSync(path.join(__dirname, "..", "notifs.js"), "utf8"), N);
const plain = v => JSON.parse(JSON.stringify(v));

test("the portal's default action with an empty label is not a button", () => {
  // What xdg-desktop-portal-gtk sends for a Flatpak app's notification
  // with a default action (Slack's): ["default", ""].
  const acts = [{ id: "default", text: "" }];
  assert.deepEqual(plain(N.buttons(acts)), []);
  assert.equal(N.hasDefault(acts), true);
});

test("the default action is never a button, even with a label", () => {
  // notify-send --action=default=Open, libnotify's "default" action.
  assert.deepEqual(plain(N.buttons([{ id: "default", text: "Open" }])), []);
});

test("actions without a label and inline-reply are not buttons; the others are, trimmed", () => {
  const acts = [{ id: "default", text: "" }, { id: "app.mark-read", text: " Mark as read " }, { id: "blank", text: "  " },
                { id: "none" }, { id: "inline-reply", text: "Reply" }, { id: "app.archive", text: "Archive" }];
  assert.deepEqual(plain(N.buttons(acts)), [{ id: "app.mark-read", text: "Mark as read" }, { id: "app.archive", text: "Archive" }]);
  assert.equal(N.hasDefault(acts), true);
  assert.equal(N.hasDefault(acts.slice(1)), false);
});

test("the shell's own buttons keep their page, report or program", () => {
  const b = N.buttons([{ id: "open", text: "Open", page: "drivers" }, { id: "open-folder", text: "Open folder", run: ["xdg-open", "/tmp"] }]);
  assert.equal(b[0].page, "drivers");
  assert.deepEqual(plain(b[1].run), ["xdg-open", "/tmp"]);
});

test("the name before the daemon answers: never a generic App", () => {
  assert.equal(N.shownName("", "Slack"), "Slack");
  assert.equal(N.shownName("  ", "Slack"), "Slack");
  assert.equal(N.shownName("Firefox", "Firefox"), "Firefox");
  assert.equal(N.shownName("", ""), "");
});

test("a click does something only with a default action of a live notification, or a window of its app", () => {
  const items = [{ id: "com.slack.Slack", running: true }, { id: "org.mozilla.firefox", running: false }];
  // A live notification with a default action: the app is told.
  assert.equal(N.canActivate({ hasDefault: true, live: true, appId: "" }, []), true);
  assert.equal(N.clickKind({ hasDefault: true, live: true }), "default");
  // Its app closed it: its window still comes forward.
  assert.equal(N.canActivate({ hasDefault: true, live: false, appId: "com.slack.Slack" }, items), true);
  assert.equal(N.clickKind({ hasDefault: true, live: false }), "focus");
  // No default action: the app's window, when it has one.
  assert.equal(N.canActivate({ hasDefault: false, live: true, appId: "com.slack.Slack" }, items), true);
  assert.equal(N.canActivate({ hasDefault: false, live: true, appId: "org.mozilla.firefox" }, items), false);
  // An app that is no longer running, an app the shell could not name.
  assert.equal(N.canActivate({ hasDefault: true, live: false, appId: "org.example.Gone" }, items), false);
  assert.equal(N.canActivate({ hasDefault: false, live: true, appId: "" }, items), false);
  // The shell's and the agents' notifications: their buttons only.
  assert.equal(N.canActivate({ agent: true, hasDefault: true, live: true }, items), false);
  assert.equal(N.canActivate(null, items), false);
});
