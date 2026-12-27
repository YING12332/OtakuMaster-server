#!/usr/bin/env bash
# One-time migration of the original, APK-only OtakuMaster deployment.
set -Eeuo pipefail
umask 077
cd -- "$(dirname -- "$0")"
domain=ying12332.top
source_dir=/opt/OtakuMaster/data
old=otaku-api
api=otaku-cloud-api
proxy=otaku-cloud-proxy
network=otaku-cloud-net
owner=otakumaster.cloud
die() { echo "ERROR: $*" >&2; exit 1; }
[[ $EUID == 0 && $PWD == /opt/OtakuMasterCloud ]] || die 'Use sudo bash /opt/OtakuMasterCloud/deploy.sh check|install|rollback'
exec 9< .
flock -n 9 || die 'A deployment is already running'
running() { [[ $(docker container inspect -f '{{.State.Running}}' "$1") == true ]]; }
owned() { [[ $(docker inspect -f '{{index .Config.Labels "otakumaster.cloud"}}' "$1") == "$PWD" ]]; }
restore() {
    echo 'Restoring original service...'
    owned "$proxy" && owned "$api" || return 1
    docker stop -t 15 "$proxy" "$api" || return 1
    if [[ -e old-always ]]; then docker update --restart=always "$old" || return 1; fi
    docker start "$old" && running "$old"
}
case "${1:-}" in
    rollback) restore || die "Check docker ps -a and restore $old manually"; exit 0 ;;
    check|install) ;;
    *) die 'Usage: deploy.sh check|install|rollback' ;;
esac

for cmd in docker python3 curl sha256sum; do command -v "$cmd" >/dev/null || die "Missing $cmd"; done
sha256sum -c SHA256SUMS
[[ $(uname -m) == x86_64 ]] || die 'Expected x86_64 Linux'
image=$(sed -n 's/^OTAKU_IMAGE=//p' images.env)
caddy=$(sed -n 's/^OTAKU_PROXY_IMAGE=//p' images.env)
[[ $image =~ ^otakumaster-server-api:cloud-[0-9a-f]{16}$ && $caddy =~ ^otakumaster-caddy:[0-9a-f]{16}$ ]] || die 'Bad images.env'
docker ps --format 'table {{.Names}}\t{{.Ports}}\t{{.Status}}'
running "$old" || die "Expected running legacy container $old"
mount=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}' "$old")
[[ $mount == "$source_dir" && ! -e $source_dir/cloud/cloud.db ]] || die 'Expected original APK-only data mount'
docker port "$old" 8080/tcp | grep -E ':80$' || die 'Check legacy port mapping'
free -h
df -h . /var/lib/docker
expected=$(python3 check-release.py "$source_dir")
if [[ -e data ]]; then
    [[ -f .migration-ready && -f data/cloud/cloud.db ]] || die 'Unexpected data directory; preserve and inspect before retry'
    [[ $(python3 check-release.py data) == "$expected" ]] || die 'Source version changed'
fi
[[ $1 == install ]] || exit 0

docker load -i images.tar
docker image inspect "$image" "$caddy" >/dev/null
if ! docker network inspect "$network" >/dev/null 2>&1; then
    docker network create --label "$owner=$PWD" --subnet 172.29.117.0/28 "$network"
fi
[[ $(docker network inspect -f '{{index .Labels "otakumaster.cloud"}}' "$network") == "$PWD" ]] || die "Network name in use"
for name in "$api" "$proxy"; do
    if docker container inspect "$name" >/dev/null 2>&1; then
        owned "$name" && ! running "$name" || die "Container name in use: $name"
        [[ $(docker inspect -f '{{.Config.Image}}' "$name") == "$image" && $name == "$api" ||
           $(docker inspect -f '{{.Config.Image}}' "$name") == "$caddy" && $name == "$proxy" ]] || die 'Different image already installed'
    fi
done

init=
switching=no
cleanup() {
    result=$?
    trap - EXIT
    if [[ -n $init ]]; then docker stop -t 10 "$init" >/dev/null 2>&1 || true; fi
    if [[ $switching == yes ]]; then
        restore || echo "Automatic rollback failed. Check docker ps -a and start $old manually." >&2
    fi
    exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
get() { curl --noproxy '*' -fsS --connect-timeout 3 --max-time 25 --resolve "$domain:443:127.0.0.1" "$@"; }
wait_ready() {
    local i
    for ((i=0; i<$2; i++)); do
        if get "$1/health" 2>/dev/null | grep -q '"status":"ok"'; then return 0; fi
        sleep 2
    done
    die "Health check failed: $1"
}
verify_api() {
    get "$1/admin/" -o /dev/null
    get "$1/api/v1/version" | grep -F "https://$domain/download/OtakuMaster_"
    [[ $(get "$1/download/latest" | sha256sum | cut -d' ' -f1) == "$expected" ]] || die 'APK validation failed'
}
common=(-e APP_PORT=8080 -e GIN_MODE=release -e GOMEMLIMIT=192MiB -e GOMAXPROCS=2
        -e DATA_DIR=/data -e "OTAKU_PUBLIC_URL=https://$domain" -e OTAKU_TRUSTED_PROXIES=172.29.117.2)
if [[ ! -e data ]]; then
    stage=$(mktemp -d "$PWD/initial-XXXXXXXX")
    cp -a "$source_dir/apks" "$stage/"
    python3 check-release.py "$source_dir" --copy-to "$stage/version/android/stable.json"
    [[ $(python3 check-release.py "$stage") == "$expected" ]] || die 'Source version changed or bad copy'
    IFS= read -rs -p 'New admin password (8-128 characters): ' OTAKU_ADMIN_PASSWORD; echo
    IFS= read -rs -p 'Repeat admin password: ' repeat; echo
    [[ -n $OTAKU_ADMIN_PASSWORD && $OTAKU_ADMIN_PASSWORD == "$repeat" ]] || die 'Passwords did not match'
    export OTAKU_ADMIN_PASSWORD
    init=$(docker run -d --rm -p 127.0.0.1::8080 "${common[@]}" -e OTAKU_ADMIN_PASSWORD \
        -v "$stage:/data" "$image")
    unset OTAKU_ADMIN_PASSWORD repeat
    url=http://$(docker port "$init" 8080/tcp)
    wait_ready "$url" 20
    verify_api "$url"
    docker stop -t 10 "$init"
    init=
    [[ -s $stage/cloud/cloud.db ]] || die 'Bootstrap failed'
    mv -T "$stage" data
    touch .migration-ready
fi

base=(--restart=unless-stopped --label "$owner=$PWD" --network "$network")
if ! docker container inspect "$api" >/dev/null 2>&1; then
    docker create --name "$api" "${base[@]}" --ip 172.29.117.3 --network-alias api \
        "${common[@]}" -v "$PWD/data:/data" "$image"
fi
if ! docker container inspect "$proxy" >/dev/null 2>&1; then
    docker create --name "$proxy" "${base[@]}" --ip 172.29.117.2 -p 80:80 -p 443:443 \
        -e "OTAKU_DOMAIN=$domain" -v "$PWD/Caddyfile.cloud:/etc/caddy/Caddyfile:ro" \
        -v "$PWD/caddy-data:/data" -v "$PWD/caddy-config:/config" "$caddy"
fi
docker run --rm --network none -e "OTAKU_DOMAIN=$domain" -v "$PWD/Caddyfile.cloud:/etc/caddy/Caddyfile:ro" \
    "$caddy" caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
switching=yes
docker start "$api"
docker run --rm --network "$network" "$caddy" sh -ec '
    for i in $(seq 1 20); do
        if wget -T 3 -qO- http://api:8080/health 2>/dev/null | grep -q "ok"; then exit 0; fi
        sleep 1
    done
    exit 1'
if [[ $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' "$old") == always ]]; then
    touch old-always
    docker update --restart=no "$old"
fi
docker stop -t 30 "$old"
docker start "$proxy"
wait_ready "https://$domain" 60
verify_api "https://$domain"
get --resolve "$domain:80:127.0.0.1" "http://$domain/api/v1/version" -o /dev/null
switching=no
echo "Ready: https://$domain/admin/"
