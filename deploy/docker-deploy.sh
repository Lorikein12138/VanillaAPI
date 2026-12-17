#!/usr/bin/env bash
# Prepare a new local-directory installation. Never replace existing data or keys.
set -euo pipefail
umask 077
base=https://raw.githubusercontent.com/Lorikein12138/VanillaAPI/main/deploy

for path in .env compose.yml compose.yaml docker-compose.yml docker-compose.yaml data postgres_data redis_data; do
    if [[ -e "$path" || -L "$path" ]]; then
        echo "Found $path. Use a new directory or follow the upgrade instructions." >&2
        exit 1
    fi
done
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
curl -q -fsSL --retry 3 "$base/docker-compose.local.yml" -o "$tmp/compose.yaml"
curl -q -fsSL --retry 3 "$base/.env.example" -o "$tmp/template"
postgres=$(openssl rand -hex 32)
jwt=$(openssl rand -hex 32)
totp=$(openssl rand -hex 32)
email=$(openssl rand -hex 6)
sed -e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$postgres/" \
    -e "s/^JWT_SECRET=.*/JWT_SECRET=$jwt/" \
    -e "s/^TOTP_ENCRYPTION_KEY=.*/TOTP_ENCRYPTION_KEY=$totp/" \
    -e "s/^ADMIN_EMAIL=.*/ADMIN_EMAIL=admin-$email@vanillaapi.local/" \
    "$tmp/template" > "$tmp/.env"
docker compose --env-file "$tmp/.env" -f "$tmp/compose.yaml" config --quiet
set -C
cat "$tmp/.env" > .env
cat "$tmp/compose.yaml" > compose.yaml
mkdir data postgres_data redis_data
echo "Review .env, then run: docker compose up -d"
