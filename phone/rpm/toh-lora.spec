# TOH LoRa phone package: toh-lorad (session D-Bus service + test CLI), the LoRa app (pure QML) and the symbiosis
# config for the LoRa cover. Built by ../build-rpm.sh from a prebuilt static Go binary.
%global debug_package %{nil}
%global _build_id_links none
%global __os_install_post %{nil}

Name:       toh-lora
Version:    %{tl_version}
Release:    5
Summary:    LoRa: shows what the TOH LoRa cover hears
License:    BSD-3-Clause
Requires:   symbiosis
Requires:   libsailfishapp-launcher
Requires:   nemo-qml-plugin-dbus-qt5

%description
Phone side of the TOH LoRa cover (prototype on the TOH DevKit; transmits only when the user pings):
- LoRa app: Meshtastic and MeshCore nodes and packets the cover hears
- toh-lorad: session D-Bus service io.github.lorenz_graf.TohLora (started on demand), records every packet
- symbiosis config for the LoRa cover (CHIP mode, 0002/0003)

%prep

%build

%install
S=%{_sourcedir}
install -D -m 0755 $S/toh-lorad %{buildroot}/usr/libexec/toh-lora/toh-lorad
install -D -m 0644 $S/toh-lora-cover.yaml %{buildroot}/usr/share/tohd-1/tohs/0002/0003/toh-lora.yaml
install -D -m 0644 $S/io.github.lorenz_graf.TohLora.service %{buildroot}/usr/share/dbus-1/services/io.github.lorenz_graf.TohLora.service
install -D -m 0644 $S/toh-lora.qml %{buildroot}/usr/share/toh-lora/qml/toh-lora.qml
install -D -m 0644 $S/toh-lora.desktop %{buildroot}/usr/share/applications/toh-lora.desktop
for s in 86 108 128 172; do
  install -D -m 0644 $S/icons/${s}x${s}/toh-lora.png %{buildroot}/usr/share/icons/hicolor/${s}x${s}/apps/toh-lora.png
done

%post
# A toh-lorad still running from the previous version keeps its deleted binary, and symbiosis refuses deleted
# executables. Stop it; D-Bus activation starts the new one on the next call.
p=$(pidof toh-lorad) && kill $p || :
# symbiosis reads the config on attach: take the cover off and put it back on after the first install

%preun
if [ "$1" = 0 ]; then
  p=$(pidof toh-lorad) && kill $p || :
fi

%files
%dir /usr/libexec/toh-lora
/usr/libexec/toh-lora/toh-lorad
%dir /usr/share/tohd-1/tohs/0002
%dir /usr/share/tohd-1/tohs/0002/0003
/usr/share/tohd-1/tohs/0002/0003/toh-lora.yaml
/usr/share/dbus-1/services/io.github.lorenz_graf.TohLora.service
%dir /usr/share/toh-lora
%dir /usr/share/toh-lora/qml
/usr/share/toh-lora/qml/toh-lora.qml
/usr/share/applications/toh-lora.desktop
/usr/share/icons/hicolor/86x86/apps/toh-lora.png
/usr/share/icons/hicolor/108x108/apps/toh-lora.png
/usr/share/icons/hicolor/128x128/apps/toh-lora.png
/usr/share/icons/hicolor/172x172/apps/toh-lora.png
