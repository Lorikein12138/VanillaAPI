#!/usr/bin/env bash
# Optional, separately distributed legacy daemon. Gateway integration is deprecated.
set -euo pipefail

if [[ $# != 2 || "$1" != --binary || ! -f "$2" ]]; then
    echo "Usage: sudo bash install-datamanagementd.sh --binary /path/to/datamanagementd" >&2
    exit 1
fi
[[ $EUID == 0 ]] || { echo "Run as root" >&2; exit 1; }
unit=vanillaapi-datamanagementd.service
template="$(dirname "$0")/$unit"
[[ -f "$template" ]] || { echo "Missing $template" >&2; exit 1; }
if ! id vanillaapi >/dev/null 2>&1; then
    useradd --system --user-group --no-create-home --shell /usr/sbin/nologin vanillaapi
fi
install -D -m 0755 -- "$2" /opt/vanillaapi-datamanagementd/datamanagementd
install -d -m 0750 -o vanillaapi -g vanillaapi /var/lib/vanillaapi/datamanagement
install -m 0644 "$template" "/etc/systemd/system/$unit"
systemctl daemon-reload
systemctl enable "$unit"
systemctl restart "$unit"
systemctl --no-pager --full status "$unit"
