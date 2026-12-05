#!/usr/bin/python3
"""Lab Chat: a small GTK 4 app for lab/notifications. It owns a window
(app id org.example.LabChat) and sends notifications the ways real apps
do, then writes what it was told to a log, one line per event:

  activate token=T            org.freedesktop.Application.Activate
  action NAME PARAM token=T   org.freedesktop.Application.ActivateAction
  fdo-action ACTION token=T   org.freedesktop.Notifications.ActionInvoked
  portal-signal ACTION        org.freedesktop.portal.Notification.ActionInvoked
  sent KIND ID                a notification it sent

T is the xdg-activation token it was given ("none" when none). Each event
presents the window, as an app does when its notification is clicked
(gtk_window_present: GTK asks the compositor for the focus).

  labchat                 start (the first instance keeps running)
  labchat fdo [--no-default] [--no-entry]
                          org.freedesktop.Notifications.Notify directly, with
                          a default action and a "Mark as read" button, the
                          desktop-entry hint and an empty app name (as a
                          native app that names itself by its entry)
  labchat portal-gapp     the notification portal, as GApplication does:
                          default-action app.open-chat("general") and a
                          button app.mark-read
  labchat portal-libnotify
                          the notification portal, as libnotify does inside
                          a Flatpak (Slack, Electron): default-action
                          "default", no buttons, an image as its icon

Portal notifications go out on a private connection registered with the
host registry under the app id (org.freedesktop.host.portal.Registry), as a
sandboxed app's would carry the app id. Lab only; not installed.
"""
import os
import struct
import sys
import zlib

import gi

gi.require_version("Gtk", "4.0")
from gi.repository import Gio, GLib, Gtk  # noqa: E402

APP_ID = os.environ.get("LABCHAT_ID", "org.example.LabChat")
LOG = os.environ.get("LABCHAT_LOG", "/tmp/labchat.log")


def log(line):
    with open(LOG, "a", encoding="utf-8") as f:
        f.write(line + "\n")


def token_of(platform_data):
    if platform_data is None:
        return "none"
    t = platform_data.lookup_value("activation-token", None)
    return t.get_string() if t is not None else "none"


class LabChat(Gtk.Application):
    def __init__(self):
        super().__init__(application_id=APP_ID, flags=Gio.ApplicationFlags.HANDLES_COMMAND_LINE)
        self.win = None
        self.token = "none"
        self.fdo_tokens = {}
        self.fdo_ids = set()
        self.portal = None
        self.n = 0

    def do_before_emit(self, platform_data):
        self.token = token_of(platform_data)
        Gtk.Application.do_before_emit(self, platform_data)

    def do_startup(self):
        Gtk.Application.do_startup(self)
        for name, ptype in (("open-chat", GLib.VariantType.new("s")), ("mark-read", None)):
            a = Gio.SimpleAction.new(name, ptype)
            a.connect("activate", self.on_action)
            self.add_action(a)
        self.win = Gtk.ApplicationWindow(application=self, title=os.environ.get("LABCHAT_TITLE", "Lab Chat"))
        self.win.set_default_size(640, 400)
        self.win.set_child(Gtk.Label(label=self.win.get_title()))
        bus = self.get_dbus_connection()
        bus.signal_subscribe("org.freedesktop.Notifications", "org.freedesktop.Notifications", None,
                             "/org/freedesktop/Notifications", None, Gio.DBusSignalFlags.NONE, self.on_fdo_signal)
        self.hold()

    def present(self):
        self.win.present()

    def do_activate(self):
        log("activate token=%s" % self.token)
        self.present()

    def on_action(self, action, param):
        log("action %s %s token=%s" % (action.get_name(), param.unpack() if param is not None else "-", self.token))
        self.present()

    def on_fdo_signal(self, conn, sender, path, iface, signal, params):
        if signal == "ActivationToken":
            nid, tok = params.unpack()
            self.fdo_tokens[nid] = tok
        elif signal == "ActionInvoked":
            nid, action = params.unpack()
            if nid in self.fdo_ids:
                log("fdo-action %s token=%s" % (action, self.fdo_tokens.get(nid, "none")))
                self.present()

    def on_portal_signal(self, conn, sender, path, iface, signal, params):
        if signal == "ActionInvoked":
            _id, action, _param = params.unpack()
            log("portal-signal %s" % action)
            self.present()

    def portal_conn(self):
        if self.portal is not None:
            return self.portal
        addr = Gio.dbus_address_get_for_bus_sync(Gio.BusType.SESSION, None)
        c = Gio.DBusConnection.new_for_address_sync(
            addr, Gio.DBusConnectionFlags.AUTHENTICATION_CLIENT | Gio.DBusConnectionFlags.MESSAGE_BUS_CONNECTION, None, None)
        # The first call on the connection names the app, as a sandboxed
        # app's id is known to the portal.
        c.call_sync("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop",
                    "org.freedesktop.host.portal.Registry", "Register",
                    GLib.Variant("(sa{sv})", (APP_ID, {})), None, Gio.DBusCallFlags.NONE, 5000, None)
        c.signal_subscribe("org.freedesktop.portal.Desktop", "org.freedesktop.portal.Notification", "ActionInvoked",
                           "/org/freedesktop/portal/desktop", None, Gio.DBusSignalFlags.NONE, self.on_portal_signal)
        self.portal = c
        return c

    def send_portal(self, kind):
        self.n += 1
        nid = "lab-%d" % self.n
        n = {"title": GLib.Variant("s", "Ana in #general"),
             "body": GLib.Variant("s", "A message from the lab. " * (12 if kind == "portal-libnotify" else 1))}
        if kind == "portal-gapp":
            n["default-action"] = GLib.Variant("s", "app.open-chat")
            n["default-action-target"] = GLib.Variant("s", "general")
            n["buttons"] = GLib.Variant("aa{sv}", [{"label": GLib.Variant("s", "Mark as read"),
                                                   "action": GLib.Variant("s", "app.mark-read")}])
        else:
            # libnotify inside a sandbox: "default" names the default
            # action; an image (PNG bytes) is the notification's icon.
            n["default-action"] = GLib.Variant("s", "default")
            n["icon"] = Gio.BytesIcon.new(GLib.Bytes.new(PNG)).serialize()
        self.portal_conn().call_sync("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop",
                                     "org.freedesktop.portal.Notification", "AddNotification",
                                     GLib.Variant("(sa{sv})", (nid, n)), None, Gio.DBusCallFlags.NONE, 5000, None)
        log("sent %s %s" % (kind, nid))

    def send_fdo(self, default=True, entry=True):
        actions = (["default", ""] if default else []) + ["mark-read", "Mark as read"]
        hints = {"desktop-entry": GLib.Variant("s", APP_ID)} if entry else {}
        app_name = "" if entry else "Lab Chat"
        r = self.get_dbus_connection().call_sync(
            "org.freedesktop.Notifications", "/org/freedesktop/Notifications", "org.freedesktop.Notifications", "Notify",
            GLib.Variant("(susssasa{sv}i)", (app_name, 0, "", "Build finished", "The lab's build is done.", actions, hints, 0)),
            GLib.VariantType.new("(u)"), Gio.DBusCallFlags.NONE, 5000, None)
        nid = r.unpack()[0]
        self.fdo_ids.add(nid)
        log("sent fdo %d" % nid)

    def do_command_line(self, cmd):
        args = cmd.get_arguments()[1:]
        try:
            if not args:
                self.activate()
            elif args[0] == "fdo":
                self.send_fdo(default="--no-default" not in args, entry="--no-entry" not in args)
            elif args[0] in ("portal-gapp", "portal-libnotify"):
                self.send_portal(args[0])
            else:
                cmd.printerr("unknown command %s\n" % args[0])
                return 2
        except GLib.Error as e:
            log("error %s" % e.message)
            cmd.printerr(e.message + "\n")
            return 1
        return 0


def png(size=32, rgb=(0xA3, 0x47, 0x2E)):
    """A square PNG of one color: the "avatar" of a portal notification."""
    def chunk(kind, data):
        c = struct.pack(">I", len(data)) + kind + data
        return c + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)
    row = b"\x00" + bytes(rgb) * size
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(row * size)) + chunk(b"IEND", b""))


PNG = png()

if __name__ == "__main__":
    sys.exit(LabChat().run(sys.argv))
