# basalt-shell: daemon (Go), shell UI (Quickshell QML), themes, session files.
PREFIX ?= /usr/local
SYSCONFDIR ?= /etc
# polkit only reads /usr/share/polkit-1, and the policy names the helper's path.
POLKITDIR ?= /usr/share/polkit-1
LIBEXECDIR ?= /usr/libexec
DESTDIR ?=
VERSION := $(shell cat VERSION)
GO ?= go
GOFLAGS ?= -trimpath
BUILD := build

.PHONY: check-skill-files all build test test-greeter test-js test-qml ci vet install install-greeter uninstall clean rpm selinux install-selinux help

all: build

help:
	@echo "make build | test | ci | install [PREFIX=/usr/local DESTDIR=] | selinux | install-selinux | rpm | clean"
	@echo "scripts/install.sh --user | --system   install with dependencies (see README)"
	@echo "scripts/try-nested.sh [sway|niri]      run a session in a window of your desktop"

build:
	mkdir -p $(BUILD)
	$(GO) build $(GOFLAGS) -ldflags "-X main.version=$(VERSION)" -o $(BUILD)/basalt-shell ./cmd/basalt-shell
	$(GO) build $(GOFLAGS) -ldflags "-X main.version=$(VERSION)" -o $(BUILD)/basalt-shelld ./cmd/basalt-shelld
	$(GO) build $(GOFLAGS) -o $(BUILD)/basalt-shell-ui-launch ./cmd/basalt-shell-ui-launch
	$(GO) build $(GOFLAGS) -o $(BUILD)/basalt-settings-launch ./cmd/basalt-settings-launch
	$(GO) build $(GOFLAGS) -o $(BUILD)/basalt-vm-cursor ./cmd/basalt-vm-cursor
	$(GO) build $(GOFLAGS) -o $(BUILD)/basalt-greetd-cancel ./cmd/basalt-greetd-cancel
	$(GO) build $(GOFLAGS) -o $(BUILD)/basalt-greetd-ipc ./cmd/basalt-greetd-ipc
	$(GO) build $(GOFLAGS) -o $(BUILD)/basalt-greeter-displays ./cmd/basalt-greeter-displays
	$(GO) build $(GOFLAGS) -ldflags "-X main.version=$(VERSION)" -o $(BUILD)/basalt-voiced ./cmd/basalt-voiced
	$(GO) build $(GOFLAGS) -o $(BUILD)/basalt-voice-get ./cmd/basalt-voice-get
	# The skills worker, four distinct builds (see install): each embeds its
	# own program name, so no two files are identical.
	for p in basalt-skill basalt-skill-index basalt-skill-send basalt-skill-files; do \
		$(GO) build $(GOFLAGS) -ldflags "-X main.program=$$p" -o $(BUILD)/$$p ./cmd/basalt-skill || exit 1; \
	done

# The Go tests in an environment without the session's sockets and with a
# fake HOME (scripts/test-env.sh; CONTRIBUTING.md, Tests).
test:
	$(GO) vet ./...
	GO=$(GO) scripts/test-env.sh $(GO) test ./...
	@if command -v node >/dev/null 2>&1; then $(MAKE) test-js; else echo "node not found: JavaScript tests skipped (make test-js)"; fi

# The JavaScript logic with Node's test runner: the greeter's
# (greeter/logic.js) and the lock screen's (shell/lock.js, and the rules of
# shell/Lock.qml that keep the session locked until PAM says yes).
test-js: test-greeter
	node --test shell/tests/*.test.js

test-greeter:
	node --test greeter/tests/*.test.js

# The shell's QML tests (shell/tests/qml) under Quickshell, offscreen.
test-qml:
	scripts/qml-test.sh

# The four skill programs must stay four files (DIR: an installed
# libexec/basalt-shell, a DESTDIR tree or the RPM build root).
check-skill-files:
	scripts/check-skill-files.sh $(DESTDIR)$(PREFIX)/libexec/basalt-shell

install:
	test -x $(BUILD)/basalt-shell || $(MAKE) build
	install -Dm755 $(BUILD)/basalt-shell $(DESTDIR)$(PREFIX)/bin/basalt-shell
	install -Dm755 $(BUILD)/basalt-shelld $(DESTDIR)$(PREFIX)/bin/basalt-shelld
	install -Dm755 $(BUILD)/basalt-shell-ui-launch $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-shell-ui-launch
	# Settings, a program of its own (docs/design.md): its launcher is the
	# entry point of the SELinux domain basalt_settings_t.
	install -Dm755 $(BUILD)/basalt-settings-launch $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-settings-launch
	install -Dm755 bin/basalt-settings $(DESTDIR)$(PREFIX)/bin/basalt-settings
	install -Dm755 $(BUILD)/basalt-vm-cursor $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-vm-cursor
	install -Dm755 $(BUILD)/basalt-greetd-cancel $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-greetd-cancel
	install -Dm755 $(BUILD)/basalt-greetd-ipc $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-greetd-ipc
	install -Dm755 $(BUILD)/basalt-voiced $(DESTDIR)$(PREFIX)/bin/basalt-voiced
	# The skills worker, four programs: four files, four SELinux types (read
	# content, index documents, send one confirmed e-mail, rename files
	# inside a grant); each job kind runs only in its own program. They are
	# four different builds, never copies or hard links of one file (one
	# inode carries one label): scripts/check-skill-files.sh checks it.
	install -Dm755 $(BUILD)/basalt-skill $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-skill
	install -Dm755 $(BUILD)/basalt-skill-index $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-skill-index
	install -Dm755 $(BUILD)/basalt-skill-send $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-skill-send
	install -Dm755 $(BUILD)/basalt-skill-files $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-skill-files
	# The downloader of a catalog voice a person chose (its own domain).
	install -Dm755 $(BUILD)/basalt-voice-get $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-voice-get
	install -Dm644 config/systemd/basalt-voice.service $(DESTDIR)$(PREFIX)/lib/systemd/user/basalt-voice.service
	install -Dm644 config/systemd/80-basalt-shell.preset $(DESTDIR)$(PREFIX)/lib/systemd/user-preset/80-basalt-shell.preset
	install -Dm644 config/voice/voice.conf $(DESTDIR)$(SYSCONFDIR)/basalt/voice.conf
	install -Dm644 config/voice/desktop-models.conf $(DESTDIR)$(SYSCONFDIR)/basalt/desktop-models.conf
	install -Dm644 config/pam/basalt-lock $(DESTDIR)$(SYSCONFDIR)/pam.d/basalt-lock
	install -Dm755 bin/basalt-shell-ui $(DESTDIR)$(PREFIX)/bin/basalt-shell-ui
	install -Dm755 bin/basalt-session $(DESTDIR)$(PREFIX)/bin/basalt-session
	install -Dm755 bin/basalt-lock $(DESTDIR)$(PREFIX)/bin/basalt-lock
	install -Dm755 bin/basalt-brightness $(DESTDIR)$(PREFIX)/bin/basalt-brightness
	install -Dm755 bin/basalt-session-init $(DESTDIR)$(PREFIX)/bin/basalt-session-init
	install -d $(DESTDIR)$(PREFIX)/share/basalt-shell/qml/wallpapers $(DESTDIR)$(PREFIX)/share/basalt-shell/themes
	install -m644 shell/*.qml shell/*.js $(DESTDIR)$(PREFIX)/share/basalt-shell/qml/
	# The version of what is installed: the UI's (build.js) and the
	# daemon's check for an upgrade under a running session.
	printf 'var version = "%s";\n' '$(VERSION)' >$(DESTDIR)$(PREFIX)/share/basalt-shell/qml/build.js
	printf '%s\n' '$(VERSION)' >$(DESTDIR)$(PREFIX)/share/basalt-shell/version
	# Features the system assistant looks for: update-check = the desktop
	# shows the assistant's report about the update check as a
	# notification itself, and withdraws it (basalt-os docs/updates.md).
	install -d $(DESTDIR)$(PREFIX)/share/basalt-shell/features
	printf 'shown by Settings, Updates and channels and the notification daemon\n' >$(DESTDIR)$(PREFIX)/share/basalt-shell/features/update-check
	install -m644 shell/wallpapers/* $(DESTDIR)$(PREFIX)/share/basalt-shell/qml/wallpapers/
	install -m644 themes/*.json $(DESTDIR)$(PREFIX)/share/basalt-shell/themes/
	install -d $(DESTDIR)$(PREFIX)/share/basalt-shell/locale
	install -m644 locale/*.json $(DESTDIR)$(PREFIX)/share/basalt-shell/locale/
	install -Dm644 config/sway/config $(DESTDIR)$(PREFIX)/share/basalt-shell/sway/config
	install -Dm644 config/niri/config.kdl $(DESTDIR)$(PREFIX)/share/basalt-shell/niri/config.kdl
	install -Dm644 config/niri/basalt-theme.kdl $(DESTDIR)$(PREFIX)/share/basalt-shell/niri/basalt-theme.kdl
	install -Dm644 config/niri/basalt-keyboard.kdl $(DESTDIR)$(PREFIX)/share/basalt-shell/niri/basalt-keyboard.kdl
	install -Dm644 config/niri/basalt-shortcuts.kdl $(DESTDIR)$(PREFIX)/share/basalt-shell/niri/basalt-shortcuts.kdl
	install -Dm644 config/niri/basalt-pointer.kdl $(DESTDIR)$(PREFIX)/share/basalt-shell/niri/basalt-pointer.kdl
	install -Dm644 config/sway/shortcuts.conf $(DESTDIR)$(PREFIX)/share/basalt-shell/sway/shortcuts.conf
	install -Dm644 config/portals/xdpw-config $(DESTDIR)$(PREFIX)/share/basalt-shell/portals/xdpw-config
	install -Dm644 config/applications/org.basalt.Settings.desktop $(DESTDIR)$(PREFIX)/share/applications/org.basalt.Settings.desktop
	install -Dm644 config/applications/org.basalt.Screenshot.desktop $(DESTDIR)$(PREFIX)/share/applications/org.basalt.Screenshot.desktop
	install -Dm644 config/sessions/basalt-sway.desktop $(DESTDIR)$(PREFIX)/share/wayland-sessions/basalt-sway.desktop
	install -Dm644 config/sessions/basalt-niri.desktop $(DESTDIR)$(PREFIX)/share/wayland-sessions/basalt-niri.desktop
	install -Dm644 config/portals/sway-portals.conf $(DESTDIR)$(SYSCONFDIR)/xdg/xdg-desktop-portal/sway-portals.conf
	install -Dm644 config/portals/niri-portals.conf $(DESTDIR)$(SYSCONFDIR)/xdg/xdg-desktop-portal/niri-portals.conf
	install -Dm644 config/systemd/basalt-session.target $(DESTDIR)$(PREFIX)/lib/systemd/user/basalt-session.target
	install -Dm644 config/systemd/basalt-headless.service $(DESTDIR)$(PREFIX)/lib/systemd/user/basalt-headless.service
	sed 's|=/usr/|=$(PREFIX)/|' config/systemd/xdg-desktop-portal-wlr.service.d/basalt-shell.conf >$(BUILD)/xdpw-basalt-shell.conf
	install -Dm644 $(BUILD)/xdpw-basalt-shell.conf $(DESTDIR)$(PREFIX)/lib/systemd/user/xdg-desktop-portal-wlr.service.d/basalt-shell.conf
	# The daemon and the UI of a desktop session (basalt-shell-ui start,
	# restart), and its idle lock (basalt-session-init starts it, the
	# daemon restarts it after a change of Settings, Screen lock), with the
	# programs of this prefix.
	for u in basalt-shelld basalt-shell-ui basalt-idle; do \
		sed 's|=/usr/|=$(PREFIX)/|' config/systemd/$$u.service >$(BUILD)/$$u.service && \
		install -Dm644 $(BUILD)/$$u.service $(DESTDIR)$(PREFIX)/lib/systemd/user/$$u.service || exit 1; \
	done
	install -Dm755 libexec/assistant-read $(DESTDIR)$(LIBEXECDIR)/basalt-shell/assistant-read
	# The idle lock's script (basalt-idle.service runs it from this prefix).
	install -Dm755 libexec/basalt-idle $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-idle
	# The login screen's copy of a kept display layout (pkexec, polkit
	# action org.openbasalt.shell.greeter-displays).
	install -Dm755 $(BUILD)/basalt-greeter-displays $(DESTDIR)$(LIBEXECDIR)/basalt-shell/basalt-greeter-displays
	install -Dm644 config/polkit/org.openbasalt.shell.policy $(DESTDIR)$(POLKITDIR)/actions/org.openbasalt.shell.policy
	install -Dm644 config/polkit/50-basalt-shell.rules $(DESTDIR)$(POLKITDIR)/rules.d/50-basalt-shell.rules
	$(MAKE) install-greeter

# The login screen (basalt-greeter): QML, catalogs, its sway configuration,
# the launchers greetd runs, its configuration and runtime directories.
install-greeter:
	install -d $(DESTDIR)$(PREFIX)/share/basalt-greeter/qml $(DESTDIR)$(PREFIX)/share/basalt-greeter/locale $(DESTDIR)$(LIBEXECDIR)/basalt-greeter
	install -m644 greeter/*.qml greeter/*.js $(DESTDIR)$(PREFIX)/share/basalt-greeter/qml/
	install -m644 greeter/locale/*.json $(DESTDIR)$(PREFIX)/share/basalt-greeter/locale/
	install -m644 greeter/sway.conf $(DESTDIR)$(PREFIX)/share/basalt-greeter/sway.conf
	install -m755 greeter/bin/greeter-session greeter/bin/basalt-greeter greeter/bin/greeter-ui greeter/bin/nvidia-nodes $(DESTDIR)$(LIBEXECDIR)/basalt-greeter/
	install -Dm644 config/greeter/greeter.conf $(DESTDIR)$(SYSCONFDIR)/basalt/greeter.conf
	install -Dm644 config/greeter/basalt-greeter.tmpfiles $(DESTDIR)$(PREFIX)/lib/tmpfiles.d/basalt-greeter.conf

uninstall:
	rm -rf $(DESTDIR)$(PREFIX)/share/basalt-shell $(DESTDIR)$(LIBEXECDIR)/basalt-shell
	rm -f $(DESTDIR)$(PREFIX)/bin/basalt-shell $(DESTDIR)$(PREFIX)/bin/basalt-shelld $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-shell-ui-launch $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-settings-launch $(DESTDIR)$(PREFIX)/bin/basalt-settings $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-vm-cursor $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-greetd-cancel $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-greetd-ipc $(DESTDIR)$(PREFIX)/bin/basalt-shell-ui $(DESTDIR)$(PREFIX)/bin/basalt-session $(DESTDIR)$(PREFIX)/bin/basalt-lock $(DESTDIR)$(PREFIX)/bin/basalt-brightness $(DESTDIR)$(PREFIX)/bin/basalt-session-init $(DESTDIR)$(PREFIX)/libexec/basalt-shell/basalt-idle
	rm -f $(DESTDIR)$(PREFIX)/share/applications/org.basalt.Settings.desktop
	rm -f $(DESTDIR)$(PREFIX)/share/applications/org.basalt.Screenshot.desktop
	rm -f $(DESTDIR)$(PREFIX)/share/wayland-sessions/basalt-sway.desktop $(DESTDIR)$(PREFIX)/share/wayland-sessions/basalt-niri.desktop
	rm -f $(DESTDIR)$(SYSCONFDIR)/xdg/xdg-desktop-portal/sway-portals.conf $(DESTDIR)$(SYSCONFDIR)/xdg/xdg-desktop-portal/niri-portals.conf
	rm -f $(DESTDIR)$(PREFIX)/lib/systemd/user/basalt-session.target $(DESTDIR)$(PREFIX)/lib/systemd/user/basalt-headless.service
	rm -f $(DESTDIR)$(PREFIX)/lib/systemd/user/basalt-idle.service
	rm -f $(DESTDIR)$(PREFIX)/lib/systemd/user/xdg-desktop-portal-wlr.service.d/basalt-shell.conf
	rm -f $(DESTDIR)$(PREFIX)/lib/systemd/user/basalt-voice.service $(DESTDIR)$(PREFIX)/lib/systemd/user-preset/80-basalt-shell.preset
	rm -f $(DESTDIR)$(POLKITDIR)/actions/org.openbasalt.shell.policy $(DESTDIR)$(POLKITDIR)/rules.d/50-basalt-shell.rules
	rm -f $(DESTDIR)$(SYSCONFDIR)/pam.d/basalt-lock
	rm -rf $(DESTDIR)$(PREFIX)/share/basalt-greeter $(DESTDIR)$(LIBEXECDIR)/basalt-greeter
	rm -f $(DESTDIR)$(PREFIX)/lib/tmpfiles.d/basalt-greeter.conf

# SELinux modules basalt_shell and basalt_greeter: need selinux-policy-devel
# and the agent family's base module interface (basalt-agent-selinux installs
# basalt_agent_base.if), or scripts/build-selinux.sh in a Fedora container.
selinux:
	mkdir -p $(BUILD)/selinux
	cp selinux/*.te selinux/*.if selinux/*.fc $(BUILD)/selinux/
	$(MAKE) -C $(BUILD)/selinux -f /usr/share/selinux/devel/Makefile basalt_shell.pp basalt_greeter.pp

install-selinux:
	semodule -i $(BUILD)/selinux/basalt_shell.pp $(BUILD)/selinux/basalt_greeter.pp
	restorecon -F $(PREFIX)/bin/basalt-shell $(PREFIX)/bin/basalt-shelld $(PREFIX)/libexec/basalt-shell/basalt-shell-ui-launch \
		$(PREFIX)/libexec/basalt-shell/basalt-settings-launch \
		$(PREFIX)/bin/basalt-voiced $(PREFIX)/libexec/basalt-shell/basalt-skill $(PREFIX)/libexec/basalt-shell/basalt-skill-index \
		$(PREFIX)/libexec/basalt-shell/basalt-skill-send $(PREFIX)/libexec/basalt-shell/basalt-skill-files \
		$(PREFIX)/libexec/basalt-shell/basalt-voice-get

rpm:
	scripts/build-rpm.sh

# What CI runs: make test, qmllint, ShellCheck and actionlint in a Fedora
# container (scripts/ci/check.sh; PODMAN="sudo podman" on the runner).
ci:
	scripts/ci/check.sh --container

clean:
	rm -rf $(BUILD)
