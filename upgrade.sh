#!/usr/bin/env bash
# Upgrade an existing cloud installation. Keep Caddy, TLS and the data mount.
set -Eeuo pipefail
umask 077
cd -- "$(dirname -- "$0")"
root=/opt/OtakuMasterCloud
api=otaku-cloud-api
domain=ying12332.top
network=otaku-cloud-net
db="$root/data/cloud/cloud.db"
die() { echo "ERROR: $*" >&2; exit 1; }
[[ $EUID == 0 && -s "$db" && "$PWD" != "$root" ]] || die 'Use root in a separate extracted upgrade directory. Cloud database required.'
exec 9< "$root"
flock -n 9 || die 'Deployment already running'
sha256sum -c SHA256SUMS
image=$(sed -n 's/^OTAKU_IMAGE=//p' images.env)
[[ $image =~ ^otakumaster-server-api:cloud-[0-9a-f]{16}$ ]] || die 'Invalid API image'
previous="$api-before-${image##*:}"
inspect() { docker container inspect --format "$1" "$api"; }
[[ $(inspect '{{index .Config.Labels "otakumaster.cloud"}}') == "$root" ]] || die 'Unexpected API container'
[[ $(inspect '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}') == "$root/data" ]] || die 'Unexpected data mount'
[[ $(inspect '{{.State.Running}}') == true ]] || die 'Existing API is not running'
[[ $(inspect '{{(index .NetworkSettings.Networks "otaku-cloud-net").IPAddress}}') == 172.29.117.3 ]] || die 'Unexpected Docker network'
get() { curl --noproxy '*' --resolve "$domain:443:127.0.0.1" --connect-timeout 3 --max-time 8 -sS "$@"; }
ready() {
    for i in {1..45}; do
        if get -f "https://$domain/health" 2>/dev/null | grep -q '"status":"ok"'; then return 0; fi
        sleep 2
    done
    return 1
}
switching=0
renamed=0
recover() {
    result=$?
    trap - EXIT
    if [[ $switching == 1 ]]; then
        echo 'Restoring previous API container...' >&2
        if [[ $renamed == 1 ]]; then
            if docker container inspect "$api" >/dev/null 2>&1; then
                docker stop -t 15 "$api"
                docker rename "$api" "$api-failed-$(date +%s)"
            fi
            docker rename "$previous" "$api"
        fi
        docker start "$api"
        ready || echo 'Check docker logs otaku-cloud-api' >&2
    fi
    exit "$result"
}
case "${1:-}" in
    rollback)
        [[ $(inspect '{{.Config.Image}}') == "$image" ]] || die 'Unexpected running version'
        [[ $(docker inspect -f '{{index .Config.Labels "otakumaster.cloud"}}' "$previous") == "$root" ]] || die 'No matching previous container'
        switching=1; renamed=1
        recover
        exit 0 ;;
    check|apply) ;;
    *) die 'Usage: bash upgrade.sh check|apply|rollback' ;;
esac
get -f "https://$domain/health"
echo
if [[ $(inspect '{{.Config.Image}}') == "$image" ]]; then echo "Already up to date"; exit 0; fi
if docker container inspect "$previous" >/dev/null 2>&1; then die "Name already in use: $previous"; fi
python3 check-history.py "$root/data" check
if [[ $1 == check ]]; then exit 0; fi

docker load -i images.tar
docker image inspect "$image" >/dev/null
backup=$(mktemp -d "$root/pre-upgrade-XXXXXXXX")
echo "SQLite backup: $backup"
trap recover EXIT
trap 'exit 130' INT TERM
switching=1
docker stop -t 30 "$api"
# Keep any rollback journal alongside the database in case the process
# was stopped between writes. The uploaded files remain on the same mount.
cp -a "$db"* "$backup/"
docker rename "$api" "$previous"
renamed=1
docker run -d --name "$api" --restart=unless-stopped --label "otakumaster.cloud=$root" \
    --network "$network" --network-alias api --ip 172.29.117.3 \
    -e GIN_MODE=release -e APP_PORT=8080 -e GOMEMLIMIT=192MiB -e GOMAXPROCS=2 \
    -e DATA_DIR=/data -e "OTAKU_PUBLIC_URL=https://$domain" -e OTAKU_TRUSTED_PROXIES=172.29.117.2 \
    -v "$root/data:/data" "$image"
ready || die 'HTTPS health check failed'
[[ $(get -o /dev/null -w '%{http_code}' "https://$domain/api/v1/admin/runtime-logs") == 401 ]] || die 'Runtime logs route check failed'
get -f "https://$domain/admin/" -o /dev/null
python3 check-history.py "$root/data" verify
switching=0
echo "Ready: https://$domain/admin/"
