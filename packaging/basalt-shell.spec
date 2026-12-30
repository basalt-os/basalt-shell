# Go binaries built with -trimpath; no separate debuginfo for the prototype.
%global debug_package %{nil}
%global selinuxtype targeted
# No hard link pass over the build root: the four skill programs under
# libexec/basalt-shell have four SELinux types, and one inode carries one
# label (they are distinct builds anyway; %%check fails on shared inodes).
%global __os_install_post_hardlink %{nil}
%global __brp_linkdupes %{nil}

Name:           basalt-shell
Version:        %{basalt_version}
Release:        1%{?dist}
Summary:        Basalt OS desktop shell: AI-coordinated, themeable, compositor-agnostic
License:        Apache-2.0 AND CC-BY-SA-4.0
URL:            https://github.com/basalt-os/basalt-shell
Source0:        basalt-shell-%{version}.tar.gz

# Go: built with the official Go release named by go.mod (go 1.27.4), not
# Fedora's golang, which can lag behind Go's security releases. The build
# scripts (scripts/build-rpm.sh here, packages/basalt-shell/build.sh in
# basalt-os) put a checksum-verified copy first in PATH; nothing is
# downloaded here.
BuildRequires:  make
BuildRequires:  systemd-rpm-macros
BuildRequires:  selinux-policy-devel
# The agent family's base module (its interface file).
BuildRequires:  basalt-agent-selinux
BuildRequires:  bzip2
# %%check validates the AppStream metadata and the desktop entries.
BuildRequires:  appstream
BuildRequires:  desktop-file-utils

# The desktop shows the system assistant's report about the update check
# itself (the file /usr/share/basalt-shell/features/update-check says so
# to the assistant, which otherwise has basalt-notify show it).
Provides:       basalt-shell(update-check) = 1
Requires:       quickshell
Requires:       sway
# The session's background from sway's first frame (bin/basalt-session).
Requires:       swaybg
Requires:       xdg-desktop-portal
Requires:       xdg-desktop-portal-gtk
Requires:       polkit
# gsettings (application appearance).
Requires:       /usr/bin/gsettings
Requires:       (%{name}-selinux = %{version}-%{release} if selinux-policy-%{selinuxtype})
# Agents' last resort (screen capture, virtual keyboard) and the headless
# session's VNC view.
Requires:       grim
Requires:       wtype
Recommends:     wayvnc
# Qt 5 and Qt 6 apps follow the theme; the keyring unlocks at login
# (greetd's PAM stack already lists pam_gnome_keyring as optional).
Requires:       qt6ct
Requires:       qt5ct
Requires:       gnome-keyring
Requires:       gnome-keyring-pam
# Settings, Keyboard: the layouts, variants and options of the XKB
# registry (rules/evdev.xml) and their translated names.
Requires:       xkeyboard-config
# The read-only skills: PDF text (poppler), the browse skill (headless
# Chromium). Speech: basalt-voice (whisper.cpp) and the PipeWire tools.
Requires:       poppler-utils
Requires:       pipewire-utils
Recommends:     chromium
Recommends:     basalt-voice
# Spoken answers: the Piper text-to-speech program (GPL-3.0-or-later, a
# separate program the voice service runs).
Recommends:     basalt-voice-piper
Recommends:     xdg-desktop-portal-wlr
Recommends:     xdg-desktop-portal-gnome
Recommends:     adw-gtk3-theme
# Qt title bars matching GTK 4 and libadwaita (client-side decorations).
Recommends:     qt6-qtwayland-adwaita-decoration
Recommends:     qadwaitadecorations-qt5
Recommends:     rsms-inter-fonts
Recommends:     jetbrains-mono-fonts
Recommends:     swayidle
# The lock screen's fallback when the shell UI is not running (basalt-lock).
Requires:       swaylock
# Brightness keys and the quick settings slider (basalt-brightness).
Requires:       brightnessctl
# Bluetooth (the panel, quick settings, Settings, the pairing agent):
# BlueZ on the system bus. Without it the shell says the service is not
# there and the rest works.
Recommends:     bluez
# The screenshot tool copies to the clipboard (Enter, its default).
Requires:       wl-clipboard
Recommends:     cliphist
Recommends:     slurp
Recommends:     foot
Recommends:     dbus-daemon

%description
The Basalt OS desktop shell: panel, launcher, notifications, quick
settings, an "Ask the system" command bar and an activity feed, drawn with
Quickshell from one set of design tokens that end users can change live.
A daemon exposes the desktop as typed actions over a local socket and an
MCP server; every change an agent asks for waits for the person's
confirmation and is audited. Runs on sway (the default, also headless
for agents) and niri.

%package niri
Summary:        Basalt shell session on niri (optional)
Requires:       %{name} = %{version}-%{release}
BuildArch:      noarch
Requires:       niri
Requires:       xwayland-satellite

%description niri
The Basalt shell on niri, a scrollable-tiling Wayland compositor: the
"Basalt (niri)" login session, its compositor configuration and portal
settings. Optional: the default session is Basalt on sway (SwayFX).

%package -n basalt-desktop
Summary:        Basalt OS desktop edition: the Basalt session, login screen and default apps
BuildArch:      noarch
Requires:       %{name} = %{version}-%{release}
Requires:       (%{name}-selinux = %{version}-%{release} if selinux-policy-%{selinuxtype})
# The session's compositor: SwayFX (Provides sway) from the Basalt repository.
# 0.6-3 and later: the pointer lands where windows are drawn, and the
# windows' own maximize and minimize buttons reach the shell. basalt-shell
# itself runs on an older one too, without those, so only the desktop asks
# for it and an upgrade brings both.
Requires:       swayfx >= 0.6-3
Requires:       greetd
# The login screen (tuigreet comes with it, as the text fallback).
Requires:       basalt-greeter = %{version}-%{release}
Requires:       xorg-x11-server-Xwayland
Requires:       xdg-desktop-portal-wlr
Requires:       xdg-desktop-portal-gtk
Requires:       pipewire
Requires:       pipewire-pulseaudio
Requires:       wireplumber
Requires:       mesa-dri-drivers
Requires:       mesa-vulkan-drivers
Requires:       upower
Requires:       NetworkManager
# Wi-Fi: NetworkManager's Wi-Fi plugin and the supplicant it drives. The
# server system has neither, and without them a laptop has no Wi-Fi at all
# after the first boot (the vendor firmware comes from the installer's
# package set).
Requires:       NetworkManager-wifi
Requires:       wpa_supplicant
# Joining networks: quick settings lists Wi-Fi networks through nmcli; the
# "Network settings" button opens nm-connection-editor (hidden networks,
# 802.1X, VPN, static addresses), or nmtui in a terminal.
Requires:       NetworkManager-tui
Requires:       nm-connection-editor
Requires:       xdg-user-dirs
Requires:       xdg-utils
Requires:       adwaita-icon-theme
Requires:       adwaita-cursor-theme
Requires:       adw-gtk3-theme
Requires:       qt6-qtwayland
Requires:       qt6-qtwayland-adwaita-decoration
Requires:       qadwaitadecorations-qt5
Requires:       rsms-inter-fonts
Requires:       jetbrains-mono-fonts
Requires:       google-noto-sans-fonts
Requires:       google-noto-emoji-fonts
Requires:       swayidle
Requires:       swaylock
Requires:       wl-clipboard
# Daily work: Flatpak with Flathub (the remote is shipped below), GCR's SSH
# agent and passphrase dialog (the session sets SSH_AUTH_SOCK), archives
# (tar, unzip: JetBrains Toolbox and most downloads), git.
Requires:       flatpak
Requires:       gcr
Requires:       tar
Requires:       unzip
Requires:       git-core
# AppImages built with the older runtime need libfuse 2 (fuse3 is already
# there for the current runtime).
Requires:       fuse-libs
# Default apps: terminal, file manager, text editor, browser.
Requires:       foot
Requires:       nautilus
Requires:       gnome-text-editor
Requires:       firefox
# Voice works out of the box: the speech-to-text program and the consented
# model downloads (the desktop offers the speech model for the person's
# language, and the assistant's local model when a skill needs it).
Requires:       basalt-voice
Requires:       basalt-models
Recommends:     basalt-llm
Recommends:     basalt-llm-selinux
Requires(post): systemd

%description -n basalt-desktop
The Basalt OS desktop edition on top of the server system: the Basalt
shell on SwayFX, the greetd login screen (basalt-greeter) starting it, portals,
PipeWire, fonts and themes so GTK and Qt apps follow the shell, the
default apps (foot, Files, Text Editor, Firefox), Flatpak with the
Flathub remote, and GCR's SSH agent. The graphical target is
set by the installer.

%package -n basalt-desktop-gnome-fallback
Summary:        GNOME as a fallback session of the Basalt OS desktop edition
BuildArch:      noarch
Requires:       basalt-desktop = %{version}-%{release}
Requires:       gnome-shell
Requires:       gnome-session-wayland-session
Requires:       ptyxis
Requires:       gnome-control-center

%description -n basalt-desktop-gnome-fallback
GNOME next to the Basalt session, as a fallback: the login screen lists
"GNOME" next to "Basalt", with GNOME's terminal (Ptyxis) and Settings.
Install it with --exclude=gnome-initial-setup,gnome-software,PackageKit*,
gnome-classic-session,gnome-tour (the installer does). greetd and the
Basalt login screen stay the display manager (basalt-desktop's preset
disables gdm.service); GNOME has no screen lock without GDM, so switching
the display manager while GNOME is in use is an explicit, confirmed step.
The fallback has none of the Basalt shell's features and shares GNOME's
appearance settings, which the Basalt session sets at each login.

%package -n basalt-greeter
Summary:        Basalt OS login screen: a graphical greetd greeter
BuildArch:      noarch
# Themes and wallpapers come from the shell.
Requires:       %{name} = %{version}-%{release}
Requires:       (basalt-greeter-selinux = %{version}-%{release} if selinux-policy-%{selinuxtype})
Requires:       greetd
Requires:       quickshell
Requires:       sway
# The text login, when the graphical one cannot run.
Requires:       tuigreet
# The languages the login screen offers: a session started in one of
# them needs its glibc locale, else the login shell's lang.sh drops LANG
# for /etc/locale.conf's.
Requires:       glibc-langpack-en
Requires:       glibc-langpack-pt
Requires:       util-linux
Requires:       rsms-inter-fonts
Requires:       adwaita-cursor-theme
Recommends:     NetworkManager
Recommends:     upower
Recommends:     accountsservice
Requires(post): systemd

%description -n basalt-greeter
The login screen of the Basalt OS desktop edition: a greetd greeter drawn
with Quickshell in a locked-down sway, in the Basalt theme. The people of
the computer with their pictures, the password with a Caps Lock warning
and clear messages, the session (Basalt on Sway or on niri), keyboard
layout, network and battery, large text and high contrast, language
(English, Brazilian Portuguese), suspend, restart and power off, and a
fade into the session. It runs confined in its own SELinux domain; when
it cannot start or fails, the text login (tuigreet) takes its place.

%package -n basalt-greeter-selinux
Summary:        SELinux policy for the Basalt OS login screen
BuildArch:      noarch
Requires:       selinux-policy-%{selinuxtype}
Requires(post): selinux-policy-%{selinuxtype}
%{?selinux_requires}

%description -n basalt-greeter-selinux
SELinux module basalt_greeter: the graphical greeter runs in
basalt_greeter_t, entered from greetd's greeter, with access to the
screen, greetd's socket and what it shows, never to password databases or
people's home directories.

%package selinux
Summary:        SELinux policy for the Basalt desktop shell and its agent clients
BuildArch:      noarch
Requires:       selinux-policy-%{selinuxtype}
Requires(post): selinux-policy-%{selinuxtype}
# basalt_agent_base: the agent family (attribute, baseline, neverallow).
Requires:       basalt-agent-selinux
Requires(post): basalt-agent-selinux
%{?selinux_requires}

%description selinux
SELinux module basalt_shell: the daemon (basalt_shell_t), the shell UI
(basalt_shell_ui_t, the only domain that may confirm) and the shell's MCP
server and command line, confined in basalt_agent_mcp_t, a member of the
Basalt agent family (basalt_agent_base, from basalt-agent-selinux).

%prep
%autosetup

%build
# PIE, like the other Basalt OS Go packages (rpmlint: no static binaries).
export GOFLAGS="-trimpath -mod=readonly -buildmode=pie" GOTOOLCHAIN=local GOPROXY=off
make build VERSION=%{version}
make selinux

%install
make install VERSION=%{version} DESTDIR=%{buildroot} PREFIX=%{_prefix} SYSCONFDIR=%{_sysconfdir} LIBEXECDIR=%{_libexecdir}
# AppStream metadata for software centers (basalt-os docs/appstream.md):
# this version, dated by the newest changelog entry (SOURCE_DATE_EPOCH),
# and the icon the catalog shows.
appstream_date=$(date -u -d "@${SOURCE_DATE_EPOCH:-$(date +%%s)}" +%%Y-%%m-%%d)
install -d %{buildroot}%{_metainfodir}
sed -e "s/@VERSION@/%{version}/" -e "s/@DATE@/$appstream_date/" config/metainfo/org.basalt_os.Shell.metainfo.xml.in \
    >%{buildroot}%{_metainfodir}/org.basalt_os.Shell.metainfo.xml
install -Dpm 0644 config/icons/org.basalt_os.Shell.svg %{buildroot}%{_datadir}/icons/hicolor/scalable/apps/org.basalt_os.Shell.svg
install -Dpm 0644 config/desktop/greetd.toml %{buildroot}%{_sysconfdir}/basalt/greetd.toml
# The login screen's copy of display layouts (basalt-greeter-displays).
install -dm 0755 %{buildroot}%{_sharedstatedir}/basalt-greeter
install -Dpm 0644 config/desktop/greetd-basalt.conf %{buildroot}%{_unitdir}/greetd.service.d/50-basalt.conf
install -Dpm 0644 config/desktop/80-basalt-desktop.preset %{buildroot}%{_presetdir}/80-basalt-desktop.preset
# Launcher overrides of the Basalt session (bin/basalt-session puts this
# directory first in XDG_DATA_DIRS): helper entries hidden.
install -d %{buildroot}%{_datadir}/basalt-desktop/applications
install -pm 0644 config/desktop/applications/*.desktop %{buildroot}%{_datadir}/basalt-desktop/applications/
# Application defaults (GSettings vendor override; glib2's file trigger
# compiles the schemas). Keys of applications that are not installed are
# skipped by glib-compile-schemas.
install -Dpm 0644 config/desktop/50_basalt-desktop.gschema.override %{buildroot}%{_datadir}/glib-2.0/schemas/50_basalt-desktop.gschema.override
# Flathub, unfiltered, added on first use of flatpak (remotes.d).
install -Dpm 0644 config/flatpak/flathub.flatpakrepo %{buildroot}%{_datadir}/flatpak/remotes.d/flathub.flatpakrepo
for m in basalt_shell basalt_greeter; do
    bzip2 -9 -c build/selinux/$m.pp >$m.pp.bz2
    install -Dpm 0644 $m.pp.bz2 %{buildroot}%{_datadir}/selinux/packages/%{selinuxtype}/$m.pp.bz2
    install -Dpm 0644 selinux/$m.if %{buildroot}%{_datadir}/selinux/devel/include/distributed/$m.if
done

%check
# The four skill programs: four files, four labels (see the top).
scripts/check-skill-files.sh %{buildroot}%{_libexecdir}/basalt-shell
appstreamcli validate --no-net %{buildroot}%{_metainfodir}/org.basalt_os.Shell.metainfo.xml
# The entries name the Basalt desktop in OnlyShowIn, a name the desktop
# entry specification does not register (it wants X-Basalt); that one
# message is expected until the session's desktop name changes, any other
# finding fails the build.
for f in %{buildroot}%{_datadir}/applications/org.basalt.*.desktop; do
    out=$(desktop-file-validate "$f" 2>&1) || true
    rest=$(printf '%%s\n' "$out" | grep -v 'key "OnlyShowIn" in group "Desktop Entry" contains an unregistered value "Basalt"' | grep . || true)
    if [ -n "$rest" ]; then printf '%%s\n' "$rest" >&2; exit 1; fi
done

%post
# The voice service starts with every person's session (user preset).
%systemd_user_post basalt-voice.service

%preun
%systemd_user_preun basalt-voice.service

# Upgrades from versions without the user preset: enable the voice
# service for every person once.
%triggerun -- basalt-shell < 0.6.0
systemctl --no-reload --global preset basalt-voice.service >/dev/null 2>&1 || :

%post -n basalt-greeter
systemd-tmpfiles --create %{_tmpfilesdir}/basalt-greeter.conf >/dev/null 2>&1 || :

%pre -n basalt-greeter-selinux
%selinux_relabel_pre -s %{selinuxtype}

%post -n basalt-greeter-selinux
%selinux_modules_install -s %{selinuxtype} %{_datadir}/selinux/packages/%{selinuxtype}/basalt_greeter.pp.bz2

%postun -n basalt-greeter-selinux
if [ $1 -eq 0 ]; then
    %selinux_modules_uninstall -s %{selinuxtype} basalt_greeter
fi

%posttrans -n basalt-greeter-selinux
%selinux_relabel_post -s %{selinuxtype}
if [ -x %{_sbindir}/selinuxenabled ] && %{_sbindir}/selinuxenabled; then
    for p in %{_libexecdir}/basalt-greeter /run/basalt-greeter %{_localstatedir}/cache/basalt-greeter; do
        [ -e "$p" ] && %{_sbindir}/restorecon -R "$p" >/dev/null 2>&1 || :
    done
fi

%post -n basalt-desktop
# greetd may be installed in the same transaction, before this preset.
if [ $1 -eq 1 ]; then
    systemctl --no-reload preset greetd.service >/dev/null 2>&1 || :
fi

%pre selinux
%selinux_relabel_pre -s %{selinuxtype}

%post selinux
%selinux_modules_install -s %{selinuxtype} %{_datadir}/selinux/packages/%{selinuxtype}/basalt_shell.pp.bz2

%postun selinux
if [ $1 -eq 0 ]; then
    %selinux_modules_uninstall -s %{selinuxtype} basalt_shell
fi

%posttrans selinux
%selinux_relabel_post -s %{selinuxtype}
# The programs the voice and skill domains may run get their types from
# this module. The relabel above follows the /usr/lib paths of the file
# contexts and misses the same files under /usr/lib64 (whisper-cli of
# basalt-voice, Chromium), and a package installed in the same transaction
# before the module was loaded keeps the old label: push to talk then
# fails with "permission denied". Label them here.
if [ -x %{_sbindir}/selinuxenabled ] && %{_sbindir}/selinuxenabled; then
    for p in %{_libdir}/basalt-voice %{_libexecdir}/basalt-voice %{_bindir}/pw-cat %{_bindir}/pdftotext %{_bindir}/pdfinfo %{_libdir}/chromium-browser; do
        [ -e "$p" ] && %{_sbindir}/restorecon -R "$p" >/dev/null 2>&1 || :
    done
fi

%files
%license LICENSE LICENSE-artwork NOTICE
%doc README.md docs/design.md docs/voice.md docs/crash-reports.md
%{_bindir}/basalt-shell
%{_bindir}/basalt-shelld
%{_bindir}/basalt-voiced
%{_bindir}/basalt-shell-ui
%{_bindir}/basalt-settings
%{_bindir}/basalt-session
%{_bindir}/basalt-lock
%{_bindir}/basalt-brightness
%{_bindir}/basalt-session-init
%{_datadir}/basalt-shell/
%exclude %{_datadir}/basalt-shell/niri/
%{_datadir}/wayland-sessions/basalt-sway.desktop
%{_datadir}/applications/org.basalt.Settings.desktop
%{_datadir}/applications/org.basalt.Screenshot.desktop
%{_metainfodir}/org.basalt_os.Shell.metainfo.xml
%{_datadir}/icons/hicolor/scalable/apps/org.basalt_os.Shell.svg
%config(noreplace) %{_sysconfdir}/xdg/xdg-desktop-portal/sway-portals.conf
%{_userunitdir}/basalt-session.target
%{_userunitdir}/basalt-headless.service
%{_userunitdir}/basalt-shelld.service
%{_userunitdir}/basalt-shell-ui.service
%{_userunitdir}/basalt-idle.service
%dir %{_userunitdir}/xdg-desktop-portal-wlr.service.d
%{_userunitdir}/xdg-desktop-portal-wlr.service.d/basalt-shell.conf
%{_userunitdir}/basalt-voice.service
%{_userpresetdir}/80-basalt-shell.preset
%dir %{_sysconfdir}/basalt
%config(noreplace) %{_sysconfdir}/basalt/voice.conf
%config(noreplace) %{_sysconfdir}/basalt/desktop-models.conf
%config(noreplace) %{_sysconfdir}/pam.d/basalt-lock
%{_libexecdir}/basalt-shell/
%{_datadir}/polkit-1/actions/org.openbasalt.shell.policy
%{_datadir}/polkit-1/rules.d/50-basalt-shell.rules

%files niri
%{_datadir}/basalt-shell/niri/
%{_datadir}/wayland-sessions/basalt-niri.desktop
%config(noreplace) %{_sysconfdir}/xdg/xdg-desktop-portal/niri-portals.conf

%files -n basalt-desktop
%dir %{_sysconfdir}/basalt
%config(noreplace) %{_sysconfdir}/basalt/greetd.toml
%dir %{_unitdir}/greetd.service.d
%{_unitdir}/greetd.service.d/50-basalt.conf
%{_presetdir}/80-basalt-desktop.preset
%{_datadir}/basalt-desktop/
%{_datadir}/glib-2.0/schemas/50_basalt-desktop.gschema.override
%dir %{_datadir}/flatpak/remotes.d
%{_datadir}/flatpak/remotes.d/flathub.flatpakrepo

# A metapackage: no files of its own.
%files -n basalt-desktop-gnome-fallback

%files -n basalt-greeter
%license LICENSE
%doc docs/greeter.md
%{_datadir}/basalt-greeter/
%dir %{_libexecdir}/basalt-greeter
%{_libexecdir}/basalt-greeter/greeter-session
%{_libexecdir}/basalt-greeter/basalt-greeter
%{_libexecdir}/basalt-greeter/greeter-ui
%{_libexecdir}/basalt-greeter/nvidia-nodes
%dir %{_sysconfdir}/basalt
%config(noreplace) %{_sysconfdir}/basalt/greeter.conf
%{_tmpfilesdir}/basalt-greeter.conf
%attr(0755,root,root) %dir %{_sharedstatedir}/basalt-greeter

%files -n basalt-greeter-selinux
%{_datadir}/selinux/packages/%{selinuxtype}/basalt_greeter.pp.bz2
%{_datadir}/selinux/devel/include/distributed/basalt_greeter.if

%files selinux
%{_datadir}/selinux/packages/%{selinuxtype}/basalt_shell.pp.bz2
%{_datadir}/selinux/devel/include/distributed/basalt_shell.if

%changelog
* Wed Dec 30 2026 Basalt OS developers - 0.12.0-1
- Settings has a Screen lock page: lock the screen after 1, 2, 3, 5, 10,
  15 or 30 minutes of idle, or Never (15 by default), and turn the
  screens off after the same times, or Never (the default). Turning the
  screens off is experimental: a known issue on some laptops with two
  graphics cards is under investigation. The lock before sleep stays on.
  The page shows what the running idle process uses. An administrator may
  cap the lock time in /etc/basalt/screen-lock.conf. swayidle runs in the
  user unit basalt-idle.service, which turns every output on when it
  stops. `basalt-shell idle` prints the times in effect.
- The session sends the compositor's log to the journal (identifier
  basalt-compositor), the idle lock writes each screen-off and screen-on
  with the outputs' power, and the daemon writes one record when the
  compositor stops answering; docs/crash-reports.md says how to read
  them.
- Settings, Updates and channels says the system is up to date only when
  every software source was checked within 48 hours. A source that could
  not be checked for a lasting reason is named, with the cause in plain
  words and what to do; one notification for a lasting problem with
  Basalt's or Fedora's repositories, withdrawn once it is solved. The
  command bar answers whether the system is up to date, from the same
  report. `basalt-shell updates` prints the state for support.
- The dock shows Basalt's own Quickshell windows (Settings, the installer)
  under their own icons, and the daemon names each window's application
  for the panel, the power menu and agents.
- The dock's highlight and the name beside an icon follow the pointer: a
  jump of the pointer, or a window opening while it rests on an icon, no
  longer leaves another icon highlighted.
- The tests never run the machine's programs or reach its buses and
  sockets (internal/host).

* Fri Dec 18 2026 Basalt OS developers - 0.11.2-1
- The panel's clock opens a calendar of the month. Settings has a Date
  and time page: automatic time, the time zone, the date and time by hand
  while automatic time is off, and how the hardware clock keeps time.
  Changes go through systemd-timedated and ask for the administrator's
  password in the shell's own dialog; the SELinux module lets the daemon
  talk to timedated.
- The pointer stays where the person put it: the session sets sway's
  mouse_warping to none, so a click on the dock or a notification that
  focuses a window on another display, or a window closing, leaves the
  pointer in place.
- A minimized window restored from the panel comes back to the display
  and workspace it was minimized from, at its place, while that display
  is still there.
- Settings, Date and time: the message after a change is shown under the
  setting it is about.

* Sun Dec 06 2026 Basalt OS developers - 0.11.1-1
- Windows, with SwayFX 0.6-3, which basalt-desktop now requires: the
  pointer lands on what a window shows, a maximized window fits the space
  it has, the maximize, minimize and menu buttons of applications that
  draw their own title bar work, floating windows resize from 8 pixels
  outside their edges, and dialogs open over their window. On an older
  SwayFX and on sway those buttons stay as they were.
- Dialogs keep the size their application gives them (no maximize, snap,
  grid or arrange) and can be as small as 75x50.
- A new window that covers the whole work area keeps its size.

* Sun Dec 06 2026 Basalt OS developers - 0.11.0-1
- Settings is a program of its own (basalt-settings), in the SELinux
  domain basalt_settings_t, running only while its window is open. New
  pages: Displays, Dock, Network, Bluetooth, Mouse and touchpad and
  Snapshots; the Keyboard page also changes shortcuts.
- Displays: scale (with a readable default), resolution, refresh rate,
  orientation and arrangement, the main display, with keep or revert; a
  kept layout comes back with the same monitors and, when an
  administrator keeps it, on the login screen.
- A dock for pinned and running applications; the panel on every display
  or on a chosen one, displays named the same way everywhere.
- Network and VPN in the panel and in Settings; the shell asks for VPN
  passwords and one time codes as NetworkManager's secret agent.
- Bluetooth and the touchpad in quick settings. Bluetooth needs bluez,
  recommended by this package.
- Screenshot tool: an area across displays, a window or a display, arrows,
  shapes, text, numbered steps that can point, blur; copied or saved.
- Window grid on Super and the keypad, and the window menu at the pointer.
  The keys without a keypad (Super+Ctrl and letters) are off until turned
  on in Settings, Windows.
- Additional drivers: the NVIDIA driver from the screen, with the license,
  the consent to preview builds and the Secure Boot key enrollment.
- Snapshots: see, take, compare, delete and clean up the system's
  snapshots, and roll back to one, each change confirmed.
- Everyday questions ("what time is it") answered in the command bar and
  by voice through the system assistant (basalt-assistant 0.14.0). The
  dictation card says it is dictation and can ask the assistant instead.
- Voices for spoken answers in Settings, Voice, also a person's own; Piper
  (basalt-voice-piper) runs in an SELinux domain of its own.
- Notifications: a click opens the application, the sender's real name and
  icon, no empty buttons.
- The daemon and the UI run as user units: a crash brings them back, an
  update under a running session asks for a restart of the shell, and
  `basalt-shell-ui restart` does it with the windows open.
- A crash of SwayFX while the theme was applied no longer happens; a
  crash of a part of the desktop shows a notice, and a report is sent only
  when the person opens it in the browser (docs/crash-reports.md).
- A line of ~/.config/basalt-shell/sway.d that sway cannot read shows as a
  notification instead of sway's red bar; a binding there replaces the
  shell's quietly.
- Agents: plans of several steps confirmed once, window references, and
  hardening of input, of what agents read and of the daemon's socket.
- Lock screen: the shell's lock comes back after a restart of the UI, the
  card on the main display. Login screen: the card on the main display,
  and SELinux rules for the NVIDIA driver (not tested on that hardware
  with this login screen yet).
- SELinux: basalt_shell 0.7.0 (basalt_settings_t, basalt_voice_tts_t,
  basalt_voice_get_t) and basalt_greeter 0.3.0 (basalt_greeter_nvidia_t,
  basalt_greeter_displays_t).
- AppStream metadata, so software centers list the shell.

* Mon Nov 16 2026 Basalt OS developers - 0.10.6-1
- Agent control sessions: input is refused while a terminal or a system
  tool has the keyboard focus or lies under the pointer target, and when
  the focused window cannot be identified; typed text is checked again
  after each line. The consent sheet says the agent acts as the person
  and shows its reason quoted, apart from the shell's text.
- Built with the official Go 1.27.4 (checksum pinned), not Fedora's
  golang 1.26, which has standard library vulnerabilities on reachable
  paths (net/http).

* Thu Nov 05 2026 Basalt OS developers - 0.10.5-1
- Login screen: an own greetd client (its state machine in greetd.js,
  with Node tests); a wrong password shows the error and lets the person
  try again, a greetd answer that never comes times out instead of
  hanging, and the language picker sets the session's LANG.
  basalt-greeter requires the langpacks of its languages.
- Wi-Fi list and join from quick settings: the password reaches nmcli
  through a passwd-file, escaped (spaces, quotes, backslashes, $, #,
  non-ASCII letters) and checked for length; a refused network is
  removed again. nm-connection-editor opens even without a desktop
  entry. basalt-desktop requires NetworkManager-wifi and wpa_supplicant.
- GNOME fallback: basalt-desktop-gnome-fallback, gdm kept disabled by
  preset; the login screen switches to GDM while GNOME is used and back
  (basalt fallback, assistant 0.13.4); About reads the state each time
  it opens.
- Brightness keys and a brightness slider; long quick settings labels
  wrap; helper entries hidden from the launcher, Settings listed.
- Fixed-phrase proposals and applied checks in the session's language.
- SELinux: four distinct skill programs, never hard links.

* Wed Oct 21 2026 Basalt OS developers - 0.10.4-1
- Settings, Assistant and AI: the available actions list shows each
  action's title and description in the session's language (the
  daemon's catalog stays English for agents and the MCP schema).
- The command bar's suggestion chips are shown in the session's language
  and submitted as shown; the fixed phrases understand both forms the
  same way (a test checks every translated chip).
- The QML label test also covers string-array models, so a list of
  literal phrases cannot show English again.

* Tue Oct 20 2026 Basalt OS developers - 0.10.3-1
- The rest of the desktop in the session's language: the top bar's Ask,
  the drawer's Notifications and Activity tabs and their empty states,
  the command bar (Apply, Ignore, Thinking, the proposal and permission
  views), quick settings, the mail and files previews, and the theme
  names, descriptions and design token labels in Settings. qsTr, which
  the shell never loads translations for, is gone. A test fails on any
  literal label or qsTr in the shell's QML, and the catalog test also
  covers the token labels and the shipped themes.
- The system assistant's proposals show their title in the session's
  language when the assistant translates it (title_local, assistant
  0.13.2 and later).
- Settings, Assistant and AI: the status lines, the MCP snippet and the
  action list wrap inside the page instead of running past its right
  edge.

* Tue Oct 20 2026 Basalt OS developers - 0.10.2-1
- Settings in the session's language: the sidebar (Appearance, Design
  tokens, Motion, Windows, Assistant and AI, About) and every page's
  titles, sections, sliders and buttons were English in pt-BR; sentences
  built from pieces are whole messages now. A test keeps the sidebar
  labels translated.
- The password dialog says what it is for in plain words: applying a
  proposal the person confirmed is named by its title ("Apply ..., the
  change you confirmed"), not by systemd's "Authentication is required
  to start 'basalt-apply@p-..._....service'", and the polkit action id is
  only shown for other requests. The approval gate's own requests
  (approve a request, a system change, unlock a protected action) are
  said in the session's language too. The dialog itself is translated.

* Thu Oct 08 2026 Basalt OS developers - 0.10.1-1
- foot draws its own title bar again, with a close button (26 px, the
  height of sway's bar, in the theme's colors): 0.10.0 moved it to sway's
  bar, which cannot hold buttons, and left the terminal without a
  visible close.
- Quick settings: 400 px wide like the drawer (was 360); the tiles share
  the card's width in two equal columns and their text elides inside
  the tile's padding ("Spoken answers" ran past the tile, the right
  column stuck out of the card).
- Activity: Dismiss on an assistant report (nothing to apply) only
  takes it off the person's list, remembered in their state directory;
  no administrator password. Proposals with changes still need Apply or
  Ignore with authentication.

* Thu Oct 08 2026 Basalt OS developers - 0.10.0-1
- Desktop space and polish: the panel is attached to the screen edge,
  full width and 40 px (the earlier pill stays as panel.style floating
  in Settings, Appearance); maximize and snap use the whole usable area
  and a maximized window loses sway's title bar and frame until it is
  restored, snapped or dragged out of place; foot uses sway's title bar
  instead of drawing its own; gaps 6 between windows only (smart_gaps,
  smart_borders), 1 px frames with a focused color at 3:1, corner radii
  8, 12 and 16, lighter shadows in light mode; popovers sit 8 px under
  the panel (drawer 400, quick settings 360, launcher 640, Ask bar 720,
  power menu 360); Settings opens at 960x640. Themes saved before still
  load (new tokens have defaults).
- Apps ask through the command bar: a Basalt app (Security and Activity's
  Ask the assistant, Run audit, Check now, I accept this risk) opens the
  bar with its question, without a confirmation, and the bar runs it in
  a narrow mode (read commands, storing the app's own proposals, which
  still need Apply and the approval gate). The bar says which app asked.
- The confirmation sheet says who asks in plain, translated words (the
  app's or the agent's name); the program, SELinux domain and connection
  stay in the activity log.
- One count of requests waiting for a decision, on the bell instead of
  Ask: with something waiting the bell opens the drawer on Activity,
  where the requests are. Assistant reports with nothing to apply are
  not counted; Activity shows them neutrally with Read and Dismiss.

* Thu Oct 08 2026 Basalt OS developers - 0.9.4-1
- The session starts on the wallpaper instead of a black screen: sway's own
  background (swaybg, now required) shows the person's light or dark
  wallpaper from the compositor's first frames, under the shell's
  wallpaper layer, which appears only once Quickshell has loaded. On the
  lab VM the black screen after the login screen's fade went from 3.8 s
  to 1.6 s (the rest is PAM, the user manager and sway's start).
- Login screen: the card, the people and the top bar's controls follow the
  pointer to the monitor the person moves it onto (the first monitor
  until then; back to it when that monitor is unplugged), the keyboard
  with them.
- Text login fallback: a login conversation the graphical screen left
  open in greetd when it failed is ended first (basalt-greetd-cancel), so
  tuigreet no longer opens with "An error was received from greetd".
- SELinux: systemd-user-runtime-dir may list, empty and remove the shell's
  and the voice service's runtime directories and the PipeWire sockets at
  logout (basalt_shell 0.6.1).
- basalt-desktop: Mousepad wraps long lines by default (GSettings vendor
  override), so dictated text stays inside the window.
- The power-off countdown names open apps as people know them (Mousepad,
  in their language), not by app id (org.xfce.mousepad).
- Launcher and "open text editor": ranking by name, generic name and the
  kind of app (desktop entry categories) before letters in order, so a
  text editor comes first and never a terminal. Desktop entries are read
  in the session's language. An empty search starts nothing on Return.
- The voice card no longer says "Answers are shown, not spoken" on a
  desktop without any voice; Settings, Voice explains it.
- Model downloads show progress as soon as the request is approved,
  instead of waiting about 12 s on "Waiting for the approval".
- Dictation keeps punctuation: a punctuated prompt for the recognizer and
  only whisper's own tags and sound notes are removed.
- Updates and channels: a driver channel whose package is not published
  yet is shown with its toggle disabled ("Not available yet"); a change
  that did not work ends with one plain line, the raw output under
  "Show the assistant's report".
- Keyboard lab: the Keyboard and Updates and channels pages.

* Tue Oct 06 2026 Basalt OS developers - 0.9.3-1
- Settings, Keyboard: the person's layouts (add with a search by name,
  remove, reorder; the first is the default; variants), applied to the
  running session at once on sway and niri, the key that switches them
  (Super+Shift+Space, plus Alt+Shift, Ctrl+Shift or both Alt keys), Caps
  Lock as Ctrl, Escape or off, a compose key, key repeat, and a field to
  try them. Kept in ~/.config/basalt/keyboard.conf and applied at every
  session start on top of the system's keyboard. Layouts, variants and
  options are checked against the system's XKB registry.
- The panel shows the layout in use when there is more than one; a click
  switches to the next.
- "Use my layouts there too" stores the system assistant's
  keyboard.system proposal (the login screen, the text console and new
  accounts) and applies it like every other system change (the approval
  gate, or an administrator's password); the shell never runs localectl,
  and a test refuses it in the shell's domains.

* Tue Oct 06 2026 Basalt OS developers - 0.9.2-1
- A real lock screen in the shell, in the login screen's look: the
  wallpaper, the time and the date, the person's picture and name, and a
  password field that has the keyboard at once, with its hint ("Type your
  password to unlock"), Caps Lock, the keyboard layout, the network and
  the battery. A wrong password shakes the card and says so. Locking no
  longer shows a blank screen until a key is pressed.
- It locks through the compositor's ext-session-lock-v1 (sway and niri)
  and unlocks only when PAM accepts the password (the basalt-lock PAM
  service: pam_unix through unix_chkpwd; fingerprints later through the
  same conversation). No IPC call unlocks. While it is locked the daemon
  refuses push to talk, agent input and agent screenshots.
- basalt-lock asks the shell UI and falls back to swaylock (themed, over
  the wallpaper, its indicator always visible) when the UI is not
  running; if the UI stops while the screen is locked, swaylock takes the
  lock over and the UI is started again after the unlock. swayidle, before
  sleep and logind's lock request (loginctl lock-session) work as before.

* Tue Oct 06 2026 Basalt OS developers - 0.9.1-1
- An offline update never restarts the computer without warning: once it
  is staged, the power menu's 60 second countdown opens ("Restarting to
  install updates", focused on Cancel); Cancel keeps it staged and the
  page offers "Restart and update" again.
- Additional drivers reads the report the assistant's root unit writes
  (basalt-drivers-refresh.service): no rpm or dnf runs in the read helper,
  and a test refuses package tools there.

* Tue Oct 06 2026 Basalt OS developers - 0.9.0-1
- Settings, Updates and channels: check for updates and install them with a
  snapshot first (offline, at the next start, when core packages change),
  the restart state, the history and undo; Basalt's channels with a consent
  sheet for testing ones; other software sources from a pinned catalog, a
  COPR project or a custom https source, with the signing key shown.
- The shell never runs dnf, rpm or basalt apply: proposals are applied by
  the system assistant's units (basalt-apply@, basalt-updates-check) or by
  the approval gate's executor; the Additional drivers page too.

* Tue Oct 06 2026 Basalt OS developers - 0.8.3-1
- Daily-driver round (the owner's apps on the desktop edition):
- New floating windows stay below the panel: sway centers a new window
  on the whole output, so IntelliJ IDEA restored at the screen size had
  its toolbar under the top bar; the daemon fits new windows into the
  usable area in their first seconds.
- The panel's window list never runs under the clock: entries shrink to
  their icon, then the list scrolls (wheel, drag), keeping the focused
  window in view; its entries stay keyboard stops (Left and Right reach
  the ones scrolled out, and the list follows the keyboard focus).
- The session starts with the system's keyboard layouts (it always used
  US); Super+Shift+Space switches layouts on sway and niri.
- Flatpak apps (and Google Chrome) get their icons in the launcher and the
  panel: the session adds the Flatpak export directories to XDG_DATA_DIRS.
- Tray: Flatpak apps that name a host-missing icon (VLC) use their
  launcher's icon instead of the missing-icon checkerboard; symbolic tray
  icons (Telegram) are drawn in the panel's text color.
- SSH keys: the session uses GCR's SSH agent (passphrase asked once in a
  dialog, optionally kept in the login keyring).
- basalt-desktop requires flatpak, gcr, tar, unzip, git-core and fuse-libs
  (older AppImages), and ships the Flathub remote
  (/usr/share/flatpak/remotes.d), so Flathub apps install with one
  command and no setup.

* Tue Oct 06 2026 Basalt OS developers - 0.8.2-1
- Approval surfaces open with the keyboard focus on the negative action,
  so a stray Return never approves anything: an agent's confirmation
  sheet (also with Approve and remember) on Decline, a proposal or a
  permission (folder, mailbox, site) in the command bar on Ignore, Don't
  allow or Discard, the system assistant's Apply on Ignore, the drivers
  confirmation on Cancel, the model and voice download offers on Not now,
  the screen-share chooser on Cancel, the power menu's countdown on
  Cancel. The polkit dialog keeps the focus on its password field, where
  Return no longer submits an empty answer. The arrow order is unchanged
  (Right or Left reach the positive button) and the positive buttons
  keep their 0.7 s arming delay; declining needs none. The keyboard lab
  checks the initial focus and that Return right after opening declines.

* Tue Oct 06 2026 Basalt OS developers - 0.8.1-1
- Keyboard navigation and focus across the shell and the login screen.
  Settings: the sidebar is one Tab stop (Up, Down, Home, End and the first
  letter move, the page follows), Right, Return or Tab go into the page,
  Left or Escape come back, Ctrl+W closes; rows of choices (themes, mode,
  accent, panel, motion, voice options) are one Tab stop with Left and
  Right; sliders move with the arrow, page and Home and End keys. Quick
  settings, the drawer and the panel take the keyboard while open (they
  only took it after a click); the panel takes it with Ctrl+Alt+Tab or
  Super+B. Escape closes every menu and sheet and puts the focus back on
  the control that opened it. A visible 2 px focus ring, 2 px away from
  the control, in a color with at least 3:1 against every surface, only
  for the keyboard; screen reader names and roles on every control. The
  behaviour lives in shared components (Pressable, Btn, Field, Slider,
  NavRow, NavColumn, NavFlow, FocusRing, Nav). The login screen's menus
  move with the arrows again (the list ignored them), Escape works from
  the password field, and Left and Right move along its buttons and
  people. A headless keyboard test (lab/keyboard) and a keyboard scenario
  in the login screen's test.

* Tue Oct 06 2026 Basalt OS developers - 0.8.0-1
- The approval gate (Basalt OS basalt-gate, ADR 0020 phase 2): where the
  gate decides the shell's proposals, the daemon asks it for the person
  or the agent, the sheet, the command bar and the voice card send the
  person's decision from the shell UI straight to the gate (the desktop
  decider), and the daemon claims and runs only what the gate allowed;
  "Approve and remember" where the gate offers it; the activity log names
  the rule or the person that decided. Elsewhere the shell decides as
  before and tells the gate (shadow mode). Assistant proposals can be
  queued in the gate and approved there (assistant-read submit). Without
  a gate nothing changes. Vendored gate client (internal/gateclient,
  MIT OR Apache-2.0); the SELinux module connects the daemon and the UI
  to the gate when its policy is loaded.
- Skill grants, model downloads and consent requests go through the gate
  where it decides them: a grant's approval becomes a rule that ends with
  the grant (revoking removes it), Download is the person's approval of a
  model.download request with the card's consent as its preview, and the
  typed actions knowledge.fetch and remote.consent carry the consent text
  for the assistant loop.

* Tue Oct 06 2026 Basalt OS developers - 0.7.0-1
- basalt-greeter: the graphical login screen of the desktop edition
  (greetd greeter in Quickshell, run by a locked-down sway as the greeter
  user): blurred Basalt wallpaper, clock and date, the people of the
  computer with their pictures or initials and "Other user", the password
  with show and hide, a Caps Lock warning (keyboard LEDs, else the typed
  letters), plain messages for a wrong password, a locked account and
  PAM's own notices, the session (Basalt on Sway, Basalt on niri and the
  other installed sessions), keyboard layout, network and battery, large
  text and high contrast, English and Brazilian Portuguese, suspend,
  restart and power off, and a fade into the session. It remembers the
  last person and each person's session, never a password.
- basalt-greeter-selinux: the greeter runs confined in basalt_greeter_t
  (entered from greetd's xdm_t); no password database, no home
  directories, no session bus.
- The text login (tuigreet) takes over when there is no display device,
  when the graphical greeter fails or never draws its screen (watchdog),
  after two failures in one boot, or with GREETER=text in
  /etc/basalt/greeter.conf.
- basalt-desktop: greetd starts basalt-greeter instead of tuigreet.

* Tue Oct 06 2026 Basalt OS developers - 0.6.3-1
- Every window can be closed with the mouse. foot draws its own title
  bar with buttons ([csd] preferred=client in Basalt's foot settings,
  in the theme's colors, the title in GTK's header size and weight)
  instead of sway's bar without buttons; GTK 3 windows without a header
  bar do the same (the session sets GTK_CSD=1). Apps show the buttons
  the compositor honors: close on sway, maximize and close on niri.
- sway title bars (X11 apps, tiled windows): a middle click closes the
  window, a right click opens the window menu as before; clicks inside
  apps are untouched and a left click still drags.
- Panel window list: the entry under the pointer shows a close button;
  entries stop before the clock instead of running under it.
- Window menu: in English and Brazilian Portuguese; it opens under the
  window's title bar where the window is now (sway sends no event when a
  floating window is dragged, so it used to open where the window had
  been).
- docs/design.md: who draws title bars, and why the shell does not draw
  buttons over sway's own.

* Tue Oct 06 2026 Basalt OS developers - 0.6.2-1
- Push to talk: each person chooses Hold to talk (the default, as
  before) or Press to start and stop in Settings, Voice and assistant
  (push_to_talk in voice-and-assistant.conf), applied at the next press.
  In press to start and stop, Super+V or the panel button starts
  listening, the next press sends, Escape or the card's Cancel drops the
  words, and it also ends at the hold limit (30 s) and after a silence
  once the person spoke (auto_stop_silence, 2 s by default, 0 never).
  The voice card says "Listening, press Super+V again to stop" and shows
  the mode (English and Brazilian Portuguese). niri's Super+V goes
  through the same code path as a press with no release to follow. sway
  gets the binding mode basalt-voice (Escape) while it listens.
  basalt-voiced reports whether speech was heard and the silence since.
- Voice card: holding Super+V right after an utterance that heard
  nothing no longer shows "Voice error" over the listening hints (a new
  press clears the last error or note); nothing understood is now the
  note "I did not catch that. Try again." in the person's language, not
  an error; red is only for errors. Routing is a pure rule with tests:
  nothing focused, or a field that lost focus, goes to the assistant.
- Power menu: a power button at the right end of the panel and in
  quick settings, and Super+Shift+E, open Lock screen, Log out, Suspend,
  Restart and Power off (English and Brazilian Portuguese, keyboard
  navigable). Log out, Restart and Power off count down 60 s and then go
  ahead, with Cancel, and list the open apps. Through logind
  (systemctl, loginctl) with the system's polkit rules. Typed or spoken
  requests ("restart the computer", "desligar", "sair da sessão",
  "bloquear a tela") become the action session.power as a proposal the
  person confirms; agents can neither propose nor call it (person-only
  actions are no longer listed as MCP tools). swayidle also locks on
  logind's lock request.
- Voice: the answer to the last utterance no longer closes the card of
  a new one started meanwhile (and is not spoken over it), and the
  spoken answer uses its own connection to the voice service, so a press
  made while an answer is being synthesized opens the microphone at
  once. Both found in the 0.6.2 lab run.

* Tue Oct 06 2026 Basalt OS developers - 0.6.1-1
- Settings, Additional drivers: with a system assistant older than
  basalt drivers (0.9.0 and before), or while the basalt-nonfree
  repository is not published, the page says that driver installation
  is coming soon (English and Brazilian Portuguese) instead of the error
  "basalt: unknown command drivers", and never offers Install. Install
  shows only when the assistant reports that the repository's
  definition can be installed (nonfree_available).

* Tue Oct 06 2026 Basalt OS developers - 0.6.0-1
- basalt-shell-selinux labels the voice and skill programs under
  /usr/lib64 (whisper-cli, Chromium) after its module is loaded: when
  basalt-voice was installed first, whisper-cli kept lib_t and push to
  talk failed with "permission denied" (found in the zero-setup lab).
- Zero setup for voice and the local model (Basalt OS rule: no feature
  asks the person to run a command):
- The voice service is enabled for every person by a user preset and
  starts with the session; push to talk starts it when its socket is
  missing, and the card never shows a socket error.
- Push to talk without a speech model for the person's language offers
  the download on the voice card (Download, Not now), with its size and
  where it comes from: ggml-base.en for English, ggml-base-q5_1 with
  Silero VAD for any other language. The download (basalt-models:
  polkit, a confined system service, pinned URLs and SHA-256) shows its
  progress on the card, waits for the network and starts again by
  itself, says when a file was damaged, and a notification says when
  voice is ready; push to talk works at once, without logging out.
- The speech language follows the person's session language when
  neither they nor the administrator set one (voice.conf ships
  BASALT_VOICE_LANGUAGE empty).
- A skill that needs the assistant's local model when none is
  downloaded offers it on a card (the model basalt-llm picks for this
  computer, its size); after the download the model service runs it and
  the command bar and skills use it at once.
- Settings, Voice and assistant: download and remove speech models and
  the local model with one click, downloads in progress at the top.
- Consents are written to the activity log and to basalt-ledger.
- basalt-desktop requires basalt-voice and basalt-models and recommends
  basalt-llm.

* Tue Oct 06 2026 Basalt OS developers - 0.5.1-1
- basalt-session: in a virtual machine (virtio-gpu, QXL, bochs, Cirrus,
  VMware SVGA, VirtualBox, Hyper-V, or the firmware framebuffer under a
  hypervisor) sway draws the pointer itself (WLR_NO_HARDWARE_CURSORS=1,
  unless already set): on virtio-gpu the cursor plane's image reached the
  viewer 41 rows below its hotspot, so the pointer seen in virt-manager
  was not where clicks went and the top bar could not be reached. The
  decision is logged to the journal (basalt-session).
- basalt-vm-cursor (libexec): before such a session starts, gives the
  hypervisor an empty, hidden cursor, so the viewer does not draw its own
  pointer or one left by an earlier session next to the session's.

* Mon Oct 05 2026 Basalt OS developers - 0.5.0-1
- Settings, Additional drivers: the graphics hardware, the NVIDIA driver
  of Basalt OS's basalt-nonfree repository for Turing and newer GPUs (what
  changes, the license to accept, PRIME offload on laptops with two GPUs,
  the datacenter notice for GeForce), installed through the system
  assistant's driver.install proposal and its confirmation; after a failed
  first start, why and the rollback to the snapshot from before. GPUs of
  the 580 legacy branch get an explanation (no package). English and
  Brazilian Portuguese.
- basalt-session starts sway and SwayFX with --unsupported-gpu while the
  NVIDIA kernel module is loaded.
- The read helper accepts the Additional drivers requests (report,
  license, storing the install or rollback proposal).

* Mon Oct 05 2026 Basalt OS developers - 0.4.1-1
- basalt-session allows wlroots' software renderer
  (WLR_RENDERER_ALLOW_SOFTWARE=1): SwayFX needs GLES, so on machines and
  VMs without a GPU the session exited at once and the login screen came
  back; a hardware GPU is still used when present.

* Sun Oct 04 2026 Basalt OS developers - 0.4.0-1
- Voice: push to talk (basalt-voiced: whisper.cpp with Silero VAD and
  Piper, no network, nothing kept); off while the screen is locked.
- Read-only skills: find files, read and summarize e-mail and web pages,
  in confined workers with per-job network sessions and consent grants
  that expire; content is data (guard against prompt injection).
- Acting skills, always previewed and confirmed in the shell: dictation
  into the focused text field (input method, no synthetic keys), reply
  to an e-mail (draft edited, sent only after Send), move and rename
  files inside a granted folder (no delete, no replace, undo).
- Records of acting steps go to basalt-ledger with their exact preview.
- SELinux 0.4.0: the voice and skill domains run only their own tools
  (no shell, no setuid helper); new domains for sending and moving.
- Speech recognition is told the names of contacts and mail senders.

* Sun Oct 04 2026 Basalt OS developers - 0.3.1-1
- basalt-desktop: the desktop edition's session, login screen (greetd)
  and default apps.
- niri moves to the optional basalt-shell-niri subpackage; the default
  session is Basalt on sway (SwayFX when installed).
- SwayFX: shadows on client-decorated windows, dimming reaches open
  windows; effects (shadows, blur, dimming) off on weak hardware
  (software rendering, few CPUs, little memory, headless).
- Window states stay in sync with the panel after an action.
- Apps started from the shell run as systemd user services in the
  person's SELinux domain, no longer in the daemon's basalt_shell_t.
- FeatherPad's text area follows the light or dark mode.

* Sun Oct 04 2026 Basalt OS developers - 0.3.0-1
- Window decorations that follow the theme on sway and niri; Qt windows
  use client-side decorations when the Adwaita plugin is installed.
- Window states (normal, minimized, maximized, left, right) as a typed
  action and MCP tool; panel window list and window menu.

* Sun Oct 04 2026 Basalt OS developers - 0.2.0-1
- sway (Fedora) is the default session; SwayFX dropped; niri optional.
- Headless session for agents; screen capture, virtual input and
  control sessions for agents, behind confirmation and audit.
- SELinux: only the shell UI's domain confirms; agent clients confined.
- Command bar uses the local model when available; qt5ct; keyring PAM.

* Sat Oct 03 2026 Basalt OS developers - 0.1.0-1
- Prototype.
