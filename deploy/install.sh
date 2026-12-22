#!/usr/bin/env bash
# Linux systemd installer, adapted from sub2api v0.2.29.
set -euo pipefail

repo=Lorikein12138/VanillaAPI
root=/opt/vanillaapi
unit=/etc/systemd/system/vanillaapi.service
version_re='^v[0-9]+\.[0-9]+\.[0-9]+-r[0-9]+$'

die() { echo "$*" >&2; exit 1; }

usage() {
    cat <<'EOF'
Usage: bash install.sh [install|upgrade] [-v vX.Y.Z-rN]
       bash install.sh rollback vX.Y.Z-rN
       bash install.sh list-versions
       bash install.sh uninstall [-y]
Uninstall keeps configuration, data, backups and the service account.
EOF
}

# Do not include API credentials in process arguments or asset downloads.
api() {
    local token=${UPDATE_GITHUB_TOKEN:-}
    [[ "$token" != *[!a-zA-Z0-9_]* ]] || die "Invalid UPDATE_GITHUB_TOKEN"
    {
        if [[ -n "$token" ]]; then
            printf 'Authorization: Bearer %s\n' "$token"
        fi
    } | curl -q -fsS --retry 3 --max-time 60 -H @- "https://api.github.com/repos/$repo/releases$1"
}

download() {
    local name=$1
    curl -q -fsSL --proto '=https' --retry 3 --connect-timeout 15 --max-time 600 \
        "https://github.com/$repo/releases/download/$version/$name" -o "$tmp/$name"
}

command=install
version=
case "${1:-}" in
    install|upgrade|rollback|uninstall) command=$1; shift ;;
    update) command=upgrade; shift ;;
    list-versions|versions)
        api '?per_page=100' | jq -r '.[] | select(.draft == false and .prerelease == false) | .tag_name' | grep -E "$version_re"
        exit ;;
    -h|--help) usage; exit ;;
esac

[[ "$(uname -s)" == Linux && -d /run/systemd/system ]] || die "Linux with systemd is required"
(( EUID == 0 )) || die "Run as root"
if [[ "$command" == uninstall ]]; then
    [[ $# == 0 || ( $# == 1 && "$1" == -y ) ]] || die "Unexpected argument"
    if [[ $# == 0 ]]; then
        read -r -p 'Uninstall VanillaAPI and keep its data? [y/N] ' answer </dev/tty
        [[ "$answer" =~ ^[Yy]$ ]] || exit 1
    fi
    systemctl disable --now vanillaapi.service
    rm -f -- "$unit" "$root/vanillaapi"
    systemctl daemon-reload
    exit
fi

case "${1:-}" in
    -v|--version) version=${2:?Missing version}; shift 2 ;;
    --version=*) version=${1#*=}; [[ -n "$version" ]] || die "Missing version"; shift ;;
    v*|[0-9]*) version=$1; shift ;;
esac
(( $# == 0 )) || { usage >&2; exit 1; }
if [[ "$command" != install ]]; then
    [[ -f "$root/vanillaapi" && -f "$unit" ]] || die "Install VanillaAPI first"
fi
[[ "$command" != rollback || -n "$version" ]] || die "Rollback requires a version"
case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die "Unsupported CPU architecture" ;;
esac
if [[ -z "$version" ]]; then
    version=$(api /latest | jq -er '.tag_name')
else
    version=v${version#v}
fi
[[ "$version" =~ $version_re ]] || die "Expected vX.Y.Z-rN"

tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
archive="vanillaapi_${version#v}_linux_${arch}.tar.gz"
download checksums.txt
expected=$(awk -v file="$archive" '$2 == file {print $1}' "$tmp/checksums.txt")
[[ "$expected" =~ ^[0-9a-f]{64}$ ]] || die "Missing or invalid SHA-256 for $archive"
download "$archive"
(cd "$tmp" && printf '%s  %s\n' "$expected" "$archive" | sha256sum -c -)
tar -xzf "$tmp/$archive" -C "$tmp" vanillaapi deploy/vanillaapi.service
if ! id vanillaapi >/dev/null 2>&1; then
    useradd --system --user-group --home-dir "$root" --no-create-home --shell /usr/sbin/nologin vanillaapi
fi
if [[ ! -d "$root" ]]; then
    install -d -m 0750 -o vanillaapi -g vanillaapi "$root"
fi
if [[ ! -f "$unit" ]]; then
    install -m 0644 "$tmp/deploy/vanillaapi.service" "$unit"
fi
systemctl daemon-reload
systemctl enable vanillaapi.service

# Only signal a running supervisor with its own worker process. Legacy
# installations and standalone processes use the ordinary systemd restart.
can_reload() {
    local pid="$1" status child parent
    [[ "$pid" =~ ^[1-9][0-9]*$ && -d "/proc/$pid" ]] || return 1
    runuser -u vanillaapi -- "/proc/$pid/exe" -graceful-check >/dev/null 2>&1 || return 1
    if tr '\0' '\n' < "/proc/$pid/environ" 2>/dev/null | grep -qx 'SUB2API_NO_SUPERVISOR=1'; then
        return 1
    fi
    for status in /proc/[0-9]*/status; do
        parent=$(awk '/^PPid:/ {print $2}' "$status" 2>/dev/null || true)
        [[ "$parent" == "$pid" ]] || continue
        child="${status%/status}"
        if tr '\0' '\n' < "$child/environ" 2>/dev/null | grep -qx 'SUB2API_WORKER=1'; then
            return 0
        fi
    done
    return 1
}

# The supervisor reports READY only after the new worker has taken over the
# listener. Match a fresh message from its PID and the installed binary inode.
wait_for_reload() {
    local pid="$1" cursor="$2" worker deadline
    deadline=$((SECONDS + 310))
    while (( SECONDS < deadline )); do
        [[ "$pid" == "$(systemctl show -p MainPID --value vanillaapi.service)" ]] || return 1
        worker=$(journalctl -u vanillaapi.service "_PID=$pid" --after-cursor "$cursor" --no-pager -o cat 2>/dev/null | sed -n 's/.*Blue-green switch complete: green worker (pid=\([0-9][0-9]*\), gen=[0-9][0-9]*) is READY;.*/\1/p' | tail -n 1) || return 1
        if [[ "$worker" =~ ^[1-9][0-9]*$ && "/proc/$worker/exe" -ef "$root/vanillaapi" ]]; then
            return 0
        fi
        sleep 1
    done
    return 1
}

main_pid=''
if [[ "$command" == upgrade ]]; then
    running_pid=$(systemctl show -p MainPID --value vanillaapi.service 2>/dev/null || true)
    if can_reload "$running_pid"; then
        main_pid="$running_pid"
    fi
fi

# Only the service user writes in its writable tree. Stage and rename on
# the same filesystem without stopping the running service to download.
runuser -u vanillaapi -- bash -euc '
    cd /opt/vanillaapi
    umask 077
    mkdir -p data
    staging=$(mktemp -d .install.XXXXXXXX)
    trap "rm -rf -- \"$staging\"" EXIT
    cat > "$staging/vanillaapi"
    chmod 0755 "$staging/vanillaapi"
    if [[ -f vanillaapi ]]; then
        cp -P -- vanillaapi "$staging/vanillaapi.backup"
        mv -fT -- "$staging/vanillaapi.backup" vanillaapi.backup
    fi
    mv -fT -- "$staging/vanillaapi" vanillaapi
' < "$tmp/vanillaapi"
cursor=''
if [[ -n "$main_pid" ]]; then
    cursor=$(journalctl -u vanillaapi.service -n 1 --show-cursor --no-pager 2>/dev/null | sed -n 's/^-- cursor: //p') || cursor=''
fi
if [[ -n "$main_pid" && -n "$cursor" ]] && [[ "$main_pid" == "$(systemctl show -p MainPID --value vanillaapi.service)" ]] && can_reload "$main_pid" && runuser -u vanillaapi -- "$root/vanillaapi" -graceful-check >/dev/null 2>&1 && systemctl kill --kill-whom=main --signal=USR2 vanillaapi.service; then
    echo "Waiting for VanillaAPI $version worker readiness..."
    wait_for_reload "$main_pid" "$cursor" || die "Graceful reload was not confirmed. Check the service logs and retained backup."
    echo "VanillaAPI $version graceful reload confirmed."
else
    systemctl restart vanillaapi.service
    echo "VanillaAPI $version started. Default setup URL: http://127.0.0.1:8080"
fi
systemctl is-active --quiet vanillaapi.service
