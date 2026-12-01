# Shared pre-remove hook for deb, rpm, and archlinux.
# Skip stopping/disabling on package upgrades (deb: "upgrade", rpm: "1").
if [ "${1:-}" != "upgrade" ] && [ "${1:-}" != "1" ]; then
  if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
    systemctl stop eiga.service >/dev/null 2>&1 || true
    systemctl disable eiga.service >/dev/null 2>&1 || true
  fi
fi
