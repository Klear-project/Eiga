# Shared post-install / post-upgrade hook for deb, rpm, and archlinux.
# Note: Arch Linux sources this body inside a function, so avoid shebangs,
# `set -e`, and `exit`.
if command -v getent >/dev/null 2>&1; then
  if ! getent group eiga >/dev/null 2>&1 && command -v groupadd >/dev/null 2>&1; then
    groupadd --system eiga || true
  fi
  if ! getent passwd eiga >/dev/null 2>&1 && command -v useradd >/dev/null 2>&1; then
    NOLOGIN="/sbin/nologin"
    if [ -x /usr/sbin/nologin ]; then
      NOLOGIN="/usr/sbin/nologin"
    elif [ -x /usr/bin/nologin ]; then
      NOLOGIN="/usr/bin/nologin"
    elif [ ! -x "$NOLOGIN" ]; then
      NOLOGIN="/bin/false"
    fi
    useradd --system --gid eiga --home-dir /var/lib/eiga --no-create-home --shell "$NOLOGIN" --comment "Eiga media server" eiga || true
  fi
fi

if command -v install >/dev/null 2>&1; then
  install -d -m 0750 -o eiga -g eiga /var/lib/eiga >/dev/null 2>&1 || mkdir -p /var/lib/eiga || true
fi

if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then
  systemctl daemon-reload >/dev/null 2>&1 || true
  systemctl try-restart eiga.service >/dev/null 2>&1 || true
fi
